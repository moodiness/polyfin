package jellyfin

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/metrics"
	"github.com/moodiness/polyfin/internal/watchlist"
)

// A catalog check is an explicit action. Never fan out a whole library or
// season into stream requests, even if the viewer asks for available titles.
const (
	catalogPageSize = 8
	episodePageSize = 12
	seriesSample    = 3
)

// CatalogCheckLimit caps concurrent title checks across a viewer's pages.
const CatalogCheckLimit = library.CatalogCheckLimit

type CatalogQuery struct {
	Search          string
	Library, Series accounts.ID
	Season          *int
	Page            int
	// Progress receives the visible titles first, then completed checks
	// in page order. Only the returned page is final.
	Progress func(CatalogPage) error
	// TakeCheck reserves a turn shared with the viewer's other active page.
	TakeCheck func(context.Context) (release func(), err error)
}

type CatalogPage struct {
	Libraries         []CatalogLibrary `json:"libraries,omitempty"`
	Seasons           []int            `json:"seasons,omitempty"`
	Season            int              `json:"season"`
	Items             []CatalogTitle   `json:"items"`
	More              bool             `json:"more"`
	Limited           bool             `json:"limited,omitempty"`
	SourcesIncomplete bool             `json:"sourcesIncomplete,omitempty"`
	RetryAfterSeconds int              `json:"retryAfterSeconds,omitempty"`
}

type CatalogLibrary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Only the visible title and aggregate counts are sent to the viewer.
// In particular an addon's text, file names and stream URLs stay private.
type CatalogTitle struct {
	ID           string            `json:"id"`
	Kind         string            `json:"kind"`
	Name         string            `json:"name"`
	Year         int               `json:"year,omitempty"`
	Season       int               `json:"season"`
	Episode      int               `json:"episode,omitempty"`
	State        string            `json:"state"`
	CheckedAt    *time.Time        `json:"checkedAt,omitempty"`
	Incomplete   bool              `json:"incomplete,omitempty"`
	Numbering    bool              `json:"numbering,omitempty"`
	Versions     []CatalogVersions `json:"versions,omitempty"`
	Alternatives []CatalogTitle    `json:"alternatives,omitempty"`
}

// A row counts files with the same format, origin and strongest evidence.
type CatalogVersions struct {
	Height   int    `json:"height"`
	HDR      bool   `json:"hdr"`
	Local    bool   `json:"local"`
	Evidence string `json:"evidence"`
	Count    int    `json:"count"`
}

type catalogCheck struct {
	title  *CatalogTitle
	played map[accounts.ID]bool
}

func (c catalogCheck) add(v library.Version, facts versionFacts, analyzed bool) {
	proof := "listed"
	if c.played[v.ID] {
		proof = "played"
	} else if analyzed {
		proof = "analyzed"
	}
	for i := range c.title.Versions {
		row := &c.title.Versions[i]
		if row.Evidence == proof && row.Local == v.LocalFolder && row.Height == facts.height && row.HDR == (facts.hdr == library.HighRange) {
			row.Count++
			return
		}
	}
	c.title.Versions = append(c.title.Versions, CatalogVersions{Height: facts.height, HDR: facts.hdr == library.HighRange, Local: v.LocalFolder, Evidence: proof, Count: 1})
}

// CatalogAvailability applies the same source, language and quality rules
// as a request. It never opens a media stream or starts an analysis.
func (h *Handler) CatalogAvailability(ctx context.Context, user accounts.User, q CatalogQuery) (CatalogPage, error) {
	out := CatalogPage{Items: []CatalogTitle{}}
	if q.Page < 0 || q.Page > 1000000 || user.Refused(h.now()) {
		return out, library.ErrNotFound
	}
	started := time.Now()
	ctx = library.PerRequest(ctx)
	view := "library"
	var items []library.Item
	var conflicts map[accounts.ID]bool
	switch {
	case q.Series != (accounts.ID{}):
		view = "season"
		var err error
		items, err = h.Library.CatalogEpisodes(ctx, user, q.Series, func(episodes []library.EpisodeOutline) []int {
			conflicts = conflictingEpisodes(episodes)
			return out.episodePage(episodes, q)
		})
		if err != nil {
			return out, err
		}
	case q.Search != "" || q.Library != (accounts.ID{}):
		if q.Search != "" {
			view = "search"
		}
		start := q.Page * catalogPageSize
		page, err := h.Library.AvailabilityTitles(ctx, user, q.Search, q.Library, start, catalogPageSize)
		if err != nil {
			return out, err
		}
		items = page.Items
		out.SourcesIncomplete = page.SourcesIncomplete
		out.RetryAfterSeconds = int((page.RetryAfter + time.Second - 1) / time.Second)
		out.More = page.More || start+catalogPageSize < page.Total
	default:
		libs, err := h.Library.MovieCatalogs(ctx, user)
		if err != nil {
			return out, err
		}
		for _, l := range libs {
			out.Libraries = append(out.Libraries, CatalogLibrary{ID: l.ID.String(), Name: l.Name})
		}
		return out, nil
	}
	if len(items) == 0 {
		return out, nil
	}
	work, cancel := context.WithTimeout(library.Background(ctx), 12*time.Second)
	defer cancel()
	work, limited := library.TrackCatalogLimit(work)
	// Copies and their positions are fixed for the whole page, including
	// every progress update. Each update still gets its own title slice.
	var groups []int
	if items[0].Kind != library.KindEpisode {
		groups = library.CatalogGroups(items)
	}
	titles := make([]CatalogTitle, len(items))
	progress := func() error {
		if q.Progress == nil {
			return nil
		}
		page := out
		page.Items = groupCatalog(groups, slices.Clone(titles))
		return q.Progress(page)
	}
	// Every job can send one provisional match and one final result.
	// The reader drains both even after a disconnect.
	pending := make([]accounts.ID, 0, len(items)+1)
	queued := make([]*catalogJob, 0, len(items))
	type result struct {
		index   int
		title   CatalogTitle
		preview bool
	}
	results := make(chan result, 2*len(items))
	for i, item := range items {
		job := &catalogJob{index: i, title: catalogIdentity(item), pending: items[i : i+1], complete: true}
		if q.Progress != nil {
			titles[i] = job.title
			titles[i].State = "checking"
		}
		switch {
		case conflicts[item.ID]:
			job.title.Numbering = true
		case item.Kind == library.KindMovie && item.PremiereDate != nil && item.PremiereDate.After(h.now()),
			item.Kind == library.KindEpisode && !item.Available:
			job.title.State = "upcoming"
		default:
			pending = append(pending, item.ID)
			if item.Kind == library.KindEpisode && len(pending) == 1 {
				pending = append(pending, item.SeriesID)
			}
			queued = append(queued, job)
			continue
		}
		// These answers need no source or turn, even on a busy page.
		job.title.CheckedAt = new(h.now().UTC())
		results <- result{index: job.index, title: job.title}
	}
	metrics.CatalogAvailability(view, "titles", time.Since(started))
	if err := progress(); err != nil {
		return out, err
	}
	if len(pending) > 0 {
		work = h.Library.AvailabilityAhead(work, user, pending)
	}
	// A slow first batch should not hold up a result already in memory.
	// Keep page order within each batch and check every title as usual.
	jobs := make(chan *catalogJob, len(queued))
	defer close(jobs)
	if q.Progress != nil && len(queued) > CatalogCheckLimit {
		later := queued[:0]
		for _, job := range queued {
			if h.Library.CatalogCheckReady(work, user, items[job.index]) {
				jobs <- job
			} else {
				later = append(later, job)
			}
		}
		queued = later
		// Three series can tie up every worker while a host serves just
		// two descriptions at a time. Let a movie or a series whose
		// episodes we already know use the third turn in that case.
		if len(jobs) == 0 {
			i := slices.IndexFunc(queued, func(job *catalogJob) bool {
				return !h.Library.CatalogNeedsDescription(work, user, items[job.index])
			})
			if i >= CatalogCheckLimit {
				at := CatalogCheckLimit - 1
				job := queued[i]
				copy(queued[at+1:i+1], queued[at:i])
				queued[at] = job
			}
		}
	}
	for _, job := range queued {
		jobs <- job
	}
	var played map[accounts.ID]bool
	if h.History != nil {
		played = h.History.PlayedVersions(user.ID)
	}
	match := versionMatch{history: h.sourceHistory(user.ID, h.userRules(user))}
	check := func(job *catalogJob) bool {
		if work.Err() != nil {
			return false
		}
		if q.TakeCheck != nil {
			release, err := q.TakeCheck(work)
			if err != nil {
				return false
			}
			defer release()
		}
		return h.checkCatalogItem(work, user, job, match, played, func(title CatalogTitle) {
			if q.Progress != nil {
				results <- result{index: job.index, title: title, preview: true}
			}
		})
	}
	for range min(CatalogCheckLimit, len(jobs)) {
		go func() {
			for job := range jobs {
				if check(job) {
					// Try another episode after the titles still in line.
					jobs <- job
				} else {
					results <- result{index: job.index, title: job.title}
				}
			}
		}()
	}
	var sendErr error
	available := false
	for remaining := len(items); remaining > 0; {
		r := <-results
		if !r.preview {
			remaining--
		}
		titles[r.index] = r.title
		if !available && r.title.State == accounts.RequestAvailable {
			available = true
			metrics.CatalogAvailability(view, "first_available", time.Since(started))
		}
		if sendErr == nil && remaining > 0 && ctx.Err() == nil {
			if sendErr = progress(); sendErr != nil {
				cancel()
			}
		}
	}
	if sendErr != nil {
		return out, sendErr
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	out.Items = groupCatalog(groups, titles)
	out.Limited = limited()
	metrics.CatalogAvailability(view, "complete", time.Since(started))
	return out, nil
}

// Display a series in the order chosen for the apps. Check each file by
// its original numbers even when the displayed season has been reordered.
func catalogNumbers(item library.Item) (int, int) {
	place := item.ShownPlace()
	return place.Season, place.Episode
}

// Check the full order before paging. Two different IDs in one slot
// must remain visible for inspection, even across a page boundary.
func conflictingEpisodes(items []library.EpisodeOutline) map[accounts.ID]bool {
	seen := make(map[[2]int]accounts.ID, len(items))
	var conflicts map[accounts.ID]bool
	for _, e := range items {
		key := [2]int{e.Place.Season, e.Place.Episode}
		if previous, ok := seen[key]; ok && previous != e.ID {
			if conflicts == nil {
				conflicts = make(map[accounts.ID]bool)
			}
			conflicts[previous], conflicts[e.ID] = true, true
		}
		seen[key] = e.ID
	}
	return conflicts
}

func (p *CatalogPage) episodePage(items []library.EpisodeOutline, q CatalogQuery) []int {
	seen := map[int]bool{}
	for _, e := range items {
		s := e.Place.Season
		if !seen[s] {
			p.Seasons = append(p.Seasons, s)
			seen[s] = true
		}
	}
	if len(p.Seasons) == 0 {
		return nil
	}
	slices.Sort(p.Seasons)
	p.Season = p.Seasons[0]
	if p.Season == 0 && len(p.Seasons) > 1 {
		p.Season = p.Seasons[1]
	}
	if q.Season != nil && seen[*q.Season] {
		p.Season = *q.Season
	}
	var season []int
	for i, e := range items {
		if e.Place.Season == p.Season {
			season = append(season, i)
		}
	}
	slices.SortStableFunc(season, func(a, b int) int {
		return cmp.Compare(items[a].Place.Episode, items[b].Place.Episode)
	})
	start := min(len(season), q.Page*episodePageSize)
	end := min(len(season), start+episodePageSize)
	p.More = end < len(season)
	return season[start:end]
}

func catalogIdentity(item library.Item) CatalogTitle {
	title := CatalogTitle{ID: item.ID.String(), Kind: string(item.Kind), Name: item.Name, Year: item.ProductionYear, State: accounts.RequestUnknown}
	if item.Kind == library.KindEpisode {
		title.Season, title.Episode = catalogNumbers(item)
	}
	return title
}

// A series yields its turn after each episode. Keep the sample and
// numbering evidence private to the job until it has a final answer.
type catalogJob struct {
	index    int
	title    CatalogTitle
	pending  []library.Item
	complete bool
}

func (job *catalogJob) sample(episodes []library.EpisodeOutline) []int {
	var indexes []int
	conflicts := conflictingEpisodes(episodes)
	job.complete = len(episodes) > 0
	for i, e := range episodes {
		if !e.Available || e.Place.Season == 0 {
			continue
		}
		if conflicts[e.ID] {
			job.title.Numbering = true
			job.complete = false
			continue
		}
		if len(indexes) == seriesSample {
			job.complete = false
			break
		}
		indexes = append(indexes, i)
	}
	return indexes
}

// checkCatalogItem checks one movie or episode. It returns true if the
// series needs another turn. Never report a partially checked series as
// missing or sample a later episode once an earlier one matches.
func (h *Handler) checkCatalogItem(ctx context.Context, user accounts.User, job *catalogJob, match versionMatch, played map[accounts.ID]bool, report func(CatalogTitle)) bool {
	if ctx.Err() != nil {
		return false
	}
	defer func() {
		if job.title.CheckedAt == nil {
			job.title.CheckedAt = new(h.now().UTC())
		}
	}()
	if item := job.pending[0]; item.Kind == library.KindSeries {
		var err error
		job.pending, ctx, err = h.Library.CatalogSample(ctx, user, item.ID, job.sample)
		if err != nil || len(job.pending) == 0 {
			if err == nil && job.complete {
				job.title.State = "upcoming"
			}
			return false
		}
	}
	if ctx.Err() != nil {
		return false
	}
	e := job.pending[0]
	job.pending = job.pending[1:]
	evaluate := func(versions []library.Version, complete bool) (CatalogTitle, watchlist.Found) {
		title := job.title
		title.CheckedAt = nil
		found := h.matchVersions(ctx, user, versions, complete, &match, &catalogCheck{title: &title, played: played})
		if found == watchlist.Available {
			title.State = accounts.RequestAvailable
			title.Incomplete = !complete
			if e.Kind == library.KindEpisode {
				title.Season, title.Episode = catalogNumbers(e)
			}
		}
		return title, found
	}
	// Keep an independent snapshot. If the page deadline ends the wait
	// for a different source, the match already checked is still useful.
	var first CatalogTitle
	versions, complete, err := h.Library.CatalogVersions(ctx, user, e.ID, e.SeriesID, func(versions []library.Version) bool {
		title, found := evaluate(versions, false)
		if found != watchlist.Available {
			return false
		}
		title.CheckedAt = new(h.now().UTC())
		first = title
		report(title)
		return true
	})
	if errors.Is(err, context.DeadlineExceeded) && first.State == accounts.RequestAvailable {
		job.title = first
		return false
	}
	if err == nil {
		var found watchlist.Found
		job.title, found = evaluate(versions, complete)
		if found == watchlist.Available {
			return false
		}
		if found != watchlist.Missing {
			job.complete = false
		}
	} else {
		job.complete = false
	}
	if len(job.pending) > 0 {
		return ctx.Err() == nil
	}
	if job.complete {
		job.title.State = accounts.RequestMissing
	}
	return false
}

// Keep each playable ID, including its own season grid. Never pool
// episode numbers or playback evidence from different catalog entries.
func groupCatalog(groups []int, titles []CatalogTitle) []CatalogTitle {
	if len(groups) == 0 {
		return titles
	}
	for i, first := range groups {
		if first != i {
			titles[first].Alternatives = append(titles[first].Alternatives, titles[i])
		}
	}
	out := titles[:0]
	for i, first := range groups {
		if first == i {
			out = append(out, titles[i])
		}
	}
	return out
}
