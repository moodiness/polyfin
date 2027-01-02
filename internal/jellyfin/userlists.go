package jellyfin

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"math"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/userdata"
)

// keepWithin keeps the items under parent, in order. A catalog, stored
// order or direct link can already place an item. Pass only the remaining
// titles to the library, without copying a history's worth of descriptions.
func (h *Handler) keepWithin(ctx context.Context, user accounts.User, items []library.Item, parent accounts.ID, known func(library.Item) bool) []library.Item {
	inside := make([]bool, len(items))
	var check []*library.Item
	for i := range items {
		item := &items[i]
		inside[i] = item.ParentID == parent || item.SeriesID == parent || item.SeasonID == parent || known != nil && known(*item)
		if !inside[i] {
			check = append(check, item)
		}
	}
	if len(check) == 0 {
		return items
	}
	under, err := h.Library.TitlesUnder(ctx, user, check, parent)
	if err != nil {
		h.Logger.Debug("The folders of a listing could not be read together", "error", err)
	}

	// Use Ancestors for kinds placed only when opened (home videos,
	// for example) and as a fallback if a batch fails.
	var wg sync.WaitGroup
	limit := make(chan struct{}, 8)
	for i := range items {
		if inside[i] {
			continue
		}
		id := items[i].ID
		if in, ok := under[id]; ok {
			inside[i] = in
			continue
		}
		limit <- struct{}{}
		wg.Go(func() {
			defer logPanic(h.Logger, "Placing a title in a folder ended on a panic")
			defer func() { <-limit }()
			ancestors, err := h.Library.Ancestors(ctx, user, id)
			inside[i] = err == nil && slices.ContainsFunc(ancestors, func(folder library.Item) bool { return folder.ID == parent })
		})
	}
	wg.Wait()
	kept := items[:0]
	for i := range items {
		if inside[i] {
			kept = append(kept, items[i])
		}
	}
	return kept
}

// entryIDs lists the items of entries, each once.
func entryIDs(entries []userdata.Entry) []accounts.ID {
	ids := make([]accounts.ID, 0, len(entries))
	seen := make(map[accounts.ID]bool, len(entries))
	for _, e := range entries {
		if !seen[e.Item] {
			seen[e.Item] = true
			ids = append(ids, e.Item)
		}
	}
	return ids
}

// window returns items[start:start+limit], all of them from start when
// limit is negative.
func window[T any](items []T, start, limit int) []T {
	from := min(max(start, 0), len(items))
	if limit < 0 {
		return items[from:]
	}
	return items[from : from+min(limit, len(items)-from)]
}

// writeItems answers items as a page, whose TotalRecordCount is total.
func (h *Handler) writeItems(w http.ResponseWriter, r *http.Request, user accounts.User, items []library.Item, start, total int) {
	h.writeListed(w, r, user, items, start, total, defaultDTOOptions())
}

// resumeKinds are the kinds Continue Watching lists: movies, home videos,
// episodes and replays. Jellyfin lists its videos of other kinds there
// too, recordings and home videos: apps show any video in Continue
// Watching.
var resumeKinds = []library.Kind{library.KindMovie, library.KindVideo, library.KindEpisode, library.KindReplay}

// resumeItems describes the items of entries Continue Watching lists, of
// kinds, in order: the titles the user hid, with the episodes of the
// series they hid or dropped on a tracking service (see
// userdata.Store.Dropped), are left out.
func (h *Handler) resumeItems(ctx context.Context, user accounts.User, entries []userdata.Entry, kinds []library.Kind) ([]library.Item, error) {
	dropped, err := h.UserData.DroppedSeries(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	return h.resumeBatch(ctx, user, entryIDs(entries), kinds, dropped)
}

func (h *Handler) resumeBatch(ctx context.Context, user accounts.User, ids []accounts.ID, kinds []library.Kind, dropped map[accounts.ID]bool) ([]library.Item, error) {
	items, err := h.Library.ItemsOf(ctx, user, ids, kinds)
	if err != nil {
		return nil, err
	}
	hidden, err := h.Library.HiddenTitles(ctx, user)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(item library.Item) bool {
		return hidden.Hides(item) || !versioned(item.Kind) && item.Kind != library.KindReplay ||
			item.Kind == library.KindEpisode && dropped[item.SeriesID]
	}), nil
}

// Read enough candidates to fill the page. A run of misses doubles the
// next batch up to 128, without reading ahead on a page with no gaps.
func watchingBatch[T any](candidates []T, scanned, kept, need int) []T {
	left := candidates[scanned:]
	if need < 0 {
		return left
	}
	skipped := scanned - kept
	return left[:min(len(left), max(need-kept, min(skipped, 128)))]
}

// homeExcluded returns those of titles that only the libraries user left
// out of their home screen sections list (LatestItemsExcludes, see
// library.Service.ListedOnlyIn). Jellyfin 12.4 leaves those libraries out
// of Next Up and Continue Watching without a parent
// (TVSeriesManager.GetNextUp, ItemsController.GetResumeItems).
func (h *Handler) homeExcluded(ctx context.Context, user accounts.User, titles []accounts.ID) (map[accounts.ID]bool, error) {
	configuration, err := h.userConfiguration(ctx, user.ID)
	if err != nil || len(configuration.LatestItemsExcludes) == 0 {
		return nil, err
	}
	excluded := make([]accounts.ID, 0, len(configuration.LatestItemsExcludes))
	for _, text := range configuration.LatestItemsExcludes {
		if id, ok := parseGUID(text); ok {
			excluded = append(excluded, id)
		}
	}
	return h.Library.ListedOnlyIn(ctx, user, titles, excluded)
}

// withoutHomeExcludes leaves out of items those whose title (an episode's
// series) only the libraries user left out of their home screen sections
// list (see homeExcluded).
func (h *Handler) withoutHomeExcludes(ctx context.Context, user accounts.User, items []library.Item) ([]library.Item, error) {
	titles := make([]accounts.ID, len(items))
	for i, item := range items {
		titles[i] = cmp.Or(item.SeriesID, item.ID)
	}
	excluded, err := h.homeExcluded(ctx, user, titles)
	if err != nil || len(excluded) == 0 {
		return items, err
	}
	return slices.DeleteFunc(items, func(item library.Item) bool { return excluded[cmp.Or(item.SeriesID, item.ID)] }), nil
}

// resume lists what the user can resume: movies, episodes and replays with
// a resume point, played or not, most recently played first (see
// resumeKinds), but the titles the user hid.
func (h *Handler) resume(w http.ResponseWriter, r *http.Request) {
	b := bindErrors{}
	start, limit := b.paging(r, -1)
	parent, hasParent := b.guid(r, "parentId")
	excludeActive, _ := b.bool(r, "excludeActiveSessions")
	countAll := true
	if value, set := b.bool(r, "enableTotalRecordCount"); set {
		countAll = value
	}
	user, ok := h.viewer(w, r, b, notFoundProblem)
	if !ok {
		return
	}
	// Only the kinds asked are described.
	keep := itemTypeFilter(r)
	var kinds []library.Kind
	for _, kind := range resumeKinds {
		if keep(library.Item{Kind: kind}) {
			kinds = append(kinds, kind)
		}
	}
	if len(kinds) == 0 {
		h.writeItems(w, r, user, nil, start, 0)
		return
	}
	term := strings.ToLower(strings.TrimSpace(query(r, "searchTerm")))
	episodes := slices.Contains(kinds, library.KindEpisode)
	combined := !hasParent && term == "" && strings.TrimSpace(query(r, "seriesId")) == "" &&
		episodes && h.combineHome(r, user)
	var suggestions nextUpQuery
	if combined {
		suggestions.dates = make(watchingDates)
		suggestions.skipCount = !countAll
		b.nextUpOptions(r, &suggestions)
		if len(b) != 0 {
			validationProblem(w, b)
			return
		}
	}
	if !countAll && limit == 0 {
		h.writeItems(w, r, user, nil, start, 0)
		return
	}
	var entries []userdata.Entry
	var ids []accounts.ID
	var err error
	if combined {
		// The merge needs the series and date of each resume point,
		// including those beyond this page.
		entries, err = h.UserData.Resumable(r.Context(), user.ID)
		entries = oneResumePerSeries(entries)
		ids = entryIDs(entries)
	} else {
		var scoped bool
		if hasParent && episodes {
			ids, scoped, err = h.Library.SeriesHistory(r.Context(), user.ID, parent, true)
		}
		if err == nil && !scoped {
			ids, err = h.UserData.ResumeIDs(r.Context(), user.ID, episodes)
		}
	}
	var dropped map[accounts.ID]bool
	if err == nil && len(ids) != 0 && episodes {
		dropped, err = h.UserData.DroppedSeries(r.Context(), user.ID)
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	// Continue Watching can describe several episodes from the same
	// source, even without Next Up. Recheck it on the next request.
	r = r.WithContext(iptv.CheckOnce(r.Context()))
	var playing map[accounts.ID]bool
	if excludeActive {
		playing = h.playingItems(r, user)
	}
	// Without a total to count, stop once the page is full.
	need := -1
	if !countAll && limit >= 0 {
		from := min(max(start, 0), len(ids))
		need = from + min(limit, len(ids)-from)
	}
	var items []library.Item
	for next := 0; next < len(ids) && (need < 0 || len(items) < need); {
		batch := watchingBatch(ids, next, len(items), need)
		described, err := h.resumeBatch(r.Context(), user, batch, kinds, dropped)
		next += len(batch)
		if err != nil {
			h.internalError(w, r, err)
			return
		}
		described = slices.DeleteFunc(described, func(item library.Item) bool {
			return !keep(item) || playing[item.ID] || (term != "" && !strings.Contains(strings.ToLower(item.Name), term))
		})
		if hasParent {
			described = h.keepWithin(r.Context(), user, described, parent, nil)
		} else if described, err = h.withoutHomeExcludes(r.Context(), user, described); err != nil {
			h.internalError(w, r, err)
			return
		}
		if need >= 0 {
			described = described[:min(len(described), need-len(items))]
		}
		items = append(items, described...)
	}
	page := window(items, start, limit)
	total := len(items)
	// Even a full page of resume points may be older than a suggestion.
	if combined {
		page, total, err = h.combinedPage(r.Context(), user, entries, items, suggestions, playing, start, limit)
		if err != nil {
			h.internalError(w, r, err)
			return
		}
	}
	if !countAll {
		// Jellyfin then counts what it returns.
		total = len(page)
	}
	options := defaultDTOOptions()
	options.watching = suggestions.dates
	h.writeListed(w, r, user, page, start, total, options)
	// The titles are queued once the answer is written (see listAhead).
	h.listAhead(r.Context(), user, page, continueRow)
}

// playingItems lists what the user's devices play now.
func (h *Handler) playingItems(r *http.Request, user accounts.User) map[accounts.ID]bool {
	devices, err := h.Accounts.Devices(r.Context(), user.ID)
	if err != nil {
		return nil
	}
	playing := map[accounts.ID]bool{}
	for _, device := range devices {
		if now, ok := h.sessions.Playing(device.ID); ok {
			playing[now.Item] = true
			if owner, isVersion := h.Library.VersionOwner(now.Item); isVersion {
				playing[owner] = true
			}
		}
	}
	return playing
}

// nextUpQuery is what an app asks Next Up for (see nextUp): the episodes
// of series alone when set, of the series within parent when set, of the
// series played or started from cutoff on when set, with the episodes
// they started when resumable, with the next episode of each rewatch when
// rewatching, and without the series none of whose episodes is played
// when noFirst (disableFirstEpisode). A series back with a new episode
// out from cutoff on shows too, unless played is set, as preloading asks
// (see episodesToPreload): it then shows only when played or started from
// cutoff on as well.
type nextUpQuery struct {
	series, parent                         *accounts.ID
	cutoff                                 *time.Time
	resumable, rewatching, noFirst, played bool
	skipCount                              bool
	// A combined row ranks suggestions by the play they follow.
	// Only the HTTP responses need to collect those dates.
	byPlayDate bool
	dates      watchingDates
}

// nextUpOptions applies the same episode and date filters to either row.
func (b bindErrors) nextUpOptions(r *http.Request, q *nextUpQuery) {
	// As in Jellyfin 12.4, rewatching is off unless asked for
	// (TvShowsController.GetNextUp, enableRewatching = false).
	if value, set := b.bool(r, "enableRewatching"); set {
		q.rewatching = value
	}
	if value, set := b.bool(r, "disableFirstEpisode"); set {
		q.noFirst = value
	}
	if raw := strings.TrimSpace(query(r, "nextUpDateCutoff")); raw != "" {
		if parsed, ok := parseTime(raw); ok {
			q.cutoff = &parsed
		} else {
			b.add("nextUpDateCutoff", notValid(raw))
		}
	}
}

// nextUp lists, for each series the user is watching, the episode to watch
// next: the first unplayed one after the furthest episode played, or the
// first one when the user only started episodes of it. Series come in the
// order their furthest played episode was played, then those with no
// episode played, the latest started first. A series watched to its last
// episode out comes back once a new one is out, placed at its release
// (see nextUpEntries). With enableRewatching, a series the user plays
// again from an earlier episode also gets the next episode of that
// rewatch (see library.RewatchEpisode). The series the user hid, and
// those they took off Next Up (see nextupremoved.go), both entries of a
// rewatch included, are left out, unless asked for by seriesId, as their
// page does. It checks access to the stored episodes (see
// library.Service.NextUp) before counting them toward the page.
func (h *Handler) nextUp(w http.ResponseWriter, r *http.Request) {
	b := bindErrors{}
	start, limit := b.paging(r, -1)
	q := nextUpQuery{resumable: true}
	if series, ok := b.guid(r, "seriesId"); ok {
		q.series = &series
	}
	if parent, ok := b.guid(r, "parentId"); ok {
		q.parent = &parent
	}
	if value, set := b.bool(r, "enableResumable"); set {
		q.resumable = value
	}
	b.nextUpOptions(r, &q)
	if value, set := b.bool(r, "enableTotalRecordCount"); set {
		q.skipCount = !value
	}
	options := dtoOptionsOf(r, b)
	user, ok := h.viewer(w, r, b, notFoundProblem)
	if !ok {
		return
	}
	if q.series == nil && q.parent == nil {
		if h.combineHome(r, user) {
			h.writeListed(w, r, user, nil, start, 0, options)
			return
		}
		if webApp(r) && options.userData && (user.CombineContinueWatching || h.Accounts.Settings().CombineWatchingFor(user)) {
			q.byPlayDate = true
			q.dates = make(watchingDates)
			options.watching = q.dates
		}
	}
	// The answer's items read the IPTV sources as Next Up did.
	r = r.WithContext(iptv.CheckOnce(r.Context()))
	ctx := r.Context()
	if q.series != nil {
		// The series' page asks for it: it reads what is kept of the
		// series, as Next Up of every series does.
		ctx = library.DescribedOnly(ctx)
	}
	page, total, err := h.nextUpPage(ctx, user, q, start, limit)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	if q.skipCount {
		total = 0
	}
	h.writeListed(w, r, user, page, start, total, options)
	h.listAhead(r.Context(), user, page, nextUpRow)
}

// nextUpItems lists Next Up for user, whole (see nextUpPage).
func (h *Handler) nextUpItems(ctx context.Context, user accounts.User, q nextUpQuery) ([]library.Item, error) {
	items, _, err := h.nextUpPage(ctx, user, q, 0, -1)
	return items, err
}

// nextUpPage lists the page of Next Up for user that starts at start and
// holds limit episodes, all of them from start when limit is negative,
// with their total: of q.series alone when set (see seriesNextUp), else of
// every series the user watches (see nextUpEntries). The IPTV sources of
// the series are checked once for all of them (see iptv.CheckOnce).
func (h *Handler) nextUpPage(ctx context.Context, user accounts.User, q nextUpQuery, start, limit int) ([]library.Item, int, error) {
	ctx = iptv.CheckOnce(ctx)
	if q.series != nil {
		items, err := h.seriesNextUp(ctx, user, *q.series, q)
		return window(items, start, limit), len(items), err
	}
	entries, err := h.nextUpEntries(ctx, user, q)
	if err != nil {
		return nil, 0, err
	}
	return h.describeNextUp(ctx, user, entries, start, limit, q)
}

func (h *Handler) describeNextUp(ctx context.Context, user accounts.User, entries []nextUpEntry, start, limit int, q nextUpQuery) ([]library.Item, int, error) {
	// The saved choices ignore parental controls. Count visible episodes
	// toward the offset, or a gap on one page repeats a card on the next.
	// A restricted user's total also needs the choices past this page.
	start = max(start, 0)
	need := -1
	if limit >= 0 && (q.skipCount || !user.Restricted()) {
		if limit == 0 || start >= len(entries) {
			return nil, len(entries), nil
		}
		need = start + min(limit, len(entries)-start)
	}
	total := len(entries)
	visible := 0
	var page []library.Item
	for next := 0; next < len(entries) && (need < 0 || visible < need); {
		batch := watchingBatch(entries, next, visible, need)
		next += len(batch)
		picks := make([]library.SeriesEpisode, 0, len(batch))
		for _, e := range batch {
			if e.resume == nil {
				picks = append(picks, library.SeriesEpisode{Series: e.series, Episode: e.episode})
			}
		}
		described, err := h.Library.NextUpEpisodes(ctx, user, picks)
		if err != nil {
			return nil, 0, err
		}
		for _, e := range batch {
			item, ok := described[e.episode]
			if e.resume == nil && !ok {
				total--
				continue
			}
			visible++
			if visible <= start || limit >= 0 && len(page) == limit {
				continue
			}
			if e.resume != nil {
				page = append(page, *e.resume)
			} else {
				page = append(page, item)
				if q.dates != nil && e.date != nil {
					q.dates[item.ID] = new(Time(*e.date))
				}
			}
		}
	}
	return page, total, nil
}

// seriesNextUp lists Next Up of one series, as its page asks for it: as
// nextUpEntries does, whatever the user did with the series, from its
// episodes listed then, the latest played first. With rewatching, a
// series being rewatched shows twice, its next unplayed episode and the
// next one of the rewatch, each dated with the play it follows.
func (h *Handler) seriesNextUp(ctx context.Context, user accounts.User, series accounts.ID, q nextUpQuery) ([]library.Item, error) {
	entries, err := h.UserData.SeriesEpisodes(ctx, user.ID, []accounts.ID{series})
	if err != nil {
		return nil, err
	}
	// A series one of whose episodes is played, with a date or not, is
	// no first episode's (disableFirstEpisode).
	data := make(map[accounts.ID]userdata.Data, len(entries))
	played := false
	for _, e := range entries {
		data[e.Item] = e.Data
		played = played || e.Played
	}
	if q.noFirst && !played {
		return nil, nil
	}
	items, err := h.Library.SeriesNextUp(ctx, user, series, data, q.resumable, q.rewatching)
	if err != nil {
		// A series whose episodes could not be recorded has none.
		return nil, nil
	}
	return items, nil
}

// nextUpEntry is an episode Next Up offers, of its series, placed by date:
// when the episode it follows was played, or when it came out for a
// series that came back. rewatch tells a rewatch's.
type nextUpEntry struct {
	series, episode accounts.ID
	alternate       accounts.ID
	date            *time.Time
	rewatch         bool
	// In the combined row a resume point is already described.
	resume *library.Item
}

// nextUpEntries lists the episodes Next Up offers user, in order, from
// what Polyfin keeps of each series (see library.Service.NextUp): an
// indexed read, whatever the number of series the user watches.
//
// As in Jellyfin 12.4, a series is watched once one of its episodes has a
// date, played or only started (NextUpService.GetNextUpSeriesKeys), and a
// series none of whose episodes is played comes after the others, dated
// as never played (TVSeriesManager.GetNextUpBatched). A series being
// rewatched can show twice, its next unplayed episode and the next one of
// the rewatch, each dated with the play it follows. With a cutoff, the
// series not played nor started since are left out. Without a parent,
// those only the libraries the user left out of their home screen list
// are left out too, as Jellyfin 12.4 does (TVSeriesManager.GetNextUp).
//
// A series the user had watched to its last episode out comes back once a
// new one is out, dated with the latest release, while that release or
// the user's latest play or start of it is within the cutoff, or within
// library.NextUpWindow without one.
func (h *Handler) nextUpEntries(ctx context.Context, user accounts.User, q nextUpQuery) ([]nextUpEntry, error) {
	states, err := h.Library.NextUpChoices(ctx, user, q.byPlayDate)
	if err != nil {
		return nil, err
	}
	hidden, err := h.Library.HiddenTitles(ctx, user)
	if err != nil {
		return nil, err
	}
	dropped, err := h.UserData.DroppedSeries(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	removed, err := h.nextUpRemovals(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	watched := make([]library.NextUpSeries, 0, len(states))
	for _, s := range states {
		if s.Watched == nil || hidden[s.Series] || dropped[s.Series] {
			continue
		}
		if at, ok := removed[s.Series]; ok && !removalLifted(at, s.Watched) && !s.ReleasedSince(at) {
			continue
		}
		watched = append(watched, s)
	}
	series := make([]accounts.ID, len(watched))
	for i, s := range watched {
		series[i] = s.Series
	}
	if q.parent != nil {
		within, err := h.Library.Within(ctx, series, *q.parent)
		if err != nil {
			return nil, err
		}
		watched = slices.DeleteFunc(watched, func(s library.NextUpSeries) bool { return !within[s.Series] })
	} else {
		excluded, err := h.homeExcluded(ctx, user, series)
		if err != nil {
			return nil, err
		}
		watched = slices.DeleteFunc(watched, func(s library.NextUpSeries) bool { return excluded[s.Series] })
	}
	window := h.now().Add(-library.NextUpWindow)
	if q.cutoff != nil {
		window = *q.cutoff
	}
	var entries []nextUpEntry
	for _, s := range watched {
		recent := q.cutoff == nil || !s.Watched.Before(*q.cutoff)
		if s.Next != nil && (!q.noFirst || s.NextDate != nil || s.Played) {
			include := recent
			date := s.NextDate
			if s.Back != nil {
				// A new release can bring the series back, but it is
				// not a play in the combined row.
				include = (!s.Back.Before(window) || !s.Watched.Before(window)) && (!q.played || recent)
				if !q.byPlayDate {
					date = s.Back
				}
			}
			if include {
				entries = append(entries, nextUpEntry{series: s.Series, episode: *s.Next, alternate: s.Alternate, date: date})
			}
		}
		if q.rewatching && s.Rewatch != nil && recent {
			entries = append(entries, nextUpEntry{series: s.Series, episode: *s.Rewatch, date: s.RewatchDate, rewatch: true})
		}
	}
	// An episode under way is offered only when resumable; a rewatch's
	// never is. Their resume points are read now: they change at each
	// progress report.
	ids := make([]accounts.ID, len(entries))
	for i, e := range entries {
		ids[i] = e.episode
	}
	data, err := h.UserData.Get(ctx, user.ID, ids)
	if err != nil {
		return nil, err
	}
	entries = slices.DeleteFunc(entries, func(e nextUpEntry) bool {
		d := data[e.episode]
		return !e.rewatch && d.Played || d.Position > 0 && (e.rewatch || !q.resumable)
	})
	// The latest played first; series with no episode played, without a
	// date, last, in the order they were started.
	slices.SortStableFunc(entries, func(a, b nextUpEntry) int {
		switch {
		case before(b.date, a.date):
			return -1
		case before(a.date, b.date):
			return 1
		}
		return 0
	})
	// If both series lead to the same unwatched episode, prefer the
	// resume point, then the more recent series. Do this after visibility
	// and parent filters and before counting or paging.
	var shown map[accounts.ID]bool
	entries = slices.DeleteFunc(entries, func(e nextUpEntry) bool {
		if e.alternate == (accounts.ID{}) {
			return false
		}
		if shown[e.alternate] || data[e.alternate].Position > 0 && data[e.episode].Position == 0 {
			return true
		}
		if shown == nil {
			shown = make(map[accounts.ID]bool)
		}
		shown[e.episode] = true
		return false
	})
	return entries, nil
}

// upcoming lists the episodes airing from yesterday on, UTC, of the series
// the user watches or marked favorite, soonest first, but those of the
// series they hid or dropped: every series of theirs, from what Polyfin
// keeps of each (see library.Service.NextUp). Under a parent, it keeps
// those within it and also lists those of the parent's first series,
// followed or not, as Jellyfin lists every coming episode of a library:
// those of its first catalog page whose episodes are known without asking
// any addon. The others are described in the background, so that the tab
// answers at once and fills as their descriptions arrive (see
// library.Service.KnownSeries).
func (h *Handler) upcoming(w http.ResponseWriter, r *http.Request) {
	b := bindErrors{}
	start, limit := b.paging(r, -1)
	parent, hasParent := b.guid(r, "parentId")
	options := dtoOptionsOf(r, b)
	user, ok := h.viewer(w, r, b, notFoundProblem)
	if !ok {
		return
	}
	// The IPTV sources of the series are checked once for all of them,
	// the answer's items included.
	ctx := iptv.CheckOnce(r.Context())
	r = r.WithContext(ctx)
	items, err := h.upcomingItems(ctx, user, parent, hasParent)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	page := window(items, start, limit)
	// Jellyfin counts the episodes of the page, not all of them.
	h.writeListed(w, r, user, page, start, len(page), options)
}

// upcomingItems lists the episodes upcoming lists user, under parent when
// hasParent is set.
func (h *Handler) upcomingItems(ctx context.Context, user accounts.User, parent accounts.ID, hasParent bool) ([]library.Item, error) {
	states, err := h.Library.NextUp(ctx, user)
	if err != nil {
		return nil, err
	}
	favorites, err := h.UserData.Favorites(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	hidden, err := h.Library.HiddenTitles(ctx, user)
	if err != nil {
		return nil, err
	}
	dropped, err := h.UserData.DroppedSeries(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	// The hidden series, and those dropped on a tracking service, count
	// as seen, so that none is followed.
	seen := maps.Clone(hidden)
	if seen == nil {
		seen = map[accounts.ID]bool{}
	}
	maps.Copy(seen, dropped)
	kept := make(map[accounts.ID]library.NextUpSeries, len(states))
	for _, s := range states {
		kept[s.Series] = s
	}
	var followed []accounts.ID
	for _, s := range states {
		if s.Played && !seen[s.Series] {
			seen[s.Series] = true
			followed = append(followed, s.Series)
		}
	}
	// Favorites are items of every kind. Favorite episodes, which name
	// their series, are left out; of the others, only series have rows.
	for _, e := range favorites {
		if _, ok := kept[e.Item]; ok && e.Series == (accounts.ID{}) && !seen[e.Item] {
			seen[e.Item] = true
			followed = append(followed, e.Item)
		}
	}
	if hasParent {
		within, err := h.Library.Within(ctx, followed, parent)
		if err != nil {
			return nil, err
		}
		followed = slices.DeleteFunc(followed, func(id accounts.ID) bool { return !within[id] })
	}
	from := library.UpcomingFrom(h.now())
	var picks []library.SeriesEpisode
	for _, id := range followed {
		for _, u := range kept[id].Upcoming {
			if !u.At.Before(from) {
				picks = append(picks, library.SeriesEpisode{Series: id, Episode: u.ID})
			}
		}
	}
	described, err := h.Library.NextUpEpisodes(ctx, user, picks)
	if err != nil {
		return nil, err
	}
	items := make([]library.Item, 0, len(picks))
	for _, p := range picks {
		if item, ok := described[p.Episode]; ok {
			items = append(items, item)
		}
	}
	// The parent's own series come after the followed ones. A parent that
	// is no library lists its children, such as a series' seasons, which
	// add nothing.
	if hasParent {
		page, err := h.Library.Latest(ctx, user, parent, upcomingLibrarySeries)
		if err != nil && !errors.Is(err, library.ErrNotFound) {
			return nil, err
		}
		var others []accounts.ID
		for _, item := range page.Items {
			if item.Kind == library.KindSeries && !seen[item.ID] {
				seen[item.ID] = true
				others = append(others, item.ID)
			}
		}
		known, err := h.Library.KnownSeries(ctx, user, others)
		if err != nil {
			return nil, err
		}
		// Their episodes are listed at once, from what is kept; none are
		// when they could not be recorded.
		listed, err := h.Library.SeriesEpisodes(library.DescribedOnly(ctx), user, known)
		if err == nil {
			for _, series := range known {
				items = append(items, listed[series]...)
			}
		}
	}
	items = slices.DeleteFunc(items, func(e library.Item) bool { return e.PremiereDate == nil || e.PremiereDate.Before(from) })
	slices.SortStableFunc(items, func(a, b library.Item) int {
		return cmp.Or(a.PremiereDate.Compare(*b.PremiereDate),
			cmp.Compare(strings.ToLower(a.SeriesName), strings.ToLower(b.SeriesName)),
			cmp.Compare(a.ShownPlace().Season, b.ShownPlace().Season),
			cmp.Compare(a.ShownPlace().Episode, b.ShownPlace().Episode))
	})
	return items, nil
}

// upcomingLibrarySeries is how many of a library's first series Upcoming
// in it looks at, followed or not: its first catalog page.
const upcomingLibrarySeries = 50

// before reports whether date a comes strictly before date b, a missing
// date coming before any other.
func before(a, b *time.Time) bool {
	switch {
	case a == nil:
		return b != nil
	case b == nil:
		return false
	}
	return a.Before(*b)
}

// stateFilter narrows a listing to what the user did with its items.
type stateFilter struct {
	favorite, notFavorite, played, unplayed, resumable, likes, dislikes, favoriteOrLikes bool
}

// stateFilterOf reads the user-state conditions of a listing, from Filters
// (repeated or comma-separated) and from isFavorite and isPlayed.
func stateFilterOf(r *http.Request) (stateFilter, bool) {
	var f stateFilter
	for _, raw := range listQuery(r, "filters") {
		switch strings.ToLower(raw) {
		case "isfavorite":
			f.favorite = true
		case "isplayed":
			f.played = true
		case "isunplayed":
			f.unplayed = true
		case "isresumable":
			f.resumable = true
		case "likes":
			f.likes = true
		case "dislikes":
			f.dislikes = true
		case "isfavoriteorlikes":
			f.favoriteOrLikes = true
		}
	}
	if value, set := boolQuery(r, "isFavorite"); set {
		f.favorite, f.notFavorite = f.favorite || value, f.notFavorite || !value
	}
	if value, set := boolQuery(r, "isPlayed"); set {
		f.played, f.unplayed = f.played || value, f.unplayed || !value
	}
	return f, f != stateFilter{}
}

// keeps reports whether the user's state lets the filter keep item: all
// conditions must hold.
func (f stateFilter) keeps(item library.Item, state userState) bool {
	return f.keepsData(state.of(item), state.resumable(item))
}

// keepsData reports whether what the user did with an item, data, and
// whether they can resume it let the filter keep the item.
func (f stateFilter) keepsData(data UserItemData, resumable bool) bool {
	likes := data.Likes != nil && *data.Likes
	return (!f.favorite || data.IsFavorite) && (!f.notFavorite || !data.IsFavorite) &&
		(!f.played || data.Played) && (!f.unplayed || !data.Played) &&
		(!f.resumable || resumable) && (!f.likes || likes) && (!f.dislikes || !likes) &&
		(!f.favoriteOrLikes || data.IsFavorite || likes)
}

// stateIDs lists, from the user's data, the items that may pass the
// filter: those the user marked, with the series and seasons of marked
// episodes. ok is false when the filter only excludes items, which the
// user's data cannot list.
func (h *Handler) stateIDs(ctx context.Context, user accounts.User, f stateFilter) ([]accounts.ID, bool, error) {
	var entries []userdata.Entry
	var err error
	switch {
	case f.favorite || f.favoriteOrLikes || f.likes:
		var favorites, liked []userdata.Entry
		if favorites, err = h.UserData.Favorites(ctx, user.ID); err == nil && (f.likes || f.favoriteOrLikes) {
			liked, err = h.UserData.Liked(ctx, user.ID)
		}
		entries = append(favorites, liked...)
	case f.resumable:
		entries, err = h.UserData.Resumable(ctx, user.ID)
	case f.played:
		entries, err = h.UserData.Played(ctx, user.ID)
	default:
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	ids := entryIDs(entries)
	if f.played || f.resumable {
		// Series and seasons are played, or resumable, through their
		// episodes.
		seen := map[accounts.ID]bool{}
		for _, id := range ids {
			seen[id] = true
		}
		for _, e := range entries {
			for _, parent := range []accounts.ID{e.Season, e.Series} {
				if parent != (accounts.ID{}) && !seen[parent] {
					seen[parent] = true
					ids = append(ids, parent)
				}
			}
		}
	}
	return ids, true, nil
}

// stateCandidates describes the items of ids that listing r may keep (see
// historyItems), but the titles the user hid.
func (h *Handler) stateCandidates(r *http.Request, user accounts.User, ids []accounts.ID) ([]library.Item, error) {
	items, err := h.historyItems(r, user, ids)
	if err != nil {
		return nil, err
	}
	hidden, err := h.Library.HiddenTitles(r.Context(), user)
	return hidden.Without(items), err
}

// historyItems describes, in order, the items of ids of the kinds listing
// r keeps (see itemTypeFilter): the others are left out unread. The titles
// of the user's local folders are those of their orders by name (see
// localTitlesByID), as their listings show them, rather than described one
// by one: the 6,000 played titles of a folder took 3 seconds so. A title
// no order holds, one the user hid or may not see among them, is
// described as the other items are, then left out as before.
func (h *Handler) historyItems(r *http.Request, user accounts.User, ids []accounts.ID) ([]library.Item, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	ctx := r.Context()
	kinds := listedKinds(itemTypeFilter(r))
	var local map[accounts.ID]*library.Item
	if kinds == nil || slices.Contains(kinds, library.KindMovie) {
		var err error
		if local, err = h.localTitlesByID(ctx, user); err != nil {
			return nil, err
		}
	}
	rest := make([]accounts.ID, 0, len(ids))
	for _, id := range ids {
		if local[id] == nil {
			rest = append(rest, id)
		}
	}
	described, err := h.Library.ItemsOf(ctx, user, rest, kinds)
	if err != nil {
		return nil, err
	}
	byID := make(map[accounts.ID]int, len(described))
	for i, item := range described {
		byID[item.ID] = i
	}
	items := make([]library.Item, 0, len(ids))
	for _, id := range ids {
		if item := local[id]; item != nil {
			items = append(items, *item)
		} else if i, ok := byID[id]; ok {
			items = append(items, described[i])
		}
	}
	return items, nil
}

// titleKinds are the kinds of titles: a title's kind may change as it is
// described (a title shown as a movie or as a series), so that a listing
// that keeps one of them describes all of them (see listedKinds).
var titleKinds = []library.Kind{library.KindMovie, library.KindSeries, library.KindVideo, library.KindFolder}

// listedKinds lists the kinds of items keep keeps, every title kind when it
// keeps one (see titleKinds); nil when it keeps every kind.
func listedKinds(keep func(library.Item) bool) []library.Kind {
	var kinds []library.Kind
	every, titles := true, false
	for kind := range itemTypes {
		switch {
		case !keep(library.Item{Kind: kind}):
			every = false
		case slices.Contains(titleKinds, kind):
			titles = true
		default:
			kinds = append(kinds, kind)
		}
	}
	if every {
		return nil
	}
	if titles {
		kinds = append(kinds, titleKinds...)
	}
	return kinds
}

// localTitlesByID returns the titles of the user's local folders, by
// their IDs, from each folder's order by name (see storedOrder), which the
// folder's listings read: within the user's parental control, but the
// titles they hid. The titles are the orders' own, to be read only. A
// folder whose order is not kept is left out, its titles described one by
// one: sorting every folder's order after a scan or an edit, for a page
// of favorites, took ten times longer than describing them.
func (h *Handler) localTitlesByID(ctx context.Context, user accounts.User) (map[accounts.ID]*library.Item, error) {
	libraries, err := h.Library.LocalLibraries(ctx, user)
	if err != nil {
		return nil, err
	}
	titles := map[accounts.ID]*library.Item{}
	for _, parent := range libraries {
		order, kept, err := h.keptStoredOrder(ctx, user, parent, titleSort{key: "SortName"})
		if err != nil {
			return nil, err
		}
		if !kept {
			continue
		}
		for i := range order.items {
			titles[order.items[i].ID] = &order.items[i]
		}
	}
	return titles, nil
}

// stateListing answers a listing narrowed to what the user did.
func (h *Handler) stateListing(w http.ResponseWriter, r *http.Request, user accounts.User, f stateFilter, parent accounts.ID, hasParent bool, start, limit int) {
	var ids []accounts.ID
	var listed bool
	var err error
	if hasParent && (f.played || f.resumable) && !f.favorite && !f.favoriteOrLikes && !f.likes {
		if kinds := listedKinds(itemTypeFilter(r)); len(kinds) == 1 && kinds[0] == library.KindEpisode {
			ids, listed, err = h.Library.SeriesHistory(r.Context(), user.ID, parent, f.resumable)
		}
	}
	if err == nil && !listed {
		ids, listed, err = h.stateIDs(r.Context(), user, f)
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	if !listed {
		h.excludingListing(w, r, user, f, parent, hasParent, start, limit)
		return
	}
	items, err := h.stateCandidates(r, user, ids)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	h.writeUserListing(w, r, user, items, f.keeps, parent, hasParent, start, limit)
}

// storedStateListing answers a listing of the titles of parent through its
// folders that a state filter narrows, or that a sort key reading the
// user's state orders (see stateSortKeys), when Polyfin stores parent's
// titles and their order by name holds every one (see storedOrder), and
// reports whether it did. It reads what the user did with every title of
// the order at once, keeps those of the request's types and letters that
// f keeps, sorts them as asked (see sortListed), titles of one value in
// the order by name, and describes those of the page alone: its total
// counts every title kept. Described one by one from the user's data, the
// played titles of a folder of 20,000 took 3 seconds. Other listings are
// not answered here: those of episodes or seasons, which the order holds
// none of, and those a genre, studio, tag or year narrows (see
// stateListing).
func (h *Handler) storedStateListing(w http.ResponseWriter, r *http.Request, user accounts.User, f stateFilter, parent accounts.ID, start, limit int) bool {
	keep := itemTypeFilter(r)
	if !titlesThrough(r) || keep(library.Item{Kind: library.KindEpisode}) || keep(library.Item{Kind: library.KindSeason}) {
		return false
	}
	if names, _ := nameFilterOf(r); names.requested() {
		return false
	}
	ctx := r.Context()
	stored, err := h.Library.Stores(ctx, user, parent)
	if err != nil {
		h.browseError(w, r, err)
		return true
	}
	if !stored {
		return false
	}
	order, err := h.storedOrder(ctx, user, parent, "", ratingFilterOf(bindErrors{}, r), titleSort{key: "SortName"})
	switch {
	case ctx.Err() != nil:
		// The app gave up waiting.
		return true
	case errors.Is(err, errNotLibrary) || errors.Is(err, errNotStored):
		// The user's libraries changed meanwhile.
		return false
	case err != nil:
		h.browseError(w, r, err)
		return true
	case !order.whole:
		return false
	}
	keeps, inRange := byKind(keep), letterRange(r)
	titles := order.items
	var places []int32
	for i := range titles {
		if item := &titles[i]; keeps(item.Kind) && inRange(sortName(*item)) {
			places = append(places, int32(i))
		}
	}
	at := func(i int) *library.Item { return &titles[places[i]] }
	marks, err := h.userMarksOf(ctx, user, len(places), at)
	if err == nil && readsPlayed(r, f) {
		err = h.withSeriesContents(ctx, user, marks, len(places), at)
	}
	if err != nil {
		h.internalError(w, r, err)
		return true
	}
	places = slices.DeleteFunc(places, func(place int32) bool { return !f.keeps(titles[place], marks) })
	added := h.firstSeenOf(r, user, titles, places)
	sortPlaces(r, titles, order.keys, places, marks, added)
	shown := window(places, start, limit)
	page := make([]library.Item, len(shown))
	for i, place := range shown {
		page[i] = titles[place]
		if date, ok := added[page[i].ID]; ok {
			page[i].Added = date
		}
	}
	err = h.withContents(ctx, user, marks, page, true)
	var state userState
	if err == nil {
		state, err = h.withDescribed(ctx, user, marks, page)
	}
	if err != nil {
		h.internalError(w, r, err)
		return true
	}
	writeJSON(w, http.StatusOK, QueryResult{Items: h.listDtos(r, user, page, requestedFields(r), state), TotalRecordCount: len(places), StartIndex: start})
	return true
}

// withSeriesContents is withContents over the n titles at gives, read in
// place, for whether their series are played.
func (h *Handler) withSeriesContents(ctx context.Context, user accounts.User, state userState, n int, at func(int) *library.Item) error {
	var series []library.Item
	for i := range n {
		if item := at(i); item.Kind == library.KindSeries && item.Contents == nil && state.counts[item.ID].Played > 0 {
			series = append(series, library.Item{ID: item.ID, Kind: item.Kind})
		}
	}
	return h.withContents(ctx, user, state, series, false)
}

// firstSeenOf returns the dates added of the titles at places of titles
// that tell none and that a catalog of the user's libraries dates, read
// as withFirstSeen reads them, when the listing sorts by DateCreated: nil
// otherwise, or when they cannot be read. The others keep the date
// dateAdded gives them.
func (h *Handler) firstSeenOf(r *http.Request, user accounts.User, titles []library.Item, places []int32) map[accounts.ID]*time.Time {
	if !slices.ContainsFunc(listQuery(r, "sortBy"), func(key string) bool { return strings.EqualFold(key, "DateCreated") }) {
		return nil
	}
	var undated []int32
	for _, place := range places {
		if item := &titles[place]; item.Added == nil && (item.Kind == library.KindMovie || item.Kind == library.KindSeries || item.Kind == library.KindVideo) {
			undated = append(undated, place)
		}
	}
	seen, err := h.Library.FirstSeenTimes(r.Context(), user, len(undated), func(i int) accounts.ID { return titles[undated[i]].ID })
	if err != nil {
		h.Logger.Debug("The dates titles were first seen could not be read", "error", err)
		return nil
	}
	if len(seen) == 0 {
		return nil
	}
	now := h.now()
	added := make(map[accounts.ID]*time.Time, len(seen))
	for _, place := range undated {
		item := &titles[place]
		if first, ok := seen[item.ID]; ok {
			date := library.AddedOn(first, item.PremiereDate, now)
			added[item.ID] = &date
		}
	}
	return added
}

// sortPlaces sorts places, the positions in the order by name titles of
// the titles a listing keeps, as sortItems sorts titles: each title's
// values for the sort keys are read once (see sortPlacesBy), and titles
// of one value keep the order by name. nameKeys are the order's keys, and
// added holds the dates added read for titles that tell none (see
// firstSeenOf).
func sortPlaces(r *http.Request, titles []library.Item, nameKeys []string, places []int32, state userState, added map[accounts.ID]*time.Time) {
	keys, orders := listQuery(r, "sortBy"), listQuery(r, "sortOrder")
	random := slices.ContainsFunc(keys, func(key string) bool { return strings.EqualFold(key, "Random") })
	if len(keys) > 0 {
		sortPlacesBy(compareBySortKeys(keys, orders), titles, nameKeys, places, state, added)
	}
	if random {
		rand.Shuffle(len(places), func(i, j int) { places[i], places[j] = places[j], places[i] })
	}
}

// sortPlacesBy sorts places stably by sorts, the sortBy keys compareBy
// compares by (see compareBySortKeys), each in its direction. SortName
// reads the dense rank of a title's key in nameKeys, equal keys sharing
// one, so that the keys after it order the titles of one name. Name
// compares the names shown, as compareBy does. The values read are held
// for SortName and the keys sortValue reads alone.
func sortPlacesBy(sorts []sortKey, titles []library.Item, nameKeys []string, places []int32, state userState, added map[accounts.ID]*time.Time) {
	var ranks []int32
	rank := func(place int32) int64 {
		if ranks == nil {
			ranks = make([]int32, len(nameKeys))
			for i := 1; i < len(nameKeys); i++ {
				ranks[i] = ranks[i-1]
				if nameKeys[i] != nameKeys[i-1] {
					ranks[i]++
				}
			}
		}
		return int64(ranks[place])
	}
	// The values of the j-th key, one for each place: nil for a key
	// sortValue reads none of, which compareBy compares.
	values := make([][]int64, len(sorts))
	for j, key := range sorts {
		// Lowered already, so that sortValue reads it without a copy per title.
		name := key.name == "sortname"
		for i, place := range places {
			var value int64
			if name {
				value = rank(place)
			} else {
				var read bool
				if value, read = sortValue(key.name, &titles[place], state, added); !read {
					break
				}
			}
			if values[j] == nil {
				values[j] = make([]int64, len(places))
			}
			values[j][i] = value
		}
	}
	positions := make([]int32, len(places))
	for i := range positions {
		positions[i] = int32(i)
	}
	slices.SortStableFunc(positions, func(x, y int32) int {
		for j, key := range sorts {
			var result int
			if read := values[j]; read != nil {
				result = cmp.Compare(read[x], read[y])
			} else {
				result = compareBy(key.name, titles[places[x]], titles[places[y]], state)
			}
			if key.descending {
				result = -result
			}
			if result != 0 {
				return result
			}
		}
		return 0
	})
	sorted := make([]int32, len(places))
	for i, position := range positions {
		sorted[i] = places[position]
	}
	copy(places, sorted)
}

// sortValue is the value of item that key sorts by as compareBy compares
// it, as a number, and whether key reads one: a missing date or play
// date the least.
func sortValue(key string, item *library.Item, state userState, added map[accounts.ID]*time.Time) (int64, bool) {
	date := func(at *time.Time) int64 {
		if at == nil {
			return math.MinInt64
		}
		return at.UnixNano()
	}
	data := state.data[item.ID]
	switch strings.ToLower(key) {
	case "dateplayed", "seriesdateplayed":
		return date(data.LastPlayed), true
	case "playcount":
		return int64(data.PlayCount), true
	case "isplayed", "isunplayed":
		return truth(state.of(*item).Played != strings.EqualFold(key, "IsUnplayed")), true
	case "isfavoriteorliked":
		likes := data.Likes()
		return truth(data.Favorite || likes != nil && *likes), true
	case "premieredate", "productionyear":
		return date(item.PremiereDate), true
	case "datecreated":
		if at, ok := added[item.ID]; ok {
			return date(at), true
		}
		return date(dateAdded(item)), true
	}
	return 0, false
}

// truth sorts false before true, as compareBool does.
func truth(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// readsPlayed reports whether a listing keeps or sorts its items by
// whether they are played: a series is once each of its episodes is, which
// its description tells (see withContents).
func readsPlayed(r *http.Request, f stateFilter) bool {
	return f.played || f.unplayed || slices.ContainsFunc(listQuery(r, "sortBy"), func(key string) bool {
		return strings.EqualFold(key, "IsPlayed") || strings.EqualFold(key, "IsUnplayed")
	})
}

// stateSorted reports whether a listing sorts first by a key that reads
// the user's state (see stateSortKeys).
func stateSorted(r *http.Request) bool {
	sorts := listQuery(r, "sortBy")
	return len(sorts) > 0 && slices.ContainsFunc(stateSortKeys, func(key string) bool { return strings.EqualFold(key, sorts[0]) })
}

// writeUserListing answers a listing of items, listed from the user's
// data, as stateListing does: those of the request's types and letters,
// ratings and parent, that keeps keeps given the user's state, sorted as
// asked and paged; TotalRecordCount counts them all.
func (h *Handler) writeUserListing(w http.ResponseWriter, r *http.Request, user accounts.User, items []library.Item,
	keeps func(library.Item, userState) bool, parent accounts.ID, hasParent bool, start, limit int) {
	keep, inRange := itemTypeFilter(r), letterRange(r)
	items = slices.DeleteFunc(items, func(item library.Item) bool { return !keep(item) || !inRange(sortName(item)) })
	items, err := h.Library.RatingFiltered(r.Context(), user, items)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	marks, err := h.userMarks(r.Context(), user, items)
	if err == nil {
		err = h.withContents(r.Context(), user, marks, items, false)
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	items = slices.DeleteFunc(items, func(item library.Item) bool { return !keeps(item, marks) })
	if hasParent {
		items = h.keepUnder(r, user, items, parent)
	}
	items = h.sortListed(r, user, items, marks)
	page := window(items, start, limit)
	err = h.withContents(r.Context(), user, marks, page, true)
	var state userState
	if err == nil {
		state, err = h.withDescribed(r.Context(), user, marks, page)
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, QueryResult{Items: h.listDtos(r, user, page, requestedFields(r), state), TotalRecordCount: len(items), StartIndex: start})
}

// keepUnder keeps the items under parent, as keepWithin does: when Polyfin
// stores parent's titles, the titles of its order by name (see
// storedOrder) and their seasons and episodes are found there at once,
// rather than through the folders above each, which describes them: the
// 4,000 played episodes of a shows folder took 9 seconds so. When parent
// is an addon's library, those of its catalog are (see catalogMembers):
// all of them, and those alone, once its order by name is kept whole. The
// others are placed as keepWithin places them.
func (h *Handler) keepUnder(r *http.Request, user accounts.User, items []library.Item, parent accounts.ID) []library.Item {
	ctx := r.Context()
	in, whole, catalog, err := h.catalogMembers(ctx, user, parent, "", items)
	if err != nil {
		h.Logger.Debug("The titles of a catalog could not be told", "library", parent, "error", err)
		catalog = false
	}
	if catalog && whole {
		return slices.DeleteFunc(items, func(item library.Item) bool { return !in(item) })
	}
	titles := map[accounts.ID]bool{}
	if stored, err := h.Library.Stores(ctx, user, parent); err == nil && stored {
		if order, err := h.storedOrder(ctx, user, parent, "", ratingFilterOf(bindErrors{}, r), titleSort{key: "SortName"}); err == nil {
			for i := range order.items {
				titles[order.items[i].ID] = true
			}
		}
	}
	found := func(item library.Item) bool { return titles[item.ID] || titles[item.SeriesID] || catalog && in(item) }
	return h.keepWithin(ctx, user, items, parent, found)
}

// excludingListing lists the children of a folder the filter keeps, for
// filters that exclude items (unplayed, not favorite, not liked), in the
// folder's order, from as many of its children as the page needs (see
// readWithout). It reads what the listing of the folder would, narrowed
// as the request asks (see listingContext): a recursive listing of a
// collection library's titles reads those of its collections. Without a
// folder, it lists what parentlessListing can, and none else.
func (h *Handler) excludingListing(w http.ResponseWriter, r *http.Request, user accounts.User, f stateFilter, parent accounts.ID, hasParent bool, start, limit int) {
	if !hasParent {
		if !h.parentlessListing(w, r, user, f, start, limit) {
			writeJSON(w, http.StatusOK, QueryResult{Items: []BaseItemDto{}, StartIndex: start})
		}
		return
	}
	genre, ok := h.genreFilter(r, user, parent)
	if !ok {
		writeJSON(w, http.StatusOK, QueryResult{Items: []BaseItemDto{}, StartIndex: start})
		return
	}
	keep := itemTypeFilter(r)
	keeps := func(item library.Item, state userState) bool { return keep(item) && f.keeps(item, state) }
	page, total, whole, err := h.readWithout(listingContext(r, keep), user, parent, genre, keeps, true, start, limit)
	if err != nil {
		h.browseError(w, r, err)
		return
	}
	items, err := h.dtos(r, user, page, requestedFields(r), nil)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	if !whole {
		w.Header().Set(partialTotalHeader, "true")
	}
	writeJSON(w, http.StatusOK, QueryResult{Items: items, TotalRecordCount: total, StartIndex: start})
}

// sortItems orders items by the request's sortBy and sortOrder, by name
// when none is given, and by name among equals.
func sortItems(r *http.Request, items []library.Item, state userState) {
	order := sortedOrder(r, items, state)
	sorted := make([]library.Item, len(items))
	for i, k := range order {
		sorted[i] = items[k]
	}
	copy(items, sorted)
}

// sortedOrder returns the indexes of items in the order sortItems puts
// them in: Random shuffles them.
func sortedOrder(r *http.Request, items []library.Item, state userState) []int {
	keys := listQuery(r, "sortBy")
	if len(keys) == 0 {
		keys = []string{"SortName"}
	}
	sorts := compareBySortKeys(keys, listQuery(r, "sortOrder"))
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(x, y int) int {
		a, b := &items[x], &items[y]
		if result := compareKeys(sorts, *a, *b, state); result != 0 {
			return result
		}
		return compareBy("SortName", *a, *b, state)
	})
	if slices.ContainsFunc(keys, func(key string) bool { return strings.EqualFold(key, "Random") }) {
		rand.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	}
	return order
}

// compareKeys orders a and b by sorts, the sort keys compareBy compares
// by (see compareBySortKeys), in turn, each ascending unless it is
// descending.
func compareKeys(sorts []sortKey, a, b library.Item, state userState) int {
	for _, key := range sorts {
		result := compareBy(key.name, a, b, state)
		if key.descending {
			result = -result
		}
		if result != 0 {
			return result
		}
	}
	return 0
}

// sortKey is a sortBy key a sort compares by, lowered, and whether the
// request sorts by it descending.
type sortKey struct {
	name       string
	descending bool
}

// sortKeysOf returns the sortBy keys a sort walks for each two items it
// compares: of keys, those known names (lowered, as the sort's comparison
// lowers them), the first time each is asked, lowered, each descending as
// descending tells of the place keys asks it at. The others change no
// order: a key known does not name compares no two items apart, and one
// asked again none its first ask left equal. However many keys a request
// sends, a sort so walks at most len(known) of them.
func sortKeysOf(keys []string, descending func(i int) bool, known []string) []sortKey {
	var sorts []sortKey
	for i, key := range keys {
		key = strings.ToLower(key)
		if slices.Contains(known, key) && !slices.ContainsFunc(sorts, func(s sortKey) bool { return s.name == key }) {
			sorts = append(sorts, sortKey{name: key, descending: descending(i)})
		}
	}
	return sorts
}

// compareBySortKeys returns the sortBy keys compareBy compares by (see
// sortKeysOf), each descending as orders, the sortOrder values, ask (see
// descendingAt).
func compareBySortKeys(keys, orders []string) []sortKey {
	return sortKeysOf(keys, func(i int) bool { return descendingAt(orders, i) }, compareByKeys)
}

// descendingAt reports whether the sortOrder values orders sort the i-th
// sortBy key descending: each key takes its own, and a single value
// applies to every key.
func descendingAt(orders []string, i int) bool {
	if i < len(orders) {
		return strings.EqualFold(orders[i], "Descending")
	}
	return len(orders) == 1 && strings.EqualFold(orders[0], "Descending")
}

// compareByKeys are the sortBy keys compareBy compares by, lowered: a key
// compareBy is taught goes here too, or sorts drop it (see sortKeysOf).
var compareByKeys = []string{"sortname", "name", "seriessortname", "indexnumber", "parentindexnumber", "dateplayed", "seriesdateplayed",
	"playcount", "isplayed", "isunplayed", "isfavoriteorliked", "premieredate", "productionyear", "datecreated", "communityrating",
	"criticrating", "runtime"}

func compareBy(key string, a, b library.Item, state userState) int {
	da, db := state.data[a.ID], state.data[b.ID]
	switch strings.ToLower(key) {
	case "sortname":
		return compareSortNames(a, b)
	case "name", "seriessortname":
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	case "indexnumber":
		_, numberA := listedNumbers(a)
		_, numberB := listedNumbers(b)
		return cmp.Compare(numberA, numberB)
	case "parentindexnumber":
		seasonA, _ := listedNumbers(a)
		seasonB, _ := listedNumbers(b)
		return cmp.Compare(seasonA, seasonB)
	case "dateplayed", "seriesdateplayed":
		switch {
		case before(da.LastPlayed, db.LastPlayed):
			return -1
		case before(db.LastPlayed, da.LastPlayed):
			return 1
		}
	case "playcount":
		return cmp.Compare(da.PlayCount, db.PlayCount)
	case "isplayed":
		return compareBool(state.of(a).Played, state.of(b).Played)
	case "isunplayed":
		return compareBool(!state.of(a).Played, !state.of(b).Played)
	case "isfavoriteorliked":
		likes := func(d userdata.Data) bool { l := d.Likes(); return l != nil && *l }
		return compareBool(da.Favorite || likes(da), db.Favorite || likes(db))
	case "premieredate", "productionyear":
		switch {
		case before(a.PremiereDate, b.PremiereDate):
			return -1
		case before(b.PremiereDate, a.PremiereDate):
			return 1
		}
	case "datecreated":
		// The date a title tells as added (see dateAdded): a catalog
		// title's first-seen day, then its release (see library.AddedOn),
		// an IPTV source's or local folder's own date, a title to come
		// none. A listing dates its titles before (see sortListed).
		return compareDates(dateAdded(&a), dateAdded(&b))
	case "communityrating":
		return cmp.Compare(a.CommunityRating, b.CommunityRating)
	case "criticrating":
		// A title without one comes before any, as one without a
		// community rating does.
		return cmp.Compare(criticRating(a), criticRating(b))
	case "runtime":
		return cmp.Compare(a.Runtime, b.Runtime)
	}
	return 0
}

// listedNumbers returns the ParentIndexNumber and IndexNumber an item is
// listed with: an episode's season and number where its series' order
// shows it (see library.Item.ShownPlace), a season's number as its
// IndexNumber.
func listedNumbers(item library.Item) (season, number int) {
	if item.Kind == library.KindEpisode {
		place := item.ShownPlace()
		return place.Season, place.Episode
	}
	return item.ParentIndexNumber, item.IndexNumber
}

// compareSortNames orders a and b by their sort names (see sortName).
// Two episodes without a sort name set compare their numbers, then their
// names, as their sort names would, without making them.
func compareSortNames(a, b library.Item) int {
	if a.Kind == library.KindEpisode && b.Kind == library.KindEpisode && a.SortName == "" && b.SortName == "" {
		seasonA, numberA := listedNumbers(a)
		seasonB, numberB := listedNumbers(b)
		if c := cmp.Or(cmp.Compare(seasonA, seasonB), cmp.Compare(numberA, numberB)); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(strings.TrimSpace(a.Name)), strings.ToLower(strings.TrimSpace(b.Name)))
	}
	return strings.Compare(sortName(a), sortName(b))
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// criticRating is an item's critic rating, -1 when it has none.
func criticRating(item library.Item) float64 {
	if item.CriticRating == nil {
		return -1
	}
	return *item.CriticRating
}
