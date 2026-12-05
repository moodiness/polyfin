package jellyfin

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/stremio"
)

// The addon's collections and search (see stremiooutput.go).
//
// A library of an addon's collection catalog, as a metadata addon serves
// its collections to Jellyfin apps, is mirrored: the addon serves the
// metadata addon's catalogs the user reaches through such libraries as
// that addon declares them (see library.Service.AppMirrors), so that an
// app shows them as it shows that addon's, through Polyfin:
//   - The libraries' collection catalogs and every catalog their
//     collections, and those within them, use as sources, with the same
//     types, names, order, showInHome and extras, required ones and their
//     options included, under identifiers of Polyfin's (see
//     stremioMirrorID). Stremio apps show on their board the catalogs
//     without required extra, the metadata addon's home rows, first, and
//     the others in Discover only.
//   - A page of a collection catalog lists its collections, each marked
//     with an empty collection block, as the collections protocol marks
//     them; a page of another catalog lists its titles as a collection
//     that groups it alone lists them (see library.Service.AppMirrorTitles).
//   - A collection's description gives its collection block, its sources
//     named by the mirrored catalogs and the collections within it by
//     Polyfin's identifiers (see stremioCollectionMeta).
//
// Nuvio apps read no collection an addon serves: they show the
// collections a user made or imported, whose folders show catalogs of
// installed addons, named by the addon's manifest identifier, the
// catalog's type and identifier and a genre. The addon serves the user's
// collection libraries in that form, for them to import, as a metadata
// addon exports its own (see stremioNuvioCollections); at the address for
// Nuvio apps, which cannot open a collection, it mirrors no collection
// catalog.
//
// The search across the user's libraries is a catalog of movies and one
// of series that require a search: Stremio and Nuvio apps show them in
// their search only. Each answers what the user's Jellyfin apps find
// searching titles of its type (see the searchTerm listing), the titles of
// addons' catalogs included, within the user's rules.

// stremioMirrorPrefix starts the identifiers of mirrored catalogs (see
// stremioMirrorID).
const stremioMirrorPrefix = "polyfin."

// stremioMirrorID is the identifier the addon serves catalog id of addon
// under: the catalog's own after Polyfin's identifier of the addon, so
// that no two addons' catalogs share one.
func stremioMirrorID(addon accounts.ID, id string) string {
	return stremioMirrorPrefix + addon.String() + "." + id
}

// stremioMirrored reads the addon and the catalog identifier of a
// mirrored catalog's identifier.
func stremioMirrored(id string) (accounts.ID, string, bool) {
	rest, ok := strings.CutPrefix(id, stremioMirrorPrefix)
	raw, catalog, cut := strings.Cut(rest, ".")
	addon, err := accounts.ParseID(raw)
	return addon, catalog, ok && cut && err == nil && catalog != ""
}

// stremioCollectionLibraries lists the user's libraries of collections
// among catalogs, in order.
func stremioCollectionLibraries(catalogs []library.AppCatalog) []accounts.ID {
	var libraries []accounts.ID
	for _, c := range catalogs {
		if c.Kind == library.KindCollection {
			libraries = append(libraries, c.ID)
		}
	}
	return libraries
}

// stremioMirrorCatalogs declares the catalogs of mirrors (see above): the
// home catalogs, those without required extra, then the others, each in
// its addon's order, without collection catalogs for Nuvio apps. types are
// their types, in order, each once.
func stremioMirrorCatalogs(mirrors []library.AppMirror, nuvio bool) (home, others []stremio.Catalog, types []string) {
	for _, m := range mirrors {
		for _, c := range m.Catalogs {
			if nuvio && c.Type == "collection" {
				continue
			}
			mirrored := c
			mirrored.ID = stremioMirrorID(m.Addon, c.ID)
			if slices.ContainsFunc(c.Extra, func(e stremio.Extra) bool { return e.IsRequired }) {
				others = append(others, mirrored)
			} else {
				home = append(home, mirrored)
			}
			if !slices.Contains(types, c.Type) {
				types = append(types, c.Type)
			}
		}
	}
	return home, others, types
}

// stremioMirrorPage answers a page of a mirrored catalog, id, of a type,
// from skip, narrowed to genre or searching search when set: a
// collection catalog's collections, all on its first page, marked as
// collections; another's movies and series. A catalog the user does not
// reach is ErrNotFound; a collection catalog lists nothing for Nuvio
// apps, which kept it from before.
func (h *Handler) stremioMirrorPage(ctx context.Context, user accounts.User, base, kind, id, genre, search string, skip int) ([]stremio.Meta, error) {
	addon, catalogID, ok := stremioMirrored(id)
	if !ok {
		return nil, library.ErrNotFound
	}
	if kind == "collection" && stremioFromNuvio(ctx) {
		return nil, nil
	}
	catalogs, err := h.stremioCatalogs(ctx, user)
	if err != nil {
		return nil, err
	}
	libraries := stremioCollectionLibraries(catalogs)
	catalog, collections, err := h.Library.AppMirrored(ctx, user, libraries, addon, kind, catalogID)
	if err != nil {
		return nil, err
	}
	if collections != (accounts.ID{}) {
		if skip > 0 {
			return nil, nil
		}
		// Without generated images: a collection's own poster, else none,
		// as the metadata addon gives it, within the read's 3 seconds.
		list, err := h.Library.AppCollections(ctx, user, collections)
		if err != nil {
			return nil, err
		}
		var metas []stremio.Meta
		for _, c := range list {
			if c.Parent == (accounts.ID{}) {
				metas = append(metas, stremioCollectionPreview(base, c.Item))
			}
		}
		return metas, nil
	}
	window, err := h.Library.AppMirrorTitles(ctx, user, libraries, addon, catalog, genre, search, skip, stremioPage)
	if err != nil {
		return nil, err
	}
	metas := make([]stremio.Meta, 0, len(window.Items))
	for _, item := range window.Items {
		if item.Kind == library.KindMovie || item.Kind == library.KindSeries {
			metas = append(metas, stremioPreview(base, item))
		}
	}
	return metas, nil
}

// stremioCollectionPreview describes a collection as a catalog lists it,
// with an empty collection block, as the collections protocol marks a
// collection without opening it.
func stremioCollectionPreview(base string, item library.Item) stremio.Meta {
	meta := stremioPreview(base, item)
	meta.Collection = &stremio.Collection{}
	return meta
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

// stremioCollectionMeta describes the collection the addon names id, of
// one of the user's libraries of collections, as the collections
// protocol has it: its name, description and Polyfin's images, then its
// collection block as its addon gives it (see
// library.AppCollection.Collection), the collections within it the user
// is shown as its items, marked as collections, and its sources named by
// the mirrored catalogs (see stremioMirrorID), of its own addon, which
// they name no more.
func (h *Handler) stremioCollectionMeta(ctx context.Context, user accounts.User, base, id string) (stremio.Meta, bool, error) {
	raw, ok := strings.CutPrefix(id, stremioPrefix)
	parsed, err := accounts.ParseID(raw)
	if !ok || err != nil {
		return stremio.Meta{}, false, nil
	}
	collection, _, err := h.Library.AppCollection(ctx, user, parsed)
	if err != nil {
		return stremio.Meta{}, false, ignoreNotFound(err)
	}
	meta := stremioPreview(base, collection.Item)
	block := stremio.Collection{}
	if collection.Collection != nil {
		block = *collection.Collection
		block.Items, block.Sources = nil, nil
		for _, src := range collection.Collection.Sources {
			src.CatalogID = stremioMirrorID(collection.Addon, src.CatalogID)
			block.Sources = append(block.Sources, src)
		}
	}
	for _, item := range collection.Within {
		block.Items = append(block.Items, stremioCollectionPreview(base, item))
	}
	meta.Collection = &block
	return meta, true, nil
}

// nuvioCollection is a collection as Nuvio apps import it, as a metadata
// addon exports its own (toNuvioCollections, nuvioExport.ts): a row of
// folders on their home screen, each of which opens its sources'
// catalogs.
type nuvioCollection struct {
	ID               string        `json:"id"`
	Title            string        `json:"title"`
	BackdropImageURL *string       `json:"backdropImageUrl"`
	PinToTop         bool          `json:"pinToTop"`
	FocusGlowEnabled bool          `json:"focusGlowEnabled"`
	ViewMode         string        `json:"viewMode"`
	ShowAllTab       bool          `json:"showAllTab"`
	Folders          []nuvioFolder `json:"folders"`
}

// nuvioFolder is a folder of a nuvioCollection. Nuvio reads its sources,
// and catalogSources where an older version reads only those.
type nuvioFolder struct {
	ID              string               `json:"id"`
	Title           string               `json:"title"`
	CoverImageURL   *string              `json:"coverImageUrl"`
	FocusGifURL     *string              `json:"focusGifUrl"`
	FocusGifEnabled bool                 `json:"focusGifEnabled"`
	CoverEmoji      *string              `json:"coverEmoji"`
	TileShape       string               `json:"tileShape"`
	HideTitle       bool                 `json:"hideTitle"`
	Sources         []nuvioSource        `json:"sources"`
	CatalogSources  []nuvioCatalogSource `json:"catalogSources"`
	HeroBackdropURL *string              `json:"heroBackdropUrl"`
	HeroVideoURL    *string              `json:"heroVideoUrl"`
	TitleLogoURL    *string              `json:"titleLogoUrl"`
}

// nuvioCatalogSource names a catalog of an installed addon, by its
// manifest's identifier, narrowed to a genre.
type nuvioCatalogSource struct {
	AddonID      string  `json:"addonId"`
	AddonBaseURL string  `json:"addonBaseUrl"`
	AddonName    string  `json:"addonName"`
	Type         string  `json:"type"`
	CatalogID    string  `json:"catalogId"`
	CatalogName  string  `json:"catalogName"`
	Title        string  `json:"title"`
	Genre        *string `json:"genre"`
}

// nuvioSource is a nuvioCatalogSource among a folder's sources.
type nuvioSource struct {
	Provider string `json:"provider"`
	nuvioCatalogSource
}

// stremioNuvioCollections answers the user's libraries of collections as
// Nuvio apps import collections, in the manifest's order, as a metadata
// addon exports its own (see nuvioCollection): a collection of each
// library, under its name, laid out as its first collection's block
// says; a folder of each of its collections, with Polyfin's copies of the
// collection's own images, none generated, whose
// sources are its sources then those of the collections within it (see
// library.AppCollection.Sources), named by the mirrored catalogs of the
// addon the request came to, by its manifest's identifier and address.
// A collection without a name has no folder, as Nuvio Mobile refuses a
// whole import for one folder without a title.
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
	name := h.Accounts.Settings().ServerName
	if name == "" {
		name = "Polyfin"
	}
	identity := nuvioCatalogSource{AddonID: h.stremioManifestID(link), AddonBaseURL: stremioRoot(r), AddonName: name}
	// The libraries are read at once, with the catalogs they reach, each
	// within its 3 seconds, without generated images, as the metadata
	// addon's export gives a folder's own cover only.
	var mirrors []library.AppMirror
	var mirrorsErr error
	lists := make([][]library.AppCollection, len(catalogs))
	var read sync.WaitGroup
	read.Go(func() { mirrors, mirrorsErr = h.Library.AppMirrors(ctx, user, stremioCollectionLibraries(catalogs)) })
	for i, c := range catalogs {
		if c.Kind != library.KindCollection {
			continue
		}
		read.Go(func() {
			list, err := h.Library.AppCollections(ctx, user, c.ID)
			if err != nil {
				if ctx.Err() == nil {
					h.Logger.Warn("The collections of a library could not be read for Nuvio apps", "library", c.ID, "error", err)
				}
				return
			}
			lists[i] = list
		})
	}
	read.Wait()
	if mirrorsErr != nil {
		h.internalError(w, r, mirrorsErr)
		return
	}
	result := []nuvioCollection{}
	for i, c := range catalogs {
		if c.Kind != library.KindCollection {
			continue
		}
		collection := nuvioCollection{ID: c.ID.String(), Title: c.Name, FocusGlowEnabled: true, ViewMode: "TABBED_GRID", ShowAllTab: true}
		for _, entry := range lists[i] {
			if entry.Parent != (accounts.ID{}) || strings.TrimSpace(entry.Item.Name) == "" {
				continue
			}
			if len(collection.Folders) == 0 && entry.Collection != nil {
				if entry.Collection.Layout == "rows" {
					collection.ViewMode = "ROWS"
				}
				collection.ShowAllTab = entry.Collection.ShowAll == nil || *entry.Collection.ShowAll
			}
			collection.Folders = append(collection.Folders, nuvioFolderOf(base, identity, mirrors, entry))
		}
		if len(collection.Folders) > 0 {
			result = append(result, collection)
		}
	}
	writeStremio(w, result)
}

// nuvioFolderOf is the folder of a collection, its sources those of the
// addon identity names (see stremioNuvioCollections), each under its
// name in its collection, else its catalog's in mirrors, without the
// genre the collections protocol adds after it.
func nuvioFolderOf(base string, identity nuvioCatalogSource, mirrors []library.AppMirror, c library.AppCollection) nuvioFolder {
	folder := nuvioFolder{ID: c.Item.ID.String(), Title: c.Item.Name, CoverImageURL: nuvioImage(base, c.Item, "Primary"), FocusGifEnabled: true,
		TileShape: nuvioTileShape(c.Item), Sources: []nuvioSource{}, CatalogSources: []nuvioCatalogSource{},
		HeroBackdropURL: nuvioImage(base, c.Item, "Backdrop"), TitleLogoURL: nuvioImage(base, c.Item, "Logo")}
	for _, src := range c.Sources {
		source := identity
		source.Type = strings.ToLower(src.Type)
		source.CatalogID = stremioMirrorID(c.Addon, src.CatalogID)
		source.CatalogName = strings.TrimSpace(strings.TrimSuffix(src.Name, " · "+src.Genre))
		if source.CatalogName == "" {
			source.CatalogName = nuvioCatalogName(mirrors, c.Addon, src)
		}
		source.Title = source.CatalogName
		if src.Genre != "" {
			source.Genre = &src.Genre
		}
		folder.Sources = append(folder.Sources, nuvioSource{Provider: "addon", nuvioCatalogSource: source})
		folder.CatalogSources = append(folder.CatalogSources, source)
	}
	return folder
}

// nuvioCatalogName is the name of the catalog of addon src names, among
// mirrors, else the mirrored catalog's identifier.
func nuvioCatalogName(mirrors []library.AppMirror, addon accounts.ID, src stremio.CollectionSource) string {
	for _, m := range mirrors {
		if m.Addon != addon {
			continue
		}
		for _, c := range m.Catalogs {
			if c.Type == src.Type && c.ID == src.CatalogID && c.Name != "" {
				return c.Name
			}
		}
	}
	return stremioMirrorID(addon, src.CatalogID)
}

// nuvioImage is Polyfin's address of an item's image of imageType, nil
// for none.
func nuvioImage(base string, item library.Item, imageType string) *string {
	if address := stremioImage(base, item, imageType); address != "" {
		return &address
	}
	return nil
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
