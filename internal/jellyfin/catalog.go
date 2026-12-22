package jellyfin

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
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
const CatalogCheckLimit = 3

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
	Libraries []CatalogLibrary `json:"libraries,omitempty"`
	Seasons   []int            `json:"seasons,omitempty"`
	Season    int              `json:"season"`
	Items     []CatalogTitle   `json:"items"`
	More      bool             `json:"more"`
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
	ctx = library.PerRequest(ctx)
	var items []library.Item
	var conflicts map[accounts.ID]bool
	switch {
	case q.Series != (accounts.ID{}):
		var err error
		items, err = h.Library.CatalogEpisodes(ctx, user, q.Series, func(episodes []library.EpisodeOutline) []int {
			conflicts = conflictingEpisodes(episodes)
			return out.episodePage(episodes, q)
		})
		if err != nil {
			return out, err
		}
	case q.Search != "" || q.Library != (accounts.ID{}):
		start := q.Page * catalogPageSize
		page, err := h.Library.AvailabilityTitles(ctx, user, q.Search, q.Library, start, catalogPageSize)
		if err != nil {
			return out, err
		}
		items = page.Items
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
	var played map[accounts.ID]bool
	if h.History != nil {
		played = h.History.PlayedVersions(user.ID)
	}
	match := versionMatch{history: h.sourceHistory(user.ID, h.userRules(user))}
	work, cancel := context.WithTimeout(library.Background(ctx), 12*time.Second)
	defer cancel()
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
	if q.Progress != nil {
		for i, item := range items {
			titles[i] = catalogIdentity(item)
			titles[i].State = "checking"
		}
		if err := progress(); err != nil {
			return out, err
		}
	}
	// Only the request goroutine writes the page. A disconnected reader
	// cancels the checks and no worker can block on sending its result.
	type result struct {
		index int
		title CatalogTitle
	}
	jobs := make(chan int, len(items))
	results := make(chan result, len(items))
	for i := range items {
		jobs <- i
	}
	close(jobs)
	check := func(item library.Item) CatalogTitle {
		if q.TakeCheck != nil {
			release, err := q.TakeCheck(work)
			if err != nil {
				return catalogIdentity(item)
			}
			defer release()
		}
		return h.catalogTitle(work, user, item, match, played, conflicts[item.ID])
	}
	for range min(CatalogCheckLimit, len(items)) {
		go func() {
			for i := range jobs {
				results <- result{i, check(items[i])}
			}
		}()
	}
	var sendErr error
	for remaining := len(items); remaining > 0; remaining-- {
		r := <-results
		titles[r.index] = r.title
		if sendErr == nil && remaining > 1 && ctx.Err() == nil {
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

func (h *Handler) catalogTitle(ctx context.Context, user accounts.User, item library.Item, match versionMatch, played map[accounts.ID]bool, conflict bool) (title CatalogTitle) {
	title = catalogIdentity(item)
	if ctx.Err() != nil {
		return title
	}
	defer func() { title.CheckedAt = new(h.now().UTC()) }()
	if conflict {
		title.Numbering = true
		return title
	}
	if item.Kind == library.KindMovie && item.PremiereDate != nil && item.PremiereDate.After(h.now()) ||
		item.Kind == library.KindEpisode && !item.Available {
		title.State = "upcoming"
		return title
	}
	// A positive result needs just one episode. If a series has more
	// candidates than we checked, don't call the entire series unavailable.
	complete := true
	candidates := []library.Item{item}
	if item.Kind == library.KindSeries {
		var err error
		candidates, err = h.Library.CatalogEpisodes(ctx, user, item.ID, func(episodes []library.EpisodeOutline) []int {
			var indexes []int
			conflicts := conflictingEpisodes(episodes)
			complete = len(episodes) > 0
			for i, e := range episodes {
				if !e.Available || e.Place.Season == 0 {
					continue
				}
				if conflicts[e.ID] {
					title.Numbering = true
					complete = false
					continue
				}
				if len(indexes) == seriesSample {
					complete = false
					break
				}
				indexes = append(indexes, i)
			}
			return indexes
		})
		if err != nil || len(candidates) == 0 {
			if err == nil && complete {
				title.State = "upcoming"
			}
			return title
		}
	}
	for _, e := range candidates {
		if ctx.Err() != nil {
			return title
		}
		found, err := h.findVersions(ctx, user, e.ID, &match, &catalogCheck{title: &title, played: played})
		if err == nil && found == watchlist.Available {
			title.State = accounts.RequestAvailable
			if item.Kind == library.KindSeries {
				title.Season, title.Episode = catalogNumbers(e)
			}
			return title
		}
		if err != nil || found != watchlist.Missing {
			complete = false
		}
	}
	if complete {
		title.State = accounts.RequestMissing
	}
	return title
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
