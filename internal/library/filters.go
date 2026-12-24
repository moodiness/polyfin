package library

import (
	"context"
	"slices"

	"github.com/moodiness/polyfin/internal/accounts"
)

// FilterLibrary describes a library a video filter menu can read. A
// catalog that advertises a genre filter knows which options it accepts.
type FilterLibrary struct {
	ID     accounts.ID
	Genres []string
	Stored bool
}

// FilterLibraries follows the viewer's library access and the listing's
// type restrictions without loading artwork or opening unrelated catalogs.
// A parent that exists but lists another type gives an empty menu.
func (s *Service) FilterLibraries(ctx context.Context, user accounts.User, parent *accounts.ID) ([]FilterLibrary, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	libs := v.libraries
	if parent != nil {
		l, ok := v.library(*parent)
		if !ok {
			return nil, ErrNotFound
		}
		libs = []library{l}
	}
	var result []FilterLibrary
	for _, l := range libs {
		if l.addon.addon.HasMusic() || LiveCatalog(l.catalog.Type) {
			continue
		}
		if kind, ok := listedKind(l.catalog.Type); ok && !l.mixed && !keepsKind(ctx, kind) {
			continue
		}
		if kinds := mixedKinds(l); len(kinds) > 0 && !slices.ContainsFunc(kinds, func(kind Kind) bool { return keepsKind(ctx, kind) }) {
			continue
		}
		opts := titleCatalog{catalog: l.catalog, genre: l.genre}.options()
		opts = slices.DeleteFunc(slices.Clone(opts), func(name string) bool { return v.blocked([]string{name}) })
		result = append(result, FilterLibrary{ID: l.item.ID, Genres: opts, Stored: l.stored()})
	}
	return result, nil
}

// FilterFields tells which facts missing from a catalog preview matter
// for this request. A tag listing needs neither.
type FilterFields struct {
	Genres, Years bool
}

func (f FilterFields) missing(it *Item) bool {
	return f.Genres && len(it.Genres) == 0 || f.Years && it.ProductionYear == 0 && it.PremiereDate == nil
}

// FillFilterDetails fills gaps in a listing from the same saved descriptions
// that smart lists use. Work only on titles the viewer can already see. In
// particular, the first folder recorded for a title does not tell which
// libraries it belongs to now. No request goes to a metadata provider.
func (s *Service) FillFilterDetails(ctx context.Context, user accounts.User, items []Item, fields FilterFields) error {
	if !fields.Genres && !fields.Years {
		return nil
	}
	var ids []accounts.ID
	at := map[accounts.ID]int{}
	for i := range items {
		it := &items[i]
		if (it.Kind == KindMovie || it.Kind == KindSeries) && fields.missing(it) {
			ids = append(ids, it.ID)
			at[it.ID] = i
		}
	}
	if len(ids) == 0 {
		return nil
	}
	v, err := s.view(ctx, user)
	if err != nil {
		return err
	}
	records, err := s.loadAll(ctx, ids)
	if err != nil {
		return err
	}
	var wanted []record
	for _, r := range records {
		if r.Addon == nil || r.Meta == nil {
			continue
		}
		it := &items[at[r.ID]]
		if fields.Genres && len(it.Genres) == 0 && r.Genres != nil {
			it.Genres = *r.Genres
		}
		if fields.missing(it) && v.describable(r) {
			wanted = append(wanted, v.describedAs(r))
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	descriptions, err := s.keptDescriptions(ctx, v, false, wanted, false, false)
	if err != nil {
		return err
	}
	for _, r := range wanted {
		full, ok := descriptions[metaKey{*r.Addon, r.Meta.Type, r.Meta.ID}]
		if !ok {
			continue
		}
		it := &items[at[r.ID]]
		if fields.Genres && len(it.Genres) == 0 {
			it.Genres = full.Genres
		}
		if fields.Years && it.ProductionYear == 0 && it.PremiereDate == nil {
			it.ProductionYear, _ = releaseYears(full.Meta)
			if it.ProductionYear == 0 {
				it.PremiereDate = parseDate(full.Released)
			}
		}
	}
	return nil
}
