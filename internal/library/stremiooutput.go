package library

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/stremio"
)

// The addon Polyfin gives Stremio and Nuvio apps (see the jellyfin
// package's stremiooutput.go) lists and plays what Polyfin holds itself:
// the movies and series of the user's libraries of its own sources, local
// folders and network shares, and IPTV sources' movies and series, with
// their files and streams, the videos of home videos folders, and the
// channels of the user's IPTV sources. Nothing another addon lists,
// describes beyond what Polyfin keeps, or streams is given: no catalog of
// an addon, no version an addon lists. What it lists is read from what
// Polyfin keeps, a window at a time, and no addon is asked while the app
// waits.

// metasKeptKey marks a context whose descriptions of titles are those
// kept only: an addon's not kept is not asked for (see keptMeta).
type metasKeptKey struct{}

func withMetasKept(ctx context.Context) context.Context {
	return context.WithValue(ctx, metasKeptKey{}, true)
}

func metasKept(ctx context.Context) bool {
	kept, _ := ctx.Value(metasKeptKey{}).(bool)
	return kept
}

// AppCatalog is a library of the user's that the addon for Stremio apps
// lists: one of Polyfin's own sources, of movies, of series or of home
// videos.
type AppCatalog struct {
	ID   accounts.ID
	Name string
	Kind Kind
}

// appLibrary reports whether the addon for Stremio apps lists l, and the
// kind of its titles: a home videos folder's are videos.
func appLibrary(l library) (Kind, bool) {
	if !own(l.addon.addon) || l.addon.addon.HasMusic() || l.mixed {
		return "", false
	}
	if l.catalog.Type == VideoType {
		return KindVideo, true
	}
	return listedKind(l.catalog.Type)
}

// AppCatalogs lists the user's libraries the addon for Stremio apps lists,
// in order (see appLibrary): those of Polyfin's own sources, of movies, of
// series or of home videos. The libraries the user hides are not theirs.
func (s *Service) AppCatalogs(ctx context.Context, user accounts.User) ([]AppCatalog, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	var catalogs []AppCatalog
	for _, l := range v.libraries {
		if kind, ok := appLibrary(l); ok {
			catalogs = append(catalogs, AppCatalog{ID: l.item.ID, Name: l.item.Name, Kind: kind})
		}
	}
	return catalogs, nil
}

// AppWindow is a window of the titles of an AppCatalog: Next is where in
// the catalog the next window starts, End is set when none follows.
// Exact is set when the user's listings leave no title out: a window then
// starts at the place in the catalog of its first title in the listing.
type AppWindow struct {
	Items []Item
	Next  int
	End   bool
	Exact bool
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
// titles leave titles out, as they do in Jellyfin apps. Each read takes a
// window of the source's stored list, in one query: a window deep in the
// catalog reads no title before it. Reads go on, each twice as long as
// the one before up to maxAppRead, until the window holds count titles or
// the catalog ends, appScan titles at most. Titles are recorded as
// listings record them.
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
	window := AppWindow{Next: start, Exact: !v.narrows() && len(v.hidden) == 0}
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
// episode or a home video the user may see that Polyfin's own sources
// hold: a title one of them describes, or an episode of such a series.
// ErrNotFound reports any other item, one the user cannot reach, one
// parental control or blocked genres leave out, and one of another kind.
// A title the user hid still opens by its identifier, as in Jellyfin apps
// (see HiddenTitles). Descriptions are those Polyfin keeps: no addon is
// asked for one.
func (s *Service) AppItem(ctx context.Context, user accounts.User, id accounts.ID) (Item, error) {
	ctx = withMetasKept(ctx)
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
	if !s.ownTitle(ctx, v, title) {
		return Item{}, ErrNotFound
	}
	if kept, _ := s.visible(ctx, v, []record{r}); len(kept) == 0 {
		return Item{}, ErrNotFound
	}
	return s.Item(ctx, user, id)
}

// ownTitle reports whether one of Polyfin's own sources in v describes the
// movie, series or home video r records: a local folder holding it, or
// the IPTV source listing it.
func (s *Service) ownTitle(ctx context.Context, v view, r record) bool {
	if r.Meta == nil || r.Kind != KindMovie && r.Kind != KindSeries && r.Kind != KindVideo {
		return false
	}
	for _, entry := range v.addons {
		if !own(entry.addon) || !serves(entry, "meta", r.Meta.Type, r.Meta.ID) {
			continue
		}
		if _, err := s.fetchMeta(ctx, entry, r.Meta.Type, r.Meta.ID); err == nil {
			return true
		}
	}
	return false
}

// AppTitlesByIMDb lists the movies, or the series, that the IMDb
// identifier imdb names among the titles Polyfin listed, that the user
// may see and Polyfin's own sources hold (see AppItem): a title a local
// folder holds by that identifier, and those of IPTV sources whose
// descriptions give it.
func (s *Service) AppTitlesByIMDb(ctx context.Context, user accounts.User, kind Kind, imdb string) ([]Item, error) {
	if !imdbID.MatchString(imdb) || kind != KindMovie && kind != KindSeries {
		return nil, nil
	}
	titles, err := s.knownTitles(ctx, []TitleRef{{IMDb: imdb, Series: kind == KindSeries}})
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, t := range titles {
		if t.kind != kind || slices.ContainsFunc(items, func(item Item) bool { return item.ID == t.id }) {
			continue
		}
		item, err := s.AppItem(ctx, user, t.id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

// AppEpisodes lists the episodes of a series AppItem gives, as aired, as
// Episodes lists them, from the descriptions Polyfin keeps.
func (s *Service) AppEpisodes(ctx context.Context, user accounts.User, series accounts.ID) ([]Item, error) {
	return s.Episodes(InAiredOrder(withMetasKept(ctx)), user, series, nil)
}

// OwnVersions lists the versions of a movie, an episode or a home video
// AppItem gives that Polyfin's own sources list: a local folder's files,
// an IPTV source's streams. No other addon is asked, nor any of their
// versions listed. Each own source answers from what it stores.
func (s *Service) OwnVersions(ctx context.Context, user accounts.User, id accounts.ID) ([]Version, error) {
	t, v, err := s.target(withMetasKept(ctx), user, id)
	if err != nil {
		return nil, err
	}
	if t.kind != KindMovie && t.kind != KindEpisode && t.kind != KindVideo {
		return nil, ErrNotFound
	}
	serving := slices.DeleteFunc(s.streamServing(ctx, v, t), func(source streamSource) bool { return !own(source.addon) })
	versions, _ := s.listVersions(ctx, t, serving, waitAll, false)
	return versions, nil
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
