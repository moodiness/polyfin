package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/i18n"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/stremio"
)

// The addon's collections and search (see stremiooutput.go).
//
// A library of an addon's collection catalog, as a metadata addon serves
// its collections to Jellyfin apps, is listed as those apps list it (see
// library.Service.AppCollections), in two ways:
//   - A catalog of Stremio's collection type, without required extra,
//     under the library's name: Stremio apps show it as a row of their
//     board, its collections with their names, images and descriptions,
//     and open each as a page (see stremioCollectionMeta) whose links open
//     the collection's titles, all of them in Discover, and the
//     collections within it. Nuvio apps, which show such a row but cannot
//     open its collections, do not get it (see stremioNuvioPath); Nuvio
//     TV leaves it off its home screen anyway (showInHome).
//   - A catalog of movies and one of series, under the same name and
//     identifier, whose required genre is one of the library's
//     collections: Stremio apps show them in Discover only, the
//     collection chosen among the genres, and Nuvio apps load them for
//     the collections they import (see stremioNuvioCollections). A page
//     lists the collection's titles of that type as its Jellyfin listing
//     narrowed to that type lists them, through the same catalog pages.
//
// Nuvio apps read no collection an addon serves: they show the
// collections a user made or imported, whose folders show catalogs of
// installed addons, named by the addon's manifest identifier, the
// catalog's type and identifier and a genre. The addon serves the user's
// collection libraries in that form, for them to import.
//
// The search across the user's libraries is a catalog of movies and one
// of series that require a search: Stremio and Nuvio apps show them in
// their search only. Each answers what the user's Jellyfin apps find
// searching titles of its type (see the searchTerm listing), the titles of
// addons' catalogs included, within the user's rules.

// stremioCollections reads the collections of the user's libraries of
// collections among catalogs, by library, all at once, each library's
// descriptions fetched 8 at a time (see library.Service.AppCollections);
// with images when the answer shows them. A library whose collections
// cannot be read is left out, logged: the addon's other catalogs still
// list.
func (h *Handler) stremioCollections(ctx context.Context, user accounts.User, catalogs []library.AppCatalog, images bool) map[accounts.ID][]library.AppCollection {
	result := map[accounts.ID][]library.AppCollection{}
	var mu sync.Mutex
	var read sync.WaitGroup
	for _, c := range catalogs {
		if c.Kind != library.KindCollection {
			continue
		}
		read.Go(func() {
			list, err := h.Library.AppCollections(ctx, user, c.ID, images)
			if err != nil {
				if ctx.Err() == nil {
					h.Logger.Warn("The collections of a library could not be read for Stremio apps", "library", c.ID, "error", err)
				}
				return
			}
			mu.Lock()
			defer mu.Unlock()
			result[c.ID] = list
		})
	}
	read.Wait()
	return result
}

// stremioCollectionCatalogs declares the catalogs of c, a library of
// collections (see above): its row of collections, with row, then a
// catalog of each type of titles its collections list, whose genres are
// their names, none for a type none lists.
func stremioCollectionCatalogs(c library.AppCatalog, collections []library.AppCollection, row bool) []stremio.Catalog {
	off := false
	id := stremioCatalogPrefix + c.ID.String()
	var list []stremio.Catalog
	if row {
		list = append(list, stremio.Catalog{Type: "collection", ID: id, Name: c.Name, Extra: []stremio.Extra{{Name: "skip"}}, ShowInHome: &off})
	}
	for _, kind := range []library.Kind{library.KindMovie, library.KindSeries} {
		var names []string
		for _, collection := range collections {
			if slices.Contains(collection.Kinds, kind) {
				names = append(names, collection.Name)
			}
		}
		if len(names) > 0 {
			list = append(list, stremio.Catalog{Type: stremioType(kind), ID: id, Name: c.Name, ShowInHome: &off,
				Extra: []stremio.Extra{{Name: "genre", IsRequired: true, Options: names}, {Name: "skip"}}})
		}
	}
	return list
}

// stremioSearchCatalogs declares the search across the user's libraries,
// named after the server: a catalog of movies and one of series, which
// only a search lists.
func stremioSearchCatalogs(name string) []stremio.Catalog {
	extra := []stremio.Extra{{Name: "search", IsRequired: true}, {Name: "skip"}}
	return []stremio.Catalog{{Type: "movie", ID: stremioSearch, Name: name, Extra: extra},
		{Type: "series", ID: stremioSearch, Name: name, Extra: extra}}
}

// stremioKind is the kind of the titles of a Stremio type, movie or
// series.
func stremioKind(kind string) library.Kind {
	if kind == "series" {
		return library.KindSeries
	}
	return library.KindMovie
}

// stremioCollectionTitles is a page of the titles of kind, movie or
// series, of the collection of catalog that name names, from skip.
func (h *Handler) stremioCollectionTitles(ctx context.Context, user accounts.User, base string, catalog accounts.ID, name, kind string, skip int) ([]stremio.Meta, error) {
	window, err := h.Library.AppCollectionTitles(ctx, user, catalog, name, stremioKind(kind), skip, stremioPage)
	if err != nil {
		return nil, err
	}
	metas := make([]stremio.Meta, 0, len(window.Items))
	for _, item := range window.Items {
		metas = append(metas, stremioPreview(base, item))
	}
	return metas, nil
}

// stremioSearchPage is a page of what the search across the user's
// libraries finds of kind, movie or series, from skip: as their Jellyfin
// apps' search of titles of that type finds them, parental control and
// blocked genres applied. A search lists a hundred titles at most: a page
// past the first lists none.
func (h *Handler) stremioSearchPage(ctx context.Context, user accounts.User, base, kind, term string, skip int) ([]stremio.Meta, error) {
	if term == "" || skip >= stremioPage {
		return nil, nil
	}
	want := stremioKind(kind)
	found, err := h.Library.Search(ctx, user, term, []library.Kind{want}, stremioPage)
	if err != nil {
		return nil, err
	}
	var metas []stremio.Meta
	for _, item := range stremioWindow(found, skip) {
		if item.Kind == want {
			metas = append(metas, stremioPreview(base, item))
		}
	}
	return metas, nil
}

// stremioCollectionMeta is a collection's description, with its links.
type stremioCollectionMeta struct {
	stremio.Meta
	Links []stremioLink `json:"links,omitempty"`
}

// stremioLink is a link of a description, which Stremio apps show under
// its category and open when it is one of their own addresses.
type stremioLink struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	URL      string `json:"url"`
}

// The texts of a collection's page (see stremioCollectionMeta), in the
// user's language: the names of the types of its titles, which name the
// groups of their links and the links to Discover, the group of those
// links, and the counts of its titles, one or many of a type.
var (
	stremioMoviesLink     = i18n.Text{"Movies", "Films", "Filme", "Películas", "Film", "Filmes"}
	stremioSeriesLink     = i18n.Text{"Series", "Séries", "Serien", "Series", "Serie TV", "Séries"}
	stremioBrowseCategory = i18n.Text{"Browse", "Parcourir", "Durchsuchen", "Explorar", "Sfoglia", "Explorar"}
	stremioMovieCount     = [2]i18n.Text{
		{"%s movie", "%s film", "%s Film", "%s película", "%s film", "%s filme"},
		{"%s movies", "%s films", "%s Filme", "%s películas", "%s film", "%s filmes"},
	}
	stremioSeriesCount = [2]i18n.Text{
		{"%s series", "%s série", "%s Serie", "%s serie", "%s serie TV", "%s série"},
		{"%s series", "%s séries", "%s Serien", "%s series", "%s serie TV", "%s séries"},
	}
)

// stremioCollectionLinks bounds the links of a collection's page to its
// titles of each type: its first ones, as its listing orders them.
const stremioCollectionLinks = 12

// stremioCollectionKind is what a collection's page shows of its titles of
// a kind: the first ones, and how many there are, followed by + when more
// may follow; no count when they could not be read.
type stremioCollectionKind struct {
	kind  library.Kind
	items []library.Item
	count string
}

// stremioCollectionMeta describes the collection the addon names id, of
// one of the user's libraries of collections, as a page of Stremio apps
// shows it: its poster, logo and background, Polyfin's images, its
// background else that of its first title having one, its description,
// the counts of its titles of each type as its release information,
// which the page shows among its facts, then its links, by group:
//   - each type's first titles, as its listing orders them, opening their
//     pages, named as the addon names titles (see stremioID);
//   - its titles of each type in Discover, on the catalog of that type of
//     its library with the collection chosen, with their count;
//   - the collections within it.
//
// Its titles are read as a whole Jellyfin listing of the collection
// narrowed to that type reads them (see library.Service.Whole), within the
// user's rules, the types at once. A type whose titles cannot be read now
// keeps its link to Discover, without a count. manifest is the address of
// the addon's manifest, which Stremio apps know the addon by. The texts
// are in the user's language (see library.Service.Language), the names
// as they are; Stremio apps open a link by its address alone. A
// collection plays nothing: Stremio apps still show its empty streams.
func (h *Handler) stremioCollectionMeta(ctx context.Context, user accounts.User, base, manifest, id string) (stremioCollectionMeta, bool, error) {
	raw, ok := strings.CutPrefix(id, stremioPrefix)
	parsed, err := accounts.ParseID(raw)
	if !ok || err != nil {
		return stremioCollectionMeta{}, false, nil
	}
	collection, catalog, err := h.Library.AppCollection(ctx, user, parsed)
	if err != nil {
		return stremioCollectionMeta{}, false, ignoreNotFound(err)
	}
	language, err := h.Library.Language(ctx, user)
	if err != nil {
		return stremioCollectionMeta{}, false, err
	}
	kinds := make([]stremioCollectionKind, len(collection.Kinds))
	var read sync.WaitGroup
	for i, kind := range collection.Kinds {
		read.Go(func() {
			page, err := h.Library.Whole(library.WithKinds(ctx, func(k library.Kind) bool { return k == kind }), user, collection.Item.ID,
				0, stremioCollectionLinks, "")
			// A catalog whose type does not tell its titles' lists both
			// types: the type's titles alone are linked and counted.
			items := slices.DeleteFunc(page.Items, func(item library.Item) bool { return item.Kind != kind })
			count := strconv.Itoa(len(items))
			switch {
			case err != nil:
				// Titles that cannot be read now leave the type its link to
				// Discover, without a count.
				if ctx.Err() == nil && !errors.Is(err, library.ErrNotFound) {
					h.Logger.Warn("The titles of a collection could not be read for Stremio apps", "collection", collection.Item.ID, "error", err)
				}
				items, count = nil, ""
			case page.More:
				count += "+"
			}
			kinds[i] = stremioCollectionKind{kind: kind, items: items, count: count}
		})
	}
	read.Wait()
	if err := ctx.Err(); err != nil {
		return stremioCollectionMeta{}, false, err
	}
	// A type whose titles the user may see none of, now, has no links.
	kinds = slices.DeleteFunc(kinds, func(k stremioCollectionKind) bool { return k.count == "0" })
	meta := stremioCollectionMeta{Meta: stremioPreview(base, collection.Item)}
	var counts []string
	for _, k := range kinds {
		name, count := stremioMoviesLink.In(language), stremioMovieCount
		if k.kind == library.KindSeries {
			name, count = stremioSeriesLink.In(language), stremioSeriesCount
		}
		many := 1
		if k.count == "1" {
			many = 0
		}
		if k.count != "" {
			counts = append(counts, fmt.Sprintf(count[many].In(language), k.count))
		}
		for _, item := range k.items[:min(len(k.items), stremioCollectionLinks)] {
			meta.Links = append(meta.Links, stremioLink{Name: item.Name, Category: name,
				URL: "stremio:///detail/" + stremioType(k.kind) + "/" + stremioComponent(stremioID(item))})
			if meta.Background == "" {
				meta.Background = stremioImage(base, item, "Backdrop")
			}
		}
	}
	browse := stremioBrowseCategory.In(language)
	for _, k := range kinds {
		name := stremioMoviesLink.In(language)
		if k.kind == library.KindSeries {
			name = stremioSeriesLink.In(language)
		}
		if k.count != "" {
			name += " (" + k.count + ")"
		}
		meta.Links = append(meta.Links, stremioLink{Name: name, Category: browse,
			URL: stremioDiscoverLink(manifest, stremioType(k.kind), stremioCatalogPrefix+catalog.String(), collection.Name)})
	}
	within := library.CollectionsName(language)
	for _, c := range collection.Within {
		meta.Links = append(meta.Links, stremioLink{Name: c.Name, Category: within,
			URL: "stremio:///detail/collection/" + stremioComponent(stremioPrefix+c.ID.String())})
	}
	meta.ReleaseInfo = stremio.Text(strings.Join(counts, " · "))
	return meta, true, nil
}

// stremioDiscoverLink is Stremio's address of the page of a catalog of
// the addon of manifest, of a type, chosen in Discover with genre, as
// stremio-core makes it (DiscoverDeepLinks, src/deep_links/mod.rs at
// feff147b): stremio:///discover/{manifest}/{type}/{catalog}?genre={genre},
// each part escaped as encodeURIComponent escapes it.
func stremioDiscoverLink(manifest, kind, catalog, genre string) string {
	return "stremio:///discover/" + stremioComponent(manifest) + "/" + stremioComponent(kind) + "/" + stremioComponent(catalog) +
		"?genre=" + stremioComponent(genre)
}

// stremioComponent escapes s as stremio-core's URI_COMPONENT_ENCODE_SET
// does (src/constants.rs at feff147b), as encodeURIComponent: every byte
// but letters, digits and -_.!~*'().
func stremioComponent(s string) string {
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// nuvioCollection is a collection as Nuvio apps import it (Collection in
// NuvioMobile's collection/CollectionModels.kt): a row of folders on their
// home screen, each of which opens its sources' catalogs.
type nuvioCollection struct {
	ID      string        `json:"id"`
	Title   string        `json:"title"`
	Folders []nuvioFolder `json:"folders"`
}

// nuvioFolder is a folder of a nuvioCollection. Nuvio reads its sources,
// and catalogSources where an older version reads only those.
type nuvioFolder struct {
	ID             string               `json:"id"`
	Title          string               `json:"title"`
	CoverImageURL  string               `json:"coverImageUrl,omitempty"`
	TileShape      string               `json:"tileShape"`
	Sources        []nuvioSource        `json:"sources"`
	CatalogSources []nuvioCatalogSource `json:"catalogSources"`
}

// nuvioCatalogSource names a catalog of an installed addon, by its
// manifest's identifier, narrowed to a genre.
type nuvioCatalogSource struct {
	AddonID   string `json:"addonId"`
	Type      string `json:"type"`
	CatalogID string `json:"catalogId"`
	Genre     string `json:"genre"`
}

// nuvioSource is a nuvioCatalogSource among a folder's sources.
type nuvioSource struct {
	Provider string `json:"provider"`
	nuvioCatalogSource
}

// stremioNuvioCollections answers the user's libraries of collections as
// Nuvio apps import collections (see above), in the manifest's order: a
// collection of each library, a folder of each of its collections, with
// its image, whose sources are the addon's catalogs of the collection's
// titles of each type, then those of the collections within it, each a
// tab of the folder. The addon is named by its manifest's identifier, as
// installed from the same link. A collection without a name has no folder,
// as Nuvio Mobile refuses a whole import for one folder without a title.
func (h *Handler) stremioNuvioCollections(w http.ResponseWriter, r *http.Request) {
	link, user, ok := h.openStremioLink(w, r)
	if !ok {
		return
	}
	ctx, base := r.Context(), baseURL(r)
	catalogs, err := h.stremioCatalogs(ctx, user)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	collections := h.stremioCollections(ctx, user, catalogs, true)
	addon := h.stremioManifestID(link)
	result := []nuvioCollection{}
	for _, c := range catalogs {
		var folders []nuvioFolder
		// A collection within another follows it (see AppCollections): its
		// sources go to the folder of the collection last listed, none to
		// that of one without a name.
		current := -1
		for _, collection := range collections[c.ID] {
			if collection.Parent == (accounts.ID{}) {
				current = -1
				if strings.TrimSpace(collection.Item.Name) == "" {
					continue
				}
				current = len(folders)
				folders = append(folders, nuvioFolder{ID: collection.Item.ID.String(), Title: collection.Item.Name,
					CoverImageURL: stremioImage(base, collection.Item, "Primary"), TileShape: nuvioTileShape(collection.Item),
					Sources: []nuvioSource{}, CatalogSources: []nuvioCatalogSource{}})
			}
			if current < 0 {
				continue
			}
			folder := &folders[current]
			for _, kind := range collection.Kinds {
				source := nuvioCatalogSource{AddonID: addon, Type: stremioType(kind), CatalogID: stremioCatalogPrefix + c.ID.String(), Genre: collection.Name}
				folder.Sources = append(folder.Sources, nuvioSource{Provider: "addon", nuvioCatalogSource: source})
				folder.CatalogSources = append(folder.CatalogSources, source)
			}
		}
		if len(folders) > 0 {
			result = append(result, nuvioCollection{ID: c.ID.String(), Title: c.Name, Folders: folders})
		}
	}
	writeStremio(w, result)
}

// nuvioTileShape is the shape of the tile of a collection's folder in
// Nuvio apps, as Nuvio TV takes it: its poster's shape, in capitals. Nuvio
// TV refuses a whole import for "landscape", and reads "wide" as a poster.
func nuvioTileShape(item library.Item) string {
	switch {
	case item.WidePrimary || item.PosterShape == stremio.ShapeLandscape:
		return "LANDSCAPE"
	case item.PosterShape == stremio.ShapeSquare:
		return "SQUARE"
	}
	return "POSTER"
}
