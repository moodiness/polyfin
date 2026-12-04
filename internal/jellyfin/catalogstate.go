package jellyfin

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// Addon libraries by what the user did.
//
// An addon's catalog is read a page at a time, and may list tens of
// thousands of titles: a listing narrowed or sorted by what the user did
// with its titles never reads it whole to answer.
//
// A filter that keeps titles the user did something with, IsPlayed,
// IsFavorite, IsResumable, Likes or IsFavoriteOrLikes, lists them from the
// user's data (see stateListing), and keeps those of the library's
// catalog (see catalogMembers): those of the catalog's order by name when
// it is kept whole, else those Polyfin saw in the catalog
// (library.Service.CatalogSeen), wherever they lie in it, and those listed
// in the library before. Its total counts them all.
//
// A filter that leaves such titles out, IsUnplayed, isFavorite=false or
// Dislikes, lists the catalog in its order without them, paged directly
// (see readWithout): it reads the catalog from its start as far as its
// page needs, as many titles as a listing of that page reads, plus those
// the filter leaves out before it. Its total is exact once the catalog is
// read to its end, or to the most titles the library lists; until then
// it counts the titles kept of those read, plus one, as the listing of
// the catalog counts them, and tells so with partialTotalHeader.
//
// A sort by what the user did, DatePlayed, SeriesDatePlayed, PlayCount,
// IsPlayed, IsUnplayed or IsFavoriteOrLiked as the first sortBy key (see
// catalogStateSorted), sets apart the titles of the catalog whose value
// is not that of a title the user never touched, read from the user's
// data and sorted as asked, and lists the rest of the catalog in its
// order around them: before them or after, as the order asks.

// catalogMembers returns which of items, titles of the user's data or
// their seasons and episodes, lie in the catalog of library parent,
// narrowed to genre: those of the catalog's order by name when it is kept
// whole (see keptCatalogOrder), else those Polyfin saw in it (see
// library.Service.CatalogSeen) or listed in the library. ok is false when
// parent is not an addon's library of a catalog of titles. whole tells
// that the order told: a title it lacks then is not in the catalog.
func (h *Handler) catalogMembers(ctx context.Context, user accounts.User, parent accounts.ID, genre string, items []library.Item) (
	in func(library.Item) bool, whole, ok bool, err error) {
	version, ok, err := h.Library.CatalogVersion(ctx, user, parent, genre)
	if err != nil || !ok {
		return nil, false, false, err
	}
	order, kept, err := h.keptCatalogOrder(ctx, user, parent, genre, version)
	if err != nil {
		return nil, false, false, err
	}
	if kept {
		titles := make(map[accounts.ID]bool, len(order.items))
		for i := range order.items {
			titles[order.items[i].ID] = true
		}
		return func(item library.Item) bool { return titles[item.ID] || titles[item.SeriesID] }, true, true, nil
	}
	ids := make([]accounts.ID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
		if item.SeriesID != (accounts.ID{}) {
			ids = append(ids, item.SeriesID)
		}
	}
	seen, _, err := h.Library.CatalogSeen(ctx, user, parent, genre, ids)
	if err != nil {
		return nil, false, false, err
	}
	return func(item library.Item) bool {
		return seen[item.ID] || seen[item.SeriesID] || item.ParentID == parent
	}, false, true, nil
}

// keptCatalogOrder returns the order by name of the titles of the
// catalog of library parent at version (see library.Service.CatalogVersion),
// narrowed to genre, when one is kept whole for the user, as sorted
// listings and the sorts ahead keep it (see sortCatalog): it never sorts
// one.
func (h *Handler) keptCatalogOrder(ctx context.Context, user accounts.User, parent accounts.ID, genre, version string) (nameOrder, bool, error) {
	byName, _, _, err := h.orderKeys(ctx, user, parent, genre, library.RatingFilter{}, titleSort{key: "SortName"}, catalogVersion(version))
	if err != nil {
		return nameOrder{}, false, err
	}
	order, kept := h.nameOrders.Get(byName)
	return order, kept && order.whole, nil
}

// readWithout reads the children of parent in their listing's order (see
// library.Service.Children), narrowed to genre, from the first, and
// returns those keeps keeps from start on, limit at most, and how many it
// keeps in the whole listing. marks tells whether keeps reads what the
// user did with the children (see userMarks); otherwise it is given none.
// The listing is read as far as the page needs, at once, then for what
// keeps left out of it. whole tells that the read reached the listing's
// end, and total is exact; otherwise it counts the children kept of those
// read, plus those read beyond, plus one, as a listing counts those of a
// catalog it has not read to its end (see library.Page). An addon's
// library is read without describing its titles (see readRefsWithout).
func (h *Handler) readWithout(ctx context.Context, user accounts.User, parent accounts.ID, genre string,
	keeps func(library.Item, userState) bool, marks bool, start, limit int) (found []library.Item, total int, whole bool, err error) {
	if found, total, whole, ok, err := h.readRefsWithout(ctx, user, parent, genre, keeps, marks, start, limit); ok || err != nil {
		return found, total, whole, err
	}
	start = max(start, 0)
	need := start + limit
	offset, kept, size := 0, 0, max(defaultPageSize, need)
	for {
		page, err := h.Library.Children(ctx, user, parent, offset, size, genre)
		if err != nil {
			return nil, 0, false, err
		}
		var state userState
		if marks {
			if state, err = h.userMarks(ctx, user, page.Items); err == nil {
				err = h.withContents(ctx, user, state, page.Items, false)
			}
			if err != nil {
				return nil, 0, false, err
			}
		}
		for _, item := range page.Items {
			if !keeps(item, state) {
				continue
			}
			if kept >= start && len(found) < limit {
				found = append(found, item)
			}
			kept++
		}
		offset += len(page.Items)
		switch {
		case !page.More && offset >= page.Total:
			return found, kept, true, nil
		case len(page.Items) == 0:
			// A restricted listing held back (see library.Page): what it
			// read is what is known.
			return found, kept, false, nil
		case page.More && kept >= need:
			return found, kept + max(page.Total-offset, 1), false, nil
		}
		size = max(defaultPageSize, need-kept)
		if !page.More {
			// A folder paged from what it holds whole, such as a
			// season, tells its total without More: it is read to its
			// end, for that total.
			size = max(size, page.Total-offset)
		}
	}
}

// readRefsWithout is readWithout over the titles of an addon's library
// as library.Service.CatalogRefs reads them, by their IDs and kinds,
// without describing them: keeps judges each as an item of that ID and
// kind alone, with what the user did with it (see refMarks), and the
// titles of the page alone are described, from their places in the
// listing. A deep page of a catalog of 20,000 titles allocated 215 MB
// when every title before it was described. ok is false for a parent
// CatalogRefs does not read, which readWithout describes as it reads.
func (h *Handler) readRefsWithout(ctx context.Context, user accounts.User, parent accounts.ID, genre string,
	keeps func(library.Item, userState) bool, marks bool, start, limit int) (found []library.Item, total int, whole, ok bool, err error) {
	start = max(start, 0)
	need := start + limit
	var places []int
	shown := map[accounts.ID]bool{}
	offset, kept, size := 0, 0, max(defaultPageSize, need)
read:
	for {
		refs, listed, more, ok, err := h.Library.CatalogRefs(ctx, user, parent, genre, offset, size)
		if err != nil || !ok {
			return nil, 0, false, ok, err
		}
		var state userState
		if marks {
			if state, err = h.refMarks(ctx, user, refs); err != nil {
				return nil, 0, false, true, err
			}
		}
		for i, ref := range refs {
			if ref.ID == (accounts.ID{}) || !keeps(library.Item{ID: ref.ID, Kind: ref.Kind}, state) {
				continue
			}
			if kept >= start && len(places) < limit {
				places = append(places, offset+i)
				shown[ref.ID] = true
			}
			kept++
		}
		offset += len(refs)
		switch {
		case !more:
			total, whole = kept, true
			break read
		case len(refs) == 0:
			// A restricted listing held back (see library.Page): what it
			// read is what is known.
			total = kept
			break read
		case kept >= need:
			total = kept + max(listed-offset, 1)
			break read
		}
		// A restricted listing reads its catalog from the start again at
		// each call: ask for what is still lacking, scaled by what the
		// reads so far kept, so that a deep page takes few reads.
		size = max(defaultPageSize, need-kept)
		if kept > 0 {
			size = max(size, (need-kept)*offset/kept+defaultPageSize)
		}
	}
	if len(places) == 0 {
		return nil, total, whole, true, nil
	}
	first := places[0]
	page, err := h.Library.Children(ctx, user, parent, first, places[len(places)-1]-first+1, genre)
	if err != nil {
		return nil, 0, false, true, err
	}
	found = slices.DeleteFunc(page.Items, func(item library.Item) bool { return !shown[item.ID] })
	return found, total, whole, true, nil
}

// refMarks reads what user did with the titles refs names, as userMarks
// reads it for described titles, with the episodes of the series whose
// episodes they played (see withContents).
func (h *Handler) refMarks(ctx context.Context, user accounts.User, refs []library.ListedTitle) (userState, error) {
	// One item, filled again for each title: userMarksOf reads each at
	// once.
	var title library.Item
	state, err := h.userMarksOf(ctx, user, len(refs), func(i int) *library.Item {
		title = library.Item{ID: refs[i].ID, Kind: refs[i].Kind}
		return &title
	})
	if err != nil {
		return userState{}, err
	}
	var series []library.Item
	for _, ref := range refs {
		if ref.Kind == library.KindSeries && state.counts[ref.ID].Played > 0 {
			series = append(series, library.Item{ID: ref.ID, Kind: ref.Kind})
		}
	}
	return state, h.withContents(ctx, user, state, series, false)
}

// catalogStateSorted answers a listing of the titles of parent, an
// addon's library of a catalog of titles, narrowed to genre, sorted first
// by a key that reads the user's state (see stateSorted), and reports
// whether it did: other parents are not answered here. The titles of the
// catalog that key sets apart, whose value is not that of a title the
// user never touched, are read from the user's data (see catalogMembers)
// and sorted as asked (see sortListed); the rest of the catalog keeps its
// order (see readWithout), after them when the order puts the values they
// have first, else before them.
func (h *Handler) catalogStateSorted(w http.ResponseWriter, r *http.Request, user accounts.User, parent accounts.ID, genre string,
	keep func(library.Item) bool, start, limit int) bool {
	ctx := r.Context()
	if _, ok, err := h.Library.CatalogVersion(ctx, user, parent, genre); err != nil || !ok {
		if err != nil {
			h.browseError(w, r, err)
		}
		return err != nil
	}
	key := strings.ToLower(listQuery(r, "sortBy")[0])
	apart, err := h.catalogApart(r, user, parent, genre, key, keep)
	if err != nil {
		h.internalError(w, r, err)
		return true
	}
	ids := make(map[accounts.ID]bool, len(apart.items))
	for _, item := range apart.items {
		ids[item.ID] = true
	}
	rest := func(item library.Item, _ userState) bool { return keep(item) && !ids[item.ID] }
	listing := listingContext(r, keep)
	from := max(start, 0)
	var page []library.Item
	var total int
	var whole bool
	if apart.first {
		page = slices.Clone(window(apart.items, from, limit))
		var after []library.Item
		after, total, whole, err = h.readWithout(listing, user, parent, genre, rest, false, max(from-len(apart.items), 0), limit-len(page))
		page = append(page, after...)
	} else {
		page, total, whole, err = h.readWithout(listing, user, parent, genre, rest, false, from, limit)
		if whole && len(page) < limit {
			page = append(page, window(apart.items, max(from-total, 0), limit-len(page))...)
		}
	}
	if err != nil {
		h.browseError(w, r, err)
		return true
	}
	items, err := h.dtos(r, user, page, requestedFields(r), nil)
	if err != nil {
		h.internalError(w, r, err)
		return true
	}
	if !whole {
		w.Header().Set(partialTotalHeader, "true")
	}
	writeJSON(w, http.StatusOK, QueryResult{Items: items, TotalRecordCount: total + len(apart.items), StartIndex: start})
	return true
}

// apartTitles are the titles of a catalog a sort by what the user did
// sets apart (see catalogStateSorted), sorted as asked, and whether the
// order lists them first.
type apartTitles struct {
	items []library.Item
	first bool
}

// catalogApart returns the titles of the catalog of library parent,
// narrowed to genre, of the kinds keep keeps, whose value for key, a
// lowered sort key of stateSortKeys, is not that of a title the user
// never touched: among those the user's data names (see
// userdata.Store.Touched), with the series and seasons of its episodes,
// those of the request's letters and ratings that lie in the catalog
// (see catalogMembers), sorted as the request asks.
func (h *Handler) catalogApart(r *http.Request, user accounts.User, parent accounts.ID, genre, key string,
	keep func(library.Item) bool) (apartTitles, error) {
	ctx := r.Context()
	entries, err := h.UserData.Touched(ctx, user.ID)
	if err != nil {
		return apartTitles{}, err
	}
	ids := entryIDs(entries)
	seen := make(map[accounts.ID]bool, len(ids))
	for _, id := range ids {
		seen[id] = true
	}
	for _, e := range entries {
		for _, folder := range []accounts.ID{e.Season, e.Series} {
			if folder != (accounts.ID{}) && !seen[folder] {
				seen[folder] = true
				ids = append(ids, folder)
			}
		}
	}
	items, err := h.stateCandidates(r, user, ids)
	if err != nil {
		return apartTitles{}, err
	}
	inRange := letterRange(r)
	// The library lists titles, not their seasons or episodes.
	items = slices.DeleteFunc(items, func(item library.Item) bool {
		return item.SeriesID != (accounts.ID{}) || !keep(item) || !inRange(sortName(item))
	})
	if items, err = h.Library.RatingFiltered(ctx, user, items); err != nil {
		return apartTitles{}, err
	}
	marks, err := h.userMarks(ctx, user, items)
	if err == nil {
		err = h.withContents(ctx, user, marks, items, false)
	}
	if err != nil {
		return apartTitles{}, err
	}
	above := 0
	items = slices.DeleteFunc(items, func(item library.Item) bool {
		value, _ := sortValue(key, &item, marks, nil)
		untouched, _ := sortValue(key, &item, userState{}, nil)
		if value > untouched {
			above++
		}
		return value == untouched
	})
	in, _, _, err := h.catalogMembers(ctx, user, parent, genre, items)
	if err != nil {
		return apartTitles{}, err
	}
	items = slices.DeleteFunc(items, func(item library.Item) bool { return !in(item) })
	// The values set apart lie on one side of an untouched title's: above
	// it, but for IsUnplayed, whose played titles come first ascending.
	first := (above > 0) == descendingAt(listQuery(r, "sortOrder"), 0)
	return apartTitles{items: h.sortListed(r, user, items, marks), first: first}, nil
}
