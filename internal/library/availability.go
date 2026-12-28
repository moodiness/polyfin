package library

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

// CatalogCheckLimit caps checks across a viewer's pages and stream
// requests to a host serving only interactive catalog checks.
const CatalogCheckLimit = 3

// CatalogCheckReady is a scheduling hint for a page with more titles than
// workers. Only consider fresh lists already in memory for the viewer's
// addons and the title's own ID. Resolving other IDs, restoring saved
// lists and deciding whether anything actually matches all need a turn.
func (s *Service) CatalogCheckReady(ctx context.Context, user accounts.User, item Item) bool {
	if item.Kind != KindMovie && item.Kind != KindEpisode {
		return false
	}
	v, err := s.view(ctx, user)
	if err != nil {
		return false
	}
	ready := false
	for _, entry := range v.addons {
		if !entry.addon.Stremio() || !serves(entry, "stream", item.StremioType, item.StremioID) {
			continue
		}
		key := streamKey{entry.addon.ID, item.StremioType, item.StremioID}
		l, fresh, _ := listOf(s, s.streamLists, key)
		if !fresh {
			return false
		}
		ready = ready || len(l.items) > 0
	}
	return ready
}

// CatalogNeedsDescription predicts which checks may have to wait for an
// episode list. This only orders the queue. Do not select any episodes,
// fetch descriptions or bypass a worker's normal access checks here.
func (s *Service) CatalogNeedsDescription(ctx context.Context, user accounts.User, item Item) bool {
	if item.Kind != KindSeries {
		return false
	}
	r, ok, err := preloaded(ctx, item.ID)
	if !ok || err != nil {
		return true
	}
	v, err := s.view(ctx, user)
	if err != nil {
		return true
	}
	for _, entry := range describers(v, r, false) {
		if own(entry.addon) {
			return false
		}
		key := metaKey{entry.addon.ID, r.Meta.Type, r.Meta.ID}
		if s.absentFrom(entry, key) {
			continue
		}
		_, cached := s.metas.Get(key)
		_, _, saved := keptAhead(ctx, key)
		return !cached && !saved
	}
	return true
}

func (l library) showsCatalogTitles() bool {
	return !l.hideInMenus && (l.item.CollectionType == "movies" || l.item.CollectionType == "tvshows" || l.item.CollectionType == "")
}

// MovieCatalogs reads only the names and identifiers needed for the
// viewer's picker. Opening it does not fetch pictures or catalog pages.
func (s *Service) MovieCatalogs(ctx context.Context, user accounts.User) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	var result []Item
	for _, l := range v.libraries {
		if l.showsCatalogTitles() {
			result = append(result, l.item)
		}
	}
	return result, nil
}

// AvailabilityTitles leaves copies with different playable IDs intact. An
// addon and a local folder can list the same movie with different files.
func (s *Service) AvailabilityTitles(ctx context.Context, user accounts.User, term string, parent accounts.ID, start, count int) (Page, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return Page{}, err
	}
	retry := &catalogRetry{}
	ctx = context.WithValue(ctx, availabilityKey{}, retry)
	if term = strings.TrimSpace(term); term != "" {
		items, incomplete, err := s.searchFor(ctx, user, term, []Kind{KindMovie, KindSeries}, searchLimit, searchOptions{within: true, copies: true})
		if err != nil {
			return Page{}, err
		}
		page := slicePage(v.hidden.Without(items), start, count)
		page.SourcesIncomplete = incomplete
		if incomplete && len(page.Items) == 0 {
			page.RetryAfter = retry.remaining(s.now())
		}
		return page, nil
	}
	l, ok := v.library(parent)
	if !ok || !l.showsCatalogTitles() {
		return Page{}, ErrNotFound
	}
	p, err := s.libraryChildren(ctx, v, l, start, count, "", false)
	if err != nil {
		// Do not turn a storage, authorization or cancellation error into
		// a successful page. Only the remote source can be unavailable.
		if ctx.Err() == nil && errors.Is(err, errCutShort) && l.addon.addon.Stremio() &&
			(errors.Is(err, errPageRetry) || stremio.FailureOf(err) != "") {
			return Page{SourcesIncomplete: true, RetryAfter: retry.remaining(s.now())}, nil
		}
		return Page{}, err
	}
	p.Items = slices.DeleteFunc(slices.Clone(s.overridden(p.Items)), func(i Item) bool {
		return i.Kind != KindMovie && i.Kind != KindSeries || v.hidden.Hides(i)
	})
	if p.SourcesIncomplete && len(p.Items) == 0 {
		p.RetryAfter = retry.remaining(s.now())
	}
	return p, nil
}

// CatalogEpisodes keeps the viewer's episode order without treating a
// catalog check as opening the series in Next Up. Only describe and
// store the selected episodes, even for a series with thousands of them.
func (s *Service) CatalogEpisodes(ctx context.Context, user accounts.User, series accounts.ID, pick func([]EpisodeOutline) []int) ([]Item, error) {
	return s.catalogEpisodes(ctx, user, series, pick, nil)
}

// CatalogSample is for a series preview. The first selected episode is
// checked on this turn. Keep its verified row alongside the page's rows
// for that check only. Other workers continue to use the original page.
func (s *Service) CatalogSample(ctx context.Context, user accounts.User, series accounts.ID, pick func([]EpisodeOutline) []int) ([]Item, context.Context, error) {
	var first savedRow
	items, err := s.catalogEpisodes(catalogCheck(ctx), user, series, pick, &first)
	if err != nil || first.data == nil {
		return items, ctx, err
	}
	page, _ := ctx.Value(preloadedKey{}).(map[accounts.ID]preloadedRow)
	rows := make(map[accounts.ID]preloadedRow, len(page)+1)
	maps.Copy(rows, page)
	rows[first.id] = first.preloadedRow
	return items, context.WithValue(ctx, preloadedKey{}, rows), nil
}

func (s *Service) catalogEpisodes(ctx context.Context, user accounts.User, series accounts.ID, pick func([]EpisodeOutline) []int, first *savedRow) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	if v.hidden[series] {
		return nil, ErrNotFound
	}
	list, err := s.listedEpisodes(ctx, v, series)
	if err != nil {
		return nil, err
	}
	items := s.listedItems(ctx, list, pick(list.outlines))
	if len(items) == 0 {
		return nil, nil
	}
	keep := make(map[accounts.ID]bool, len(items))
	for _, item := range items {
		keep[item.ID] = true
	}
	if first != nil {
		first.id = items[0].ID
	}
	return items, s.saveAndRead(ctx, list.records(keep), first)
}
