package jellyfin

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// homeVideoListing serves folders and their immediate contents. A client
// asking a library for videos alone still gets its flat catalog.
func (h *Handler) homeVideoListing(w http.ResponseWriter, r *http.Request, user accounts.User, parent accounts.ID, start,
	limit int, names nameFilter, keep func(library.Item) bool) bool {
	recursive, _ := boolQuery(r, "recursive")
	term := strings.ToLower(strings.TrimSpace(query(r, "searchTerm")))
	if !library.IsHomeFolder(parent) && (recursive || term != "" || names.requested() || !keep(library.Item{Kind: library.KindFolder})) {
		return false
	}
	items, handled, err := h.Library.HomeChildren(r.Context(), user, parent, recursive || term != "")
	if err != nil {
		h.browseError(w, r, err)
		return true
	}
	if !handled {
		return false
	}
	items = slices.DeleteFunc(items, func(item library.Item) bool {
		return !keep(item) || term != "" && !strings.Contains(strings.ToLower(item.Name), term) ||
			len(names.years) > 0 && !slices.Contains(names.years, strconv.Itoa(item.ProductionYear)) ||
			(len(names.genres) > 0 || len(names.genreIDs) > 0) && !names.hasGenre(item)
	})
	state, err := h.userState(r.Context(), user, items)
	if err != nil {
		h.internalError(w, r, err)
		return true
	}
	if f, filtered := stateFilterOf(r); filtered {
		items = slices.DeleteFunc(items, func(item library.Item) bool { return !f.keeps(item, state) })
	}
	items = h.sortListed(r, user, items, state)
	if len(listQuery(r, "sortBy")) == 0 {
		// Season and episode numbers take priority over the titles when
		// the app has not requested a particular order.
		slices.SortStableFunc(items, func(a, b library.Item) int {
			return cmp.Or(cmp.Compare(a.ParentIndexNumber, b.ParentIndexNumber), cmp.Compare(a.IndexNumber, b.IndexNumber))
		})
	}
	if wholeListing(r) {
		limit = library.WholeListing
	}
	from, to := bounds(len(items), start, limit)
	dtos := h.listDtos(r, user, items[from:to], requestedFields(r), state)
	writeJSON(w, http.StatusOK, QueryResult{Items: dtos, TotalRecordCount: len(items), StartIndex: start})
	return true
}
