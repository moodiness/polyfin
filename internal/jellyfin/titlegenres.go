package jellyfin

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// genresOnly reports whether the listing is narrowed to genres alone, by
// name or by identifier: neither studios, tags nor years, which no
// title's genres stand for.
func (f nameFilter) genresOnly() bool {
	return (len(f.genres) > 0 || len(f.genreIDs) > 0) && len(f.studios) == 0 && len(f.studioIDs) == 0 && len(f.tags) == 0 &&
		len(f.years) == 0
}

// hasGenre reports whether a title has one of the genres the listing asks
// for, by name in any letter case or by identifier (see nameID): titles
// of any of them are listed, as in Jellyfin.
func (f nameFilter) hasGenre(item library.Item) bool {
	return slices.ContainsFunc(item.Genres, func(genre string) bool {
		genre = strings.TrimSpace(genre)
		return slices.ContainsFunc(f.genres, func(name string) bool { return strings.EqualFold(name, genre) }) ||
			slices.Contains(f.genreIDs, nameID(genreNamed.kind, genre))
	})
}

func (f nameFilter) yearsOnly() bool {
	return len(f.years) > 0 && len(f.names) == 0 && len(f.genreIDs) == 0 && len(f.studioIDs) == 0
}

// titleNameListing applies a filter not offered by a catalog to the
// same visible titles and saved details that supplied the menu. A year
// may be requested across libraries, where a title can appear more than once.
func (h *Handler) titleNameListing(w http.ResponseWriter, r *http.Request, user accounts.User, parent *accounts.ID,
	f nameFilter, fields fieldSet, keep func(library.Item) bool, start, limit int) {
	start = max(start, 0)
	pages, err := h.filterPages(r, user, parent, false)
	if err != nil && !errors.Is(err, library.ErrNotFound) {
		h.browseError(w, r, err)
		return
	}
	var kept []library.Item
	seen := map[accounts.ID]bool{}
	details := library.FilterFields{Genres: f.genresOnly(), Years: f.yearsOnly()}
	more := false
	for _, page := range pages {
		more = more || page.more
		err := h.visitFilterTitles(r.Context(), user, page.items, keep, details, func(items []library.Item) {
			var tags [][]string
			if len(f.tags) > 0 {
				tags = h.Library.TagsShown(r.Context(), items)
			}
			for i := range items {
				item := &items[i]
				if seen[item.ID] {
					continue
				}
				var matched bool
				switch {
				case len(f.years) > 0:
					y := productionYear(item)
					matched = y > 0 && slices.Contains(f.years, strconv.Itoa(y))
				case len(f.tags) > 0:
					matched = f.hasTag(tags[i])
				default:
					matched = f.hasGenre(*item)
				}
				if matched {
					seen[item.ID] = true
					kept = append(kept, *item)
				}
			}
		})
		if err != nil {
			h.internalError(w, r, err)
			return
		}
	}
	if wholeListing(r) && parent != nil {
		limit = library.WholeListing
	}
	if len(listQuery(r, "sortBy")) > 0 {
		state, err := h.userState(r.Context(), user, kept)
		if err != nil {
			h.internalError(w, r, err)
			return
		}
		kept = h.sortListed(r, user, kept, state)
	}
	items, err := h.dtos(r, user, kept[min(start, len(kept)):min(start+limit, len(kept))], fields, keep)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	if more {
		// For Silo's apps: the library holds more titles than were looked
		// at (see partialTotalHeader).
		w.Header().Set(partialTotalHeader, "true")
	}
	writeJSON(w, http.StatusOK, QueryResult{Items: items, TotalRecordCount: len(kept), StartIndex: start})
}
