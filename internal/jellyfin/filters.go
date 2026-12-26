package jellyfin

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

type videoFilters struct {
	Genres          []string
	Tags            []string
	OfficialRatings []string
	Years           []int
}

type filterNames map[string]string

func (names filterNames) add(values []string) {
	for _, name := range values {
		name = strings.TrimSpace(name)
		if key := strings.ToLower(name); name != "" && names[key] == "" {
			names[key] = name
		}
	}
}

func (names filterNames) sorted() []string {
	values := make([]string, 0, len(names))
	for _, key := range slices.Sorted(maps.Keys(names)) {
		values = append(values, names[key])
	}
	return values
}

// scanLimit bounds a remote catalog's contribution to a filter menu.
// Read pages already kept together. For a new catalog ask only for its
// first page. Stored libraries can reuse the whole order by name.
const scanLimit = 2000

type filterPage struct {
	options []string
	items   []library.Item
	more    bool
	smart   *library.SmartFilter
}

func (h *Handler) filterTitles(ctx, first context.Context, user accounts.User, l library.FilterLibrary) (library.Page, error) {
	if l.Stored {
		order, err := h.storedOrder(ctx, user, l.ID, "", library.RatingFilter{}, titleSort{key: "SortName"})
		return library.Page{Items: order.items, More: !order.whole}, err
	}
	page, err := h.Library.Children(library.WithKeptOnly(ctx), user, l.ID, 0, scanLimit, "")
	if err == nil && len(page.Items) == 0 {
		if first.Err() != nil {
			return library.Page{}, first.Err()
		}
		page, err = h.Library.Latest(first, user, l.ID, scanLimit)
	}
	return page, err
}

// filterPages reads only the libraries the viewer can browse. A slow
// catalog cannot hold up the whole server's filter menu. Preserve library
// order so the first spelling of a name is stable regardless of timing.
func (h *Handler) filterPages(r *http.Request, user accounts.User, parent *accounts.ID, request filterRequest) ([]filterPage, error) {
	keep := itemTypeFilter(r)
	ctx := library.WithTitlesThrough(listingContext(r, keep))
	libs, err := h.Library.FilterLibraries(ctx, user, parent, request == filteredTitles)
	if err != nil {
		return nil, err
	}
	pages := make([]filterPage, len(libs))
	first := ctx
	if parent == nil {
		var cancel context.CancelFunc
		first, cancel = context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
	}
	var group errgroup.Group
	group.SetLimit(4)
	for i, l := range libs {
		if l.Smart != nil {
			// A smart list is requested by its own ID, never as part of
			// a server-wide menu.
			pages[i] = filterPage{items: l.Smart.Items, more: l.Smart.More, smart: l.Smart}
			continue
		}
		pages[i].options = l.Genres
		if request == genresMenu && len(l.Genres) > 0 {
			continue
		}
		group.Go(func() (err error) {
			defer recoverInto(h.Logger, &err, "Reading a library's filters ended on a panic", "library", l.ID.String())
			page, err := h.filterTitles(ctx, first, user, l)
			if err != nil {
				if parent != nil {
					return err
				}
				h.Logger.Debug("A library could not supply filters", "library", l.ID.String(), "error", err)
				return nil
			}
			pages[i].items, pages[i].more = page.Items, page.More
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return pages, ctx.Err()
}

// A stored order is shared with concurrent listings. Copy only one
// batch at a time before filling in details which its previews omit.
func (h *Handler) visitFilterTitles(ctx context.Context, user accounts.User, page filterPage,
	keep func(library.Item) bool, fields library.FilterFields, visit func([]library.Item)) error {
	batch := make([]library.Item, 0, min(len(page.items), scanLimit))
	for chunk := range slices.Chunk(page.items, scanLimit) {
		batch = batch[:0]
		for i := range chunk {
			if keep(chunk[i]) {
				batch = append(batch, chunk[i])
			}
		}
		if err := h.Library.FillFilterDetails(ctx, user, batch, fields, page.smart); err != nil {
			return err
		}
		visit(batch)
	}
	return nil
}

type filterRequest int

const (
	genresMenu filterRequest = iota
	filtersMenu
	filters2Menu
	filteredTitles
)

// Keep each menu in step with the titles a listing can use. Catalog
// options are authoritative for that catalog. A catalog without options
// offers its titles' own genres. Years come from the titles in either case.
func (h *Handler) filterMenu(w http.ResponseWriter, r *http.Request, menu filterRequest) (videoFilters, accounts.User, bool) {
	b := bindErrors{}
	id, hasParent := b.guid(r, "parentId")
	user, ok := h.viewer(w, r, b, unknownListingUser)
	var f videoFilters
	if !ok {
		return f, user, false
	}
	var parent *accounts.ID
	if hasParent {
		if h.hiddenLibrary(w, r, user, id) {
			return f, user, false
		}
		parent = &id
	}
	keep := itemTypeFilter(r)
	// TV catalogs are separate from movie and series libraries. The
	// selector covers the whole visible lineup without saving every item.
	include := listQuery(r, "includeItemTypes")
	channelsOnly := len(include) > 0 && !slices.ContainsFunc(include, func(t string) bool { return !namesType(t, library.KindChannel) })
	if id == liveTvViewID || (!hasParent && channelsOnly) {
		names := filterNames{}
		if user.LiveTv && keep(library.Item{Kind: library.KindChannel}) {
			lineup, err := h.Library.ChannelLineup(r.Context(), user, true)
			if err != nil {
				h.browseError(w, r, err)
				return f, user, false
			}
			names.add(lineup.Groups())
		}
		return videoFilters{Genres: names.sorted(), Tags: []string{}, Years: []int{}, OfficialRatings: []string{}}, user, true
	}
	var ratings []accounts.ID
	var list *library.SmartFilter
	pages, err := h.filterPages(r, user, parent, menu)
	if errors.Is(err, library.ErrNotFound) && hasParent {
		// A series or collection can have rated children even though
		// it has no catalog of its own. Preserve those ratings.
		if _, err = h.Library.Item(r.Context(), user, id); err == nil {
			if menu == filtersMenu {
				var page library.Page
				page, err = h.Library.Children(listingContext(r, keep), user, id, 0, scanLimit, "")
				if errors.Is(err, library.ErrNotFound) {
					err = nil
				}
				for _, it := range page.Items {
					if keep(it) {
						ratings = append(ratings, it.ID)
					}
				}
			}
		} else {
			var exists bool
			exists, err = h.ownItemExists(r.Context(), user, id)
			if err == nil && !exists {
				processingError(w, http.StatusBadRequest)
				return f, user, false
			}
		}
	}
	if err != nil {
		h.browseError(w, r, err)
		return f, user, false
	}
	names, tags := filterNames{}, filterNames{}
	years := map[int]bool{}
	f.Years = []int{}
	for _, p := range pages {
		names.add(p.options)
		remaining := scanLimit
		if p.smart != nil {
			list = p.smart
			remaining = len(p.items)
		}
		fields := library.FilterFields{Genres: len(p.options) == 0, Years: menu == filtersMenu}
		err := h.visitFilterTitles(r.Context(), user, p, keep, fields, func(batch []library.Item) {
			for i := range batch {
				it := &batch[i]
				if fields.Genres {
					names.add(it.Genres)
				}
				if menu == filtersMenu {
					if y := productionYear(it); y > 0 && !years[y] {
						years[y] = true
						f.Years = append(f.Years, y)
					}
					if remaining > 0 {
						ratings = append(ratings, it.ID)
						remaining--
					}
				}
			}
			if menu != genresMenu {
				for _, shown := range h.Library.TagsShown(r.Context(), batch) {
					tags.add(shown)
				}
			}
		})
		if err != nil {
			h.internalError(w, r, err)
			return f, user, false
		}
	}
	if menu == genresMenu {
		// genreQuery orders the result after applying the name filters.
		f.Genres = slices.Collect(maps.Values(names))
		return f, user, true
	}
	f.Genres, f.Tags = names.sorted(), tags.sorted()
	if menu == filtersMenu {
		slices.Sort(f.Years)
		f.OfficialRatings, err = h.Library.OfficialRatings(r.Context(), user, ratings, list)
		if err != nil {
			h.browseError(w, r, err)
			return f, user, false
		}
	}
	return f, user, true
}

func (h *Handler) filters(w http.ResponseWriter, r *http.Request) {
	if f, _, ok := h.filterMenu(w, r, filtersMenu); ok {
		writeJSON(w, http.StatusOK, f)
	}
}

func (h *Handler) filters2(w http.ResponseWriter, r *http.Request) {
	f, user, ok := h.filterMenu(w, r, filters2Menu)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"Genres":            h.namedPairs(user.ID, genreNamed, f.Genres),
		"Tags":              f.Tags,
		"AudioLanguages":    []NameValuePair{},
		"SubtitleLanguages": []NameValuePair{},
	})
}

func (h *Handler) genres(w http.ResponseWriter, r *http.Request) {
	if h.musicLibraryGenres(w, r) {
		return
	}
	f, user, ok := h.filterMenu(w, r, genresMenu)
	if !ok {
		return
	}
	start, limit, ok := genreQuery(w, r, &f.Genres, func(name string) string { return name })
	if !ok {
		return
	}
	items := make([]BaseItemDto, 0, len(f.Genres))
	for _, genre := range h.namedPairs(user.ID, genreNamed, f.Genres) {
		items = append(items, h.namedListDto(genre, genreNamed))
	}
	writeJSON(w, http.StatusOK, pageOf(items, start, limit, len(items)))
}
