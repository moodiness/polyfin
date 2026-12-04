package library

import (
	"context"
	"errors"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
)

// The Xtream API Polyfin serves IPTV apps (see the jellyfin package's
// xtream.go) lists the user's channels, as the playlists for IPTV apps do,
// and the movies and series of their libraries: those of Polyfin's own
// sources, local folders, network shares and IPTV sources, read whole
// from what Polyfin stores, a window at a time, and those of the addons'
// catalogs from the catalog pages Polyfin keeps only. No addon is asked
// for a page while the app waits: apps load the lists whole, and an addon's
// catalog is paged on demand, to no end for some. Parental control,
// blocked genres, hidden titles and hidden libraries apply as in the
// user's other apps.

// XtreamLibrary is a library of the user's that Xtream apps list, as a
// category: of movies, or of series.
type XtreamLibrary struct {
	ID   accounts.ID
	Name string
	Kind Kind
}

// xtreamKind reports whether Xtream apps list l, and the kind of its
// titles: a library of movies or of series, not of music, nor one whose
// titles' kinds its catalog does not tell.
func xtreamKind(l library) (Kind, bool) {
	if l.addon.addon.HasMusic() || l.mixed {
		return "", false
	}
	kind, ok := listedKind(l.catalog.Type)
	return kind, ok && (kind == KindMovie || kind == KindSeries)
}

// XtreamLibraries lists the user's libraries Xtream apps list, in order
// (see xtreamKind). The libraries the user hides are not theirs.
func (s *Service) XtreamLibraries(ctx context.Context, user accounts.User) ([]XtreamLibrary, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	var libraries []XtreamLibrary
	for _, l := range v.libraries {
		if kind, ok := xtreamKind(l); ok {
			libraries = append(libraries, XtreamLibrary{ID: l.item.ID, Name: l.item.Name, Kind: kind})
		}
	}
	return libraries, nil
}

// xtreamWindow is how many titles of a library XtreamTitles reads at once:
// a listing holds that many only, however long the library.
const xtreamWindow = 500

// XtreamTitles gives each the titles of library, one of the user's
// XtreamLibraries, in its order, xtreamWindow at a time at most, as the
// user may see them: parental control, blocked genres and hidden titles
// leave titles out. A library of one of Polyfin's own sources is read
// whole from what the source stores, each window in one query; one of an
// addon's catalog from the pages Polyfin keeps, asking the addon for
// none. Titles are recorded as listings record them. An error of each
// ends the listing with it.
func (s *Service) XtreamTitles(ctx context.Context, user accounts.User, library accounts.ID, each func([]Item) error) error {
	v, err := s.view(ctx, user)
	if err != nil {
		return err
	}
	l, ok := v.library(library)
	kind, listed := xtreamKind(l)
	if !ok || !listed {
		return ErrNotFound
	}
	give := func(items []Item) error {
		items = xtreamShown(v, items, kind)
		if len(items) == 0 {
			return nil
		}
		s.translate(ctx, v, items)
		return each(s.overridden(items))
	}
	if !own(l.addon.addon) {
		kept := withKeptOnly(ctx)
		for start := 0; ; {
			page, err := s.libraryChildren(kept, v, l, start, xtreamWindow, "", false)
			if err != nil {
				return err
			}
			if err := give(page.Items); err != nil {
				return err
			}
			start += len(page.Items)
			if !page.More || len(page.Items) == 0 {
				return nil
			}
		}
	}
	for start := 0; ; {
		want := withinMax(start, xtreamWindow, l.maxItems)
		if want <= 0 {
			return nil
		}
		items, end, err := s.ownXtreamWindow(ctx, v, l, start, want)
		if err != nil {
			return err
		}
		if err := give(items); err != nil {
			return err
		}
		start += want
		if end {
			return nil
		}
	}
}

// xtreamShown leaves out of items those the user hid, and those of
// another kind than the library's.
func xtreamShown(v view, items []Item, kind Kind) []Item {
	kept := items[:0]
	for _, item := range items {
		if item.Kind == kind && !v.hidden.Hides(item) {
			kept = append(kept, item)
		}
	}
	return kept
}

// ownXtreamWindow reads the titles [start, start+count) of l, a library of
// one of Polyfin's own sources, from what the source stores, records them,
// and keeps those the user's parental control and blocked genres let them
// see. end reports that the catalog ends there.
func (s *Service) ownXtreamWindow(ctx context.Context, v view, l library, start, count int) (items []Item, end bool, err error) {
	metas, end, err := s.ownWindow(ctx, l, "", start, count)
	if err != nil {
		return nil, true, err
	}
	items = make([]Item, 0, len(metas))
	records := make([]record, 0, len(metas))
	for _, meta := range metas {
		item, r, err := s.titleItem(l.addon, l.catalog, meta, l.item.ID, v.country)
		if err != nil {
			continue
		}
		items, records = append(items, item), append(records, r)
	}
	if err := s.save(ctx, records); err != nil {
		return nil, true, err
	}
	if !v.narrows() {
		return items, end, nil
	}
	kept, _ := s.visible(ctx, v, records)
	shown := make(map[accounts.ID]bool, len(kept))
	for _, r := range kept {
		shown[r.ID] = true
	}
	visible := items[:0]
	for _, item := range items {
		if shown[item.ID] {
			visible = append(visible, item)
		}
	}
	return visible, end, nil
}

// XtreamItem describes a movie, a series or an episode the user may see:
// one of a source of theirs, which parental control and blocked genres let
// them reach. ErrNotFound reports any other item, one of another kind, and
// one of another user's own sources. A title the user hid still opens by
// its identifier, as in their other apps. Describing it may ask its addon
// or its IPTV provider, as a title's page does in Jellyfin apps.
func (s *Service) XtreamItem(ctx context.Context, user accounts.User, id accounts.ID) (Item, error) {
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
	case KindMovie, KindSeries:
	case KindEpisode:
		if title, err = s.load(ctx, r.seriesItemID()); err != nil {
			return Item{}, err
		}
	default:
		return Item{}, ErrNotFound
	}
	if !reachable(v, title) {
		return Item{}, ErrNotFound
	}
	if kept, _ := s.visible(ctx, v, []record{r}); len(kept) == 0 || s.withholdsHolder(ctx, v, r) {
		return Item{}, ErrNotFound
	}
	return s.Item(ctx, user, id)
}

// reachable reports whether one of the user's addons describes the movie or
// series r records.
func reachable(v view, r record) bool {
	if r.Meta == nil {
		return false
	}
	for _, entry := range v.addons {
		if serves(entry, "meta", r.Meta.Type, r.Meta.ID) {
			return true
		}
	}
	return false
}

// XtreamEpisodes lists the episodes of a series XtreamItem gives, as
// aired, as Episodes lists them.
func (s *Service) XtreamEpisodes(ctx context.Context, user accounts.User, series accounts.ID) ([]Item, error) {
	return s.Episodes(InAiredOrder(ctx), user, series, nil)
}

// Xtream apps name what they list by integers (see xtream_ids): each item
// gets the next one the first time an app is given it, and keeps it. The
// numbers given and read are remembered, up to maxXtreamNumbers of them,
// past which they are all forgotten, to be read again.
const maxXtreamNumbers = 100_000

type xtreamNumbers struct {
	mu       sync.Mutex
	byItem   map[accounts.ID]int64
	byNumber map[int64]accounts.ID
}

func (n *xtreamNumbers) remember(item accounts.ID, number int64) {
	if len(n.byItem) >= maxXtreamNumbers || n.byItem == nil {
		n.byItem, n.byNumber = map[accounts.ID]int64{}, map[int64]accounts.ID{}
	}
	n.byItem[item], n.byNumber[number] = number, item
}

// XtreamNumbers returns the numbers of items, giving those that have none
// the next ones, in order.
func (s *Service) XtreamNumbers(ctx context.Context, items []accounts.ID) (map[accounts.ID]int64, error) {
	numbers := make(map[accounts.ID]int64, len(items))
	var missing []accounts.ID
	s.xtream.mu.Lock()
	for _, item := range items {
		if number, ok := s.xtream.byItem[item]; ok {
			numbers[item] = number
		} else {
			missing = append(missing, item)
		}
	}
	s.xtream.mu.Unlock()
	if len(missing) == 0 {
		return numbers, nil
	}
	// The items without a number get theirs in the order given; a number
	// given meanwhile by another request is read back as it is.
	if _, err := s.db.Exec(ctx, `INSERT INTO xtream_ids (item_id)
		SELECT w.item FROM unnest($1::uuid[]) WITH ORDINALITY w(item, place)
		WHERE NOT EXISTS (SELECT 1 FROM xtream_ids x WHERE x.item_id = w.item) ORDER BY w.place
		ON CONFLICT (item_id) DO NOTHING`, missing); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, "SELECT item_id, id FROM xtream_ids WHERE item_id = ANY($1)", missing)
	if err != nil {
		return nil, err
	}
	var item accounts.ID
	var number int64
	s.xtream.mu.Lock()
	defer s.xtream.mu.Unlock()
	_, err = pgx.ForEachRow(rows, []any{&item, &number}, func() error {
		numbers[item] = number
		s.xtream.remember(item, number)
		return nil
	})
	return numbers, err
}

// XtreamItemID returns the item an Xtream number names, ErrNotFound for a
// number never given.
func (s *Service) XtreamItemID(ctx context.Context, number int64) (accounts.ID, error) {
	s.xtream.mu.Lock()
	item, ok := s.xtream.byNumber[number]
	s.xtream.mu.Unlock()
	if ok {
		return item, nil
	}
	err := s.db.QueryRow(ctx, "SELECT item_id FROM xtream_ids WHERE id = $1", number).Scan(&item)
	if errors.Is(err, pgx.ErrNoRows) {
		return accounts.ID{}, ErrNotFound
	}
	if err != nil {
		return accounts.ID{}, err
	}
	s.xtream.mu.Lock()
	s.xtream.remember(item, number)
	s.xtream.mu.Unlock()
	return item, nil
}
