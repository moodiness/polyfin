package library

import (
	"context"
	"slices"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
)

// CatalogCheckLimit caps checks across a viewer's pages and stream
// requests to a host serving only interactive catalog checks.
const CatalogCheckLimit = 3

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
	if term = strings.TrimSpace(term); term != "" {
		items, err := s.searchFor(ctx, user, term, []Kind{KindMovie, KindSeries}, searchLimit, searchOptions{within: true, copies: true})
		if err != nil {
			return Page{}, err
		}
		return slicePage(v.hidden.Without(items), start, count), nil
	}
	l, ok := v.library(parent)
	if !ok || !l.showsCatalogTitles() {
		return Page{}, ErrNotFound
	}
	p, err := s.libraryChildren(ctx, v, l, start, count, "", false)
	if err != nil {
		return Page{}, err
	}
	p.Items = slices.DeleteFunc(slices.Clone(s.overridden(p.Items)), func(i Item) bool {
		return i.Kind != KindMovie && i.Kind != KindSeries || v.hidden.Hides(i)
	})
	return p, nil
}

// CatalogEpisodes keeps the viewer's episode order without treating a
// catalog check as opening the series in Next Up. Only describe and
// store the selected episodes, even for a series with thousands of them.
func (s *Service) CatalogEpisodes(ctx context.Context, user accounts.User, series accounts.ID, pick func([]EpisodeOutline) []int) ([]Item, error) {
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
	return items, s.save(ctx, list.records(keep))
}
