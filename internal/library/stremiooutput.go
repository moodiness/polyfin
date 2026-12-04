package library

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/stremio"
)

// The addon Polyfin gives Stremio and Nuvio apps (see the jellyfin
// package's stremiooutput.go) lists, describes and plays what the user's
// Jellyfin apps do: the movies and series of their libraries, those of
// Polyfin's own sources, local folders, network shares and IPTV sources,
// and those of addons' catalogs, the videos of home videos folders, and
// the channels of the user's IPTV sources. A library of Polyfin's own
// sources is read from what the source stores, a window at a time; one of
// an addon's catalog as the Jellyfin listing of it reads it, through the
// catalog pages Polyfin keeps, so that no addon is asked more than that
// listing would ask it. Descriptions are those Jellyfin apps get, and so
// are the versions, from Polyfin's own sources and from stream addons
// alike (see the jellyfin package's stremioVersions).

// AppCatalog is a library of the user's that the addon for Stremio apps
// lists: of movies, of series, of a local folder's home videos, or of an
// addon's collections (see AppCollections). Searched is set when its
// listing searches: a library of Polyfin's own sources always, one of an
// addon's catalog of titles when the addon searches it.
type AppCatalog struct {
	ID       accounts.ID
	Name     string
	Kind     Kind
	Searched bool
}

// appLibrary reports whether the addon for Stremio apps lists l, and the
// kind of its entries: a library of movies or of series, not of music, nor
// one whose titles' kinds its catalog does not tell, a home videos
// folder's, whose titles are videos, and an addon's collection catalog's,
// whose entries are collections.
func appLibrary(l library) (Kind, bool) {
	if l.addon.addon.HasMusic() || l.mixed {
		return "", false
	}
	if own(l.addon.addon) && l.catalog.Type == VideoType {
		return KindVideo, true
	}
	if collectionLibrary(l) {
		return KindCollection, true
	}
	return listedKind(l.catalog.Type)
}

// AppCatalogs lists the user's libraries the addon for Stremio apps lists,
// in order (see appLibrary). The libraries the user hides are not theirs.
func (s *Service) AppCatalogs(ctx context.Context, user accounts.User) ([]AppCatalog, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	var catalogs []AppCatalog
	for _, l := range v.libraries {
		if kind, ok := appLibrary(l); ok {
			catalogs = append(catalogs, AppCatalog{ID: l.item.ID, Name: l.item.Name, Kind: kind,
				Searched: kind != KindCollection && (own(l.addon.addon) || searchable(l.catalog))})
		}
	}
	return catalogs, nil
}

// AppWindow is a window of the titles of an AppCatalog: Next is where in
// the catalog the next window starts, End is set when none follows.
type AppWindow struct {
	Items []Item
	Next  int
	End   bool
}

// appScan bounds the titles of its catalog a window reads: a user whose
// parental control, blocked genres or hidden titles leave most titles out
// gets fewer titles than asked only once a window read as many without
// finding them.
const appScan = 20_000

// maxAppRead bounds one read of a catalog's window: the reads grow from
// the count asked to it while the user's listings leave titles out.
const maxAppRead = 1_000

// AppTitles lists count of the titles of catalog, one of the user's
// AppCatalogs, from start in the catalog, those search names when set, as
// the user may see them: parental control, blocked genres and hidden
// titles leave titles out, as they do in Jellyfin apps.
//
// A library of an addon's catalog is read as addonWindow reads it. One of
// Polyfin's own sources is read a window of the source's stored list at a
// time, in one query: a window deep in the catalog reads no title before
// it. Reads go on, each twice as long as the one before up to maxAppRead,
// until the window holds count titles or the catalog ends, appScan titles
// at most. Titles are recorded as listings record them.
func (s *Service) AppTitles(ctx context.Context, user accounts.User, catalog accounts.ID, search string, start, count int) (AppWindow, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return AppWindow{}, err
	}
	l, ok := v.library(catalog)
	kind, listed := appLibrary(l)
	if !ok || !listed {
		return AppWindow{}, ErrNotFound
	}
	if !own(l.addon.addon) {
		return s.addonWindow(ctx, v, l, search, start, count)
	}
	window := AppWindow{Next: start}
	for scanned, read := 0, count; len(window.Items) < count && scanned < appScan; read = min(2*read, maxAppRead) {
		want := withinMax(window.Next, min(read, appScan-scanned), l.maxItems)
		if want <= 0 {
			window.End = true
			break
		}
		metas, end, err := s.ownWindow(ctx, l, search, window.Next, want)
		if err != nil {
			return AppWindow{}, err
		}
		scanned += len(metas)
		items := make([]Item, 0, len(metas))
		records := make([]record, 0, len(metas))
		places := make([]int, 0, len(metas))
		for i, meta := range metas {
			item, r, err := s.titleItem(l.addon, l.catalog, meta, l.item.ID, v.country)
			if err != nil || item.Kind != kind {
				continue
			}
			items, records, places = append(items, item), append(records, r), append(places, i)
		}
		if err := s.save(ctx, records); err != nil {
			return AppWindow{}, err
		}
		shown := map[accounts.ID]bool{}
		kept, _ := s.visible(ctx, v, records)
		for _, r := range kept {
			shown[r.ID] = true
		}
		read := len(metas)
		for i, item := range items {
			if !shown[item.ID] || v.hidden.Hides(item) {
				continue
			}
			window.Items = append(window.Items, item)
			if len(window.Items) == count {
				// The window ends with this title: the next one starts
				// right after it.
				read = places[i] + 1
				end = end && read == len(metas)
				break
			}
		}
		window.Next += read
		if end || len(metas) == 0 {
			window.End = true
			break
		}
	}
	window.Items = s.overridden(window.Items)
	return window, nil
}

// addonWindow lists count of the titles of l, a library of an addon's
// catalog, from start, as the Jellyfin listing of the library from that
// start, of that length, lists them (see addonPage). A search reads the
// first page of the catalog's search, as Search reads the search
// catalogs: none for a catalog the addon does not search, and none past
// that page.
func (s *Service) addonWindow(ctx context.Context, v view, l library, search string, start, count int) (AppWindow, error) {
	if search == "" {
		page, err := s.addonPage(ctx, v, l, start, count)
		if err != nil {
			return AppWindow{}, err
		}
		s.translate(ctx, v, page.Items)
		return AppWindow{Items: s.overridden(page.Items), Next: start + len(page.Items), End: !page.More}, nil
	}
	if !searchable(l.catalog) || start > 0 {
		return AppWindow{Next: start, End: true}, nil
	}
	src := l.catalogSource()
	src.search, src.first = search, true
	metas, _, err := s.window(ctx, v, src, 0, min(count, searchLimit))
	if cutShort(err, len(metas)) {
		s.logger.Debug("A search ends at a catalog page the addon could not give", "catalog", src.catalog.ID, "error", err)
	} else if err != nil {
		return AppWindow{}, err
	}
	items := make([]Item, 0, len(metas))
	records := make([]record, 0, len(metas))
	for _, meta := range metas {
		if item, r, err := s.titleItem(l.addon, l.catalog, meta, l.item.ID, v.country); err == nil {
			items, records = append(items, item), append(records, r)
		}
	}
	if err := s.save(ctx, records); err != nil {
		return AppWindow{}, err
	}
	s.translate(ctx, v, items)
	return AppWindow{Items: s.overridden(items), Next: len(items), End: true}, nil
}

// appLookupWait bounds how long a page of an addon's catalog waits for
// the ratings and genres it looks up (see addonPage): as long as one
// lookup may take.
const appLookupWait = ratingLookupTime

// appLookupPoll is how often a page waiting for its lookups checks
// whether they ended.
const appLookupPoll = 20 * time.Millisecond

// addonPage reads count of the titles of l, a library of an addon's
// catalog, from start, as libraryChildren reads them for the Jellyfin
// listing: from the catalog pages Polyfin keeps, the addon asked only for
// those the listing asks, and the titles the user's listings leave out
// left out before they are counted, so that a page starts where the app
// asks. The listing of a page past the first opens the library, as an
// app scrolling it does (see WithOpening); the first page is read as
// apps' home rows read it, Stremio apps loading every catalog's first page
// at each start.
//
// For a user under parental control or blocked genres, the listing stops
// at the titles whose rating or genres are still looked up when its wait
// ends (see ratingWait), and Stremio apps take a short page as the
// catalog's end. So while such a page is short, it waits for the lookups
// its read started to end, and reads again once they learned something,
// appLookupWait at most: the read after the wait ends is the last.
func (s *Service) addonPage(ctx context.Context, v view, l library, start, count int) (Page, error) {
	if start > 0 {
		ctx = WithOpening(ctx)
		s.openedLibrary(l)
	}
	return s.awaitedPage(ctx, v, count, func(judged view) (Page, error) {
		return s.libraryChildren(ctx, judged, l, start, count, "", false)
	})
}

// awaitedPage reads a page of count entries with read, as the user of v
// sees it, and reads it again while it is short only as its titles wait
// for their rating, as addonPage tells.
func (s *Service) awaitedPage(ctx context.Context, v view, count int, read func(judged view) (Page, error)) (Page, error) {
	until := time.Now().Add(appLookupWait)
	for {
		judged := v
		judged.held, judged.lookups, judged.lookingUp = new(atomic.Bool), new(atomic.Int32), new(readLookups)
		if !v.deadline.IsZero() {
			judged.deadline = time.Now().Add(min(s.ratingWait, time.Until(until)))
		}
		page, err := read(judged)
		held := judged.held.Load()
		if err != nil || len(page.Items) >= count || !held || !time.Now().Before(until) || !awaitLookups(ctx, judged.lookingUp, until) {
			if held {
				v.held.Store(true)
			}
			return page, err
		}
	}
}

// awaitLookups waits for the lookups l counts to end, until until, and
// reports whether they learned some ratings or genres: a read again then
// lists more.
func awaitLookups(ctx context.Context, l *readLookups, until time.Time) bool {
	if l.started.Load() == 0 {
		return false
	}
	tick := time.NewTicker(appLookupPoll)
	defer tick.Stop()
	for l.running.Load() > 0 && time.Now().Before(until) {
		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
		}
	}
	return l.learned.Load() > 0
}

// AppPagedExactly reports whether the windows of catalog, one of the
// user's AppCatalogs, start where the app asks (see AppTitles): those of
// an addon's catalog always, those of Polyfin's own sources while the
// user's listings leave none of their titles out. A window of another
// starts where the one before it ended.
func (s *Service) AppPagedExactly(ctx context.Context, user accounts.User, catalog accounts.ID) (bool, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return false, err
	}
	l, ok := v.library(catalog)
	if _, listed := appLibrary(l); !ok || !listed {
		return false, ErrNotFound
	}
	return !own(l.addon.addon) || !v.narrows() && len(v.hidden) == 0, nil
}

// ownWindow reads the titles [start, start+count) of the catalog of l, a
// library of one of Polyfin's own sources, those search names when set,
// from the source's stored list, and reports whether the catalog ends
// there.
func (s *Service) ownWindow(ctx context.Context, l library, search string, start, count int) ([]stremio.Meta, bool, error) {
	a := l.addon.addon
	switch {
	case a.IPTV():
		if s.iptv == nil {
			return nil, true, nil
		}
		metas, total, err := s.iptv.CatalogWindow(ctx, a.ID, l.catalog.Type, l.catalog.ID, l.genre, search, start, count)
		return metas, start+len(metas) >= total, err
	case a.Local():
		// A local folder's catalog has no genres (see readPage).
		if s.local == nil || l.genre != "" {
			return nil, true, nil
		}
		metas, err := s.local.CatalogWindow(ctx, a.ID, l.catalog.Type, l.catalog.ID, start, count, search)
		return metas, len(metas) < count, err
	}
	return nil, true, nil
}

// AppItem describes, for the addon for Stremio apps, a movie, a series, an
// episode or a home video the user may see, as Item describes it to their
// Jellyfin apps: of one of Polyfin's own sources or of an addon, one of
// the user's sources reaching it (see appReaches). ErrNotFound reports any
// other item, one the user cannot reach, one parental control or blocked
// genres leave out, and one of another kind. A title the user hid still
// opens by its identifier, as in Jellyfin apps (see HiddenTitles).
func (s *Service) AppItem(ctx context.Context, user accounts.User, id accounts.ID) (Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return Item{}, err
	}
	r, err := s.load(ctx, id)
	if err != nil {
		return Item{}, err
	}
	title := r
	switch r.Kind {
	case KindMovie, KindSeries, KindVideo:
	case KindEpisode:
		if title, err = s.load(ctx, r.seriesItemID()); err != nil {
			return Item{}, err
		}
	default:
		return Item{}, ErrNotFound
	}
	if !s.appReaches(ctx, v, title) {
		return Item{}, ErrNotFound
	}
	if kept, _ := s.visible(ctx, v, []record{r}); len(kept) == 0 || s.withholdsHolder(ctx, v, r) {
		return Item{}, ErrNotFound
	}
	return s.Item(ctx, user, id)
}

// appReaches reports whether one of the user's sources in v reaches the
// movie, series or home video r records: the addon that listed it, an
// addon whose descriptions it serves, or one of Polyfin's own sources that
// holds it, a local folder holding its file or the IPTV source listing
// it. A title named by an identifier of Polyfin's own sources, a plain
// video's, a home video's or an IPTV title's, is reached by the source
// holding it only: an addon serving any identifier describes none of
// them, and another source of the same kind holds other titles.
func (s *Service) appReaches(ctx context.Context, v view, r record) bool {
	if r.Meta == nil {
		return false
	}
	if r.Addon != nil {
		if _, ok := v.addon(*r.Addon); ok {
			return true
		}
	}
	held := strings.HasPrefix(r.Meta.ID, PlainIDPrefix) || strings.HasPrefix(r.Meta.ID, VideoIDPrefix) || strings.HasPrefix(r.Meta.ID, iptv.IDPrefix)
	for _, entry := range v.addons {
		if !serves(entry, "meta", r.Meta.Type, r.Meta.ID) {
			continue
		}
		if !own(entry.addon) {
			if !held {
				return true
			}
			continue
		}
		if _, err := s.fetchMeta(ctx, entry, r.Meta.Type, r.Meta.ID); err == nil {
			return true
		}
	}
	return false
}

// AppTitlesByIMDb lists the movies, or the series, that the IMDb
// identifier imdb names that the user may see (see AppItem), as Jellyfin
// apps find them by it (see LookUp): those Polyfin listed under it or
// whose descriptions give it, and the title no catalog listed that one of
// the user's addons describes by it, as a title opened from another
// addon's catalog.
func (s *Service) AppTitlesByIMDb(ctx context.Context, user accounts.User, kind Kind, imdb string) ([]Item, error) {
	if !imdbID.MatchString(imdb) || kind != KindMovie && kind != KindSeries {
		return nil, nil
	}
	ids, err := s.LookUp(withHidden(ctx), user, []LookupRef{{Title: TitleRef{IMDb: imdb, Series: kind == KindSeries}}})
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, id := range ids {
		item, err := s.AppItem(ctx, user, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if item.Kind == kind && !slices.ContainsFunc(items, func(listed Item) bool { return listed.ID == item.ID }) {
			items = append(items, item)
		}
	}
	return items, nil
}

// AppEpisodes lists the episodes of a series AppItem gives, as aired, as
// Episodes lists them.
func (s *Service) AppEpisodes(ctx context.Context, user accounts.User, series accounts.ID) ([]Item, error) {
	return s.Episodes(InAiredOrder(ctx), user, series, nil)
}

// AppChannels lists the user's channels of their IPTV sources, as
// KeptChannels lists them: those of addons' live TV catalogs, and those
// Polyfin airs, which may air addons' streams, are left out.
func (s *Service) AppChannels(ctx context.Context, user accounts.User) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	channels, records := s.channels(withKeptOrLater(ctx), v)
	if err := s.save(ctx, records); err != nil {
		return nil, err
	}
	kept := make([]Item, 0, len(channels))
	for i, channel := range channels {
		if ownChannel(v, records[i]) {
			kept = append(kept, channel)
		}
	}
	return s.overridden(kept), nil
}

// HasAppChannels reports whether the user has a live TV catalog of an
// IPTV source, whose channels AppChannels lists, without asking it.
func (s *Service) HasAppChannels(ctx context.Context, user accounts.User) (bool, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(v.channels, func(c source) bool { return c.addon.addon.IPTV() }), nil
}

// ownChannel reports whether r records a channel of one of the IPTV
// sources of v.
func ownChannel(v view, r record) bool {
	if r.Kind != KindChannel || r.Addon == nil || r.Meta == nil || !strings.HasPrefix(r.Meta.ID, iptv.IDPrefix) {
		return false
	}
	entry, ok := v.addon(*r.Addon)
	return ok && entry.addon.IPTV()
}

// AppChannel describes a channel AppChannels lists, by its item;
// ErrNotFound reports any other item.
func (s *Service) AppChannel(ctx context.Context, user accounts.User, id accounts.ID) (Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return Item{}, err
	}
	r, err := s.loadListed(ctx, v, id)
	if err != nil {
		return Item{}, err
	}
	if !ownChannel(v, r) {
		return Item{}, ErrNotFound
	}
	return s.Item(ctx, user, id)
}
