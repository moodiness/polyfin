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
	Smart  *SmartFilter
}

// SmartFilter keeps the viewer's matches for one request. These records
// may not be in the database yet, and another library may have listed
// the same title with a different preview.
type SmartFilter struct {
	Page
	records map[accounts.ID]*record
}

// SaveFilterPage makes the items returned by a filtered listing available
// by ID. The menu alone does not give every title a new parent.
func (s *Service) SaveFilterPage(ctx context.Context, list *SmartFilter, items []Item) error {
	ids := make([]accounts.ID, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	records, err := s.filterRecords(ctx, list, ids)
	if err != nil {
		return err
	}
	return s.save(ctx, records)
}

func (s *Service) filterRecords(ctx context.Context, list *SmartFilter, ids []accounts.ID) ([]record, error) {
	if list == nil {
		return s.loadAll(ctx, ids)
	}
	records := make([]record, 0, len(ids))
	for _, id := range ids {
		r := list.records[id]
		if r == nil {
			return nil, ErrNotFound
		}
		records = append(records, *r)
	}
	return records, nil
}

// FilterLibraries follows the viewer's library access and the listing's
// type restrictions without opening unrelated catalogs. Only a listing
// needs translated titles. Menus can use the smart list's previews.
// A parent that exists but lists another type gives an empty menu.
func (s *Service) FilterLibraries(ctx context.Context, user accounts.User, parent *accounts.ID, listing bool) ([]FilterLibrary, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	libs := v.libraries
	if parent != nil {
		// Only a menu for the list itself should read it. Adding it to
		// a server-wide menu would read its sources a second time.
		if list, ok := v.smartList(*parent); ok && !list.search {
			if err := s.shownSmartList(ctx, v, list); err != nil {
				return nil, err
			}
			p, records, err := s.smartPage(ctx, v, list, 0, StoredNamePool)
			if err != nil {
				return nil, err
			}
			if listing {
				s.translate(ctx, v, p.Items)
				p.Items = s.overridden(p.Items)
			}
			smart := &SmartFilter{Page: p, records: make(map[accounts.ID]*record, len(records))}
			for i := range records {
				smart.records[records[i].ID] = &records[i]
			}
			return []FilterLibrary{{ID: *parent, Smart: smart}}, nil
		}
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
func (s *Service) FillFilterDetails(ctx context.Context, user accounts.User, items []Item, fields FilterFields, list *SmartFilter) error {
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
	records, err := s.filterRecords(ctx, list, ids)
	if err != nil {
		return err
	}
	if list != nil {
		s.storedTraits(ctx, records)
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
