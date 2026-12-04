package jellyfin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// stremioCollectionSetup is a server with a metadata addon of the
// server's whose one library is its collection catalog, Genres, required
// to be narrowed to the genre None, as a metadata addon declares its
// collection catalogs. Genres lists five collections:
//   - Drama groups the catalog of movies Tide, which searches; the
//     descriptions rate its first movie PG and leave the second unrated.
//     Its description, not its listing, gives a background and a logo.
//   - Animation, its poster landscape, groups the catalog of movies Kite,
//     rated PG, whose movie has a background, and holds the collection
//     Shows, which groups the catalog of series Kite Shows, rated TV-MA,
//     of the genre Horror.
//   - Thriller groups the catalog of movies Dark, rated R, of the genre
//     Horror.
//   - Family and another Family each group a catalog of movies rated PG:
//     Home One holds one, Home Two 14, more than a collection's page
//     links to.
//
// With unnamed, a sixth collection, whose name is only spaces, groups
// Home One. The catalogs' pages carry neither rating nor genre. A member
// may give Stremio apps links, and has one. Listings wait for every rating
// and every description they look up.
type stremioCollectionSetup struct {
	testServer
	member accounts.User
	// addon is the address of the addon's routes, before the link;
	// metaURL that of the fake metadata addon.
	addon, link, metaURL string
	genres               accounts.ID
}

func newStremioCollectionSetup(t *testing.T) *stremioCollectionSetup {
	t.Helper()
	return newStremioCollectionSetupOf(t, false)
}

func newStremioCollectionSetupOf(t *testing.T, unnamed bool) *stremioCollectionSetup {
	t.Helper()
	s := &stremioCollectionSetup{testServer: newTestServer(t, 10)}
	s.waitForEveryLookup()
	s.waitForWholeListings()
	movies := map[string][]stremio.Meta{
		"tide":  {{ID: "tt3000001", Type: "movie", Name: "Tide Reel 1"}, {ID: "tt3000002", Type: "movie", Name: "Tide Reel 2"}},
		"kite":  {{ID: "tt3000003", Type: "movie", Name: "Kite Reel 1", Background: "https://img.example/kite1.jpg"}},
		"dark":  {{ID: "tt3000005", Type: "movie", Name: "Dark Reel 1"}},
		"home1": {{ID: "tt3000006", Type: "movie", Name: "Home Reel 1"}},
		"home2": {{ID: "tt3000007", Type: "movie", Name: "Home Reel 2"}},
	}
	for i := range 13 {
		movies["home2"] = append(movies["home2"], stremio.Meta{ID: fmt.Sprintf("tt31000%02d", i+1), Type: "movie", Name: fmt.Sprintf("Home Extra %d", i+1)})
	}
	shows := []stremio.Meta{{ID: "tt3000004", Type: "series", Name: "Kite Show 1"}}
	var metadata *httptest.Server
	grouping := func(id, name, description string, sources ...stremio.CollectionSource) stremio.Meta {
		return stremio.Meta{ID: id, Type: "collection", Name: name, Description: description, Poster: metadata.URL + "/posters/" + id + ".jpg",
			Collection: &stremio.Collection{Sources: sources}}
	}
	collections := func() []stremio.Meta {
		animation := grouping("col:anim", "Animation", "Drawn and modelled.", stremio.CollectionSource{Type: "movie", CatalogID: "kite"})
		animation.PosterShape = stremio.ShapeLandscape
		animation.Collection.Items = []stremio.Meta{{ID: "col:anim:shows", Type: "collection", Name: "Shows"}}
		return []stremio.Meta{
			grouping("col:drama", "Drama", "Stories told straight.", stremio.CollectionSource{Type: "movie", CatalogID: "tide"}),
			animation,
			grouping("col:dark", "Thriller", "Kept for later.", stremio.CollectionSource{Type: "movie", CatalogID: "dark"}),
			grouping("col:home1", "Family", "", stremio.CollectionSource{Type: "movie", CatalogID: "home1"}),
			grouping("col:home2", "Family", "", stremio.CollectionSource{Type: "movie", CatalogID: "home2"}),
			grouping("col:anim:shows", "Shows", "", stremio.CollectionSource{Type: "series", CatalogID: "kiteshows"}),
			grouping("col:blank", "  ", "", stremio.CollectionSource{Type: "movie", CatalogID: "home1"}),
		}
	}
	metadata = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.EscapedPath()
		answer := func(key string, value any) { _ = json.NewEncoder(w).Encode(map[string]any{key: value}) }
		switch {
		case path == "/manifest.json":
			catalogs := []stremio.Catalog{
				{Type: "collection", ID: "genres", Name: "Genres", Extra: []stremio.Extra{{Name: "genre", Options: []string{"None"}, IsRequired: true}}},
				{Type: "movie", ID: "tide", Name: "Tide", Extra: []stremio.Extra{{Name: "search"}, {Name: "skip"}}},
				{Type: "series", ID: "kiteshows", Name: "Kite Shows"},
			}
			for _, id := range []string{"kite", "dark", "home1", "home2"} {
				catalogs = append(catalogs, stremio.Catalog{Type: "movie", ID: id, Name: id})
			}
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "genres", Name: "Genres", Version: "1", Types: []string{"movie", "series", "collection"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}}, Catalogs: catalogs})
		case strings.HasPrefix(path, "/catalog/collection/genres"):
			var entries []stremio.Meta
			listed := collections()[:5]
			if unnamed {
				listed = append(listed, collections()[6])
			}
			for _, entry := range listed {
				entry.Collection = &stremio.Collection{}
				entries = append(entries, entry)
			}
			answer("metas", entries)
		case strings.HasPrefix(path, "/catalog/movie/"):
			catalog, extra, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(path, "/catalog/movie/"), ".json"), "/")
			values, _ := url.ParseQuery(extra)
			found := []stremio.Meta{}
			for _, meta := range movies[catalog] {
				if strings.Contains(meta.Name, values.Get("search")) && values.Get("skip") == "" {
					found = append(found, meta)
				}
			}
			answer("metas", found)
		case strings.HasPrefix(path, "/catalog/series/kiteshows"):
			answer("metas", shows)
		case strings.HasPrefix(path, "/meta/collection/"):
			id, _ := url.PathUnescape(strings.TrimSuffix(strings.TrimPrefix(path, "/meta/collection/"), ".json"))
			if at := slices.IndexFunc(collections(), func(m stremio.Meta) bool { return m.ID == id }); at >= 0 {
				described := collections()[at]
				if id == "col:drama" {
					described.Background, described.Logo = metadata.URL+"/backgrounds/drama.jpg", metadata.URL+"/logos/drama.png"
				}
				answer("meta", described)
				return
			}
			http.NotFound(w, r)
		case strings.HasPrefix(path, "/meta/movie/"):
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/meta/movie/"), ".json")
			for _, list := range movies {
				for _, meta := range list {
					if meta.ID != id {
						continue
					}
					switch id {
					case "tt3000002":
					case "tt3000005":
						meta.Extras, meta.Genres = &stremio.Extras{Certification: "R"}, []string{"Horror"}
					default:
						meta.Extras = &stremio.Extras{Certification: "PG"}
					}
					answer("meta", meta)
					return
				}
			}
			http.NotFound(w, r)
		case strings.HasPrefix(path, "/meta/series/tt3000004"):
			show := shows[0]
			show.Extras, show.Genres = &stremio.Extras{Certification: "TV-MA"}, []string{"Horror"}
			show.Videos = []stremio.Video{{ID: "tt3000004:1:1", Title: "First", Season: 1, Episode: 1, Released: "2015-03-01T00:00:00.000Z"}}
			answer("meta", show)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(metadata.Close)
	s.serve(t, metadata.URL)
	return s
}

// serve installs the metadata addon at address, whose catalog genres of
// collections is the server's one library, makes the member and their
// link, and serves the addon's routes.
func (s *stremioCollectionSetup) serve(t *testing.T, address string) {
	t.Helper()
	s.metaURL = address
	addon, err := s.addons.Install(t.Context(), addons.Shared(), address+"/manifest.json", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.addons.SetLibraries(t.Context(), addons.Shared(), []addons.LibraryChoice{
		{AddonID: addon.ID, CatalogType: "collection", CatalogID: "genres"},
	}); err != nil {
		t.Fatal(err)
	}
	s.setting(t, func(settings *accounts.Settings) { settings.StremioAddon = true })
	s.member, s.link = s.linked(t, "member", nil)
	mux := http.NewServeMux()
	mux.Handle("/stremio/", s.handler.StremioAddon())
	mux.Handle("/", s.handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s.addon = server.URL + "/stremio/"
	catalogs, err := s.library.AppCatalogs(t.Context(), s.member)
	if err != nil || len(catalogs) != 1 {
		t.Fatalf("the member's catalogs: %+v %v", catalogs, err)
	}
	s.genres = catalogs[0].ID
}

// linked makes a user who may use the addon, changed by change when set,
// and their link.
func (s *stremioCollectionSetup) linked(t *testing.T, name string, change func(*accounts.UserChanges)) (accounts.User, string) {
	t.Helper()
	user := s.user(name, func(c *accounts.UserChanges) {
		c.StremioAddon = new(true)
		if change != nil {
			change(c)
		}
	})
	_, link, err := s.store.CreateAppLink(t.Context(), user.ID, accounts.AppLinkStremio, "Phone")
	if err != nil {
		t.Fatal(err)
	}
	return user, link
}

// fetch gets path under the addon of link, decoding a JSON answer into
// into when set, and returns its status and body.
func (s *stremioCollectionSetup) fetch(t *testing.T, link, path string, into any) (int, string) {
	t.Helper()
	response, body := getIPTV(t, s.addon+link+"/"+path, nil)
	if into != nil && response.StatusCode == http.StatusOK {
		if err := json.Unmarshal(body, into); err != nil {
			t.Fatalf("%s: %v: %s", path, err, body)
		}
	}
	return response.StatusCode, string(body)
}

// row lists the row of collections of link.
func (s *stremioCollectionSetup) row(t *testing.T, link string) []stremio.Meta {
	t.Helper()
	var page stremioCatalogPage
	if status, body := s.fetch(t, link, "catalog/collection/"+stremioCatalogPrefix+s.genres.String()+".json", &page); status != http.StatusOK ||
		strings.Contains(body, s.metaURL) {
		t.Fatalf("the row of collections: %d %s", status, body)
	}
	return page.Metas
}

// inRow is the first collection of row named name.
func inRow(t *testing.T, row []stremio.Meta, name string) stremio.Meta {
	t.Helper()
	at := slices.IndexFunc(row, func(m stremio.Meta) bool { return m.Name == name })
	if at < 0 {
		t.Fatalf("no %s in the row: %+v", name, row)
	}
	return row[at]
}

// catalogLines describes the catalogs of the manifest of link, one line
// each: type, identifier, name, extras (required ones marked !, their
// options after =), and whether Nuvio TV's home screen leaves it off.
func (s *stremioCollectionSetup) catalogLines(t *testing.T, link string) (stremio.Manifest, []string) {
	t.Helper()
	var manifest stremio.Manifest
	if status, body := s.fetch(t, link, "manifest.json", &manifest); status != http.StatusOK || strings.Contains(body, s.metaURL) {
		t.Fatalf("the manifest: %d %s", status, body)
	}
	var lines []string
	for _, c := range manifest.Catalogs {
		line := c.Type + " " + c.ID + " " + c.Name
		for _, e := range c.Extra {
			line += " " + e.Name
			if e.IsRequired {
				line += "!"
			}
			if len(e.Options) > 0 {
				line += "=" + strings.Join(e.Options, "|")
			}
		}
		if c.ShowInHome != nil && !*c.ShowInHome {
			line += " off-home"
		}
		lines = append(lines, line)
	}
	return manifest, lines
}

// nuvioFolders describes the folders of the collections link imports into
// Nuvio, one line each: title, tile shape, then each source's type and
// genre. Every source names the manifest's addon and the library's
// catalog, as its catalog source does.
func (s *stremioCollectionSetup) nuvioFolders(t *testing.T, link string) []string {
	t.Helper()
	var manifest stremio.Manifest
	s.fetch(t, link, "manifest.json", &manifest)
	var imported []nuvioCollection
	status, body := s.fetch(t, link, "nuvio-collections.json", &imported)
	if status != http.StatusOK || len(imported) != 1 || imported[0].ID != s.genres.String() || imported[0].Title != "Genres" ||
		strings.Contains(body, s.metaURL) {
		t.Fatalf("the collections for Nuvio: %d %s", status, body)
	}
	genres := stremioCatalogPrefix + s.genres.String()
	var folders []string
	for _, folder := range imported[0].Folders {
		line := folder.Title + " " + folder.TileShape
		for i, source := range folder.Sources {
			if source.Provider != "addon" || source.AddonID != manifest.ID || source.CatalogID != genres || folder.CatalogSources[i] != source.nuvioCatalogSource {
				t.Errorf("a source of %s: %+v", folder.Title, source)
			}
			line += " | " + source.Type + " " + source.Genre
		}
		if !strings.HasPrefix(folder.CoverImageURL, strings.TrimSuffix(s.addon, "/stremio/")+"/Items/") {
			t.Errorf("the cover of %s: %q", folder.Title, folder.CoverImageURL)
		}
		folders = append(folders, line)
	}
	return folders
}

// titles lists the identifiers of a page of a catalog of the library, of
// kind, with the collection genre chosen.
func (s *stremioCollectionSetup) titles(t *testing.T, link, kind, genre string) string {
	t.Helper()
	var page stremioCatalogPage
	status, body := s.fetch(t, link, "catalog/"+kind+"/"+stremioCatalogPrefix+s.genres.String()+"/genre="+url.PathEscape(genre)+".json", &page)
	if status != http.StatusOK || strings.Contains(body, s.metaURL) {
		t.Fatalf("the %s of %s: %d %s", kind, genre, status, body)
	}
	for _, meta := range page.Metas {
		if meta.Type != kind {
			t.Errorf("a title of the %s of %s: %+v", kind, genre, meta)
		}
	}
	return strings.Join(metaIDs(page.Metas), " ")
}

// describedCollection is a collection's description as the addon gives
// it, with its links.
type describedCollection struct {
	Meta struct {
		ID, Type, Name, Poster, Background, Logo, Description, ReleaseInfo string
		Links                                                              []stremioLink
	}
}

// links describes the links of a collection's description, one line each:
// category, name and address.
func links(described describedCollection) []string {
	var lines []string
	for _, link := range described.Meta.Links {
		lines = append(lines, link.Category+" "+link.Name+" "+link.URL)
	}
	return lines
}

// stremioComponentOf escapes s as encodeURIComponent does, as Stremio's
// links escape their parts: as a query escapes it, but spaces as %20, and
// !'()* as they are.
func stremioComponentOf(s string) string {
	return strings.NewReplacer("+", "%20", "%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*").Replace(url.QueryEscape(s))
}

// The manifest declares the library of collections as a row of
// collections Stremio apps show on their board and Nuvio TV leaves off its
// home screen, then a catalog of movies and one of series that require a
// collection's name, of those whose catalogs list such titles, the one
// within another named after it, a repeated name numbered; then the search
// across the libraries, which requires a search. The addon describes
// collections, and streams none.
func TestStremioAddonDeclaresCollections(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	manifest, catalogs := s.catalogLines(t, s.link)
	genres := stremioCatalogPrefix + s.genres.String()
	want := []string{
		"collection " + genres + " Genres skip off-home",
		"movie " + genres + " Genres genre!=Drama|Animation|Thriller|Family|Family (2) skip off-home",
		"series " + genres + " Genres genre!=Animation|Animation › Shows skip off-home",
		"movie " + stremioSearch + " " + manifest.Name + " search! skip",
		"series " + stremioSearch + " " + manifest.Name + " search! skip",
	}
	if !slices.Equal(catalogs, want) {
		t.Errorf("the catalogs:\n%s\nwant\n%s", strings.Join(catalogs, "\n"), strings.Join(want, "\n"))
	}
	resource := func(name string) []string {
		for _, r := range manifest.Resources {
			if r.Name == name {
				return r.Types
			}
		}
		return nil
	}
	if !slices.Contains(manifest.Types, "collection") || !slices.Contains(resource("meta"), "collection") || slices.Contains(resource("stream"), "collection") {
		t.Errorf("the types: %v, described %v, streamed %v", manifest.Types, resource("meta"), resource("stream"))
	}
}

// The manifest waits for the library's collections and their descriptions
// as a whole Jellyfin listing waits for addons: with a metadata addon that
// never describes them, or never lists them, it still answers in time,
// with the row of collections and no catalog to choose them in, and a
// collection's page answers in time with no title.
func TestStremioAddonManifestBoundsCollectionDescriptions(t *testing.T) {
	t.Parallel()
	for _, silent := range []string{"/meta/collection/", "/catalog/collection/"} {
		s := &stremioCollectionSetup{testServer: newTestServer(t, 10)}
		stop := make(chan struct{})
		metadata := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.EscapedPath()
			switch {
			case strings.HasPrefix(path, silent) || strings.HasPrefix(path, "/meta/collection/"):
				select {
				case <-r.Context().Done():
				case <-stop:
				}
			case path == "/manifest.json":
				_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "genres", Name: "Genres", Version: "1", Types: []string{"movie", "collection"},
					Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}},
					Catalogs:  []stremio.Catalog{{Type: "collection", ID: "genres", Name: "Genres"}, {Type: "movie", ID: "tide", Name: "Tide"}}})
			case strings.HasPrefix(path, "/catalog/collection/genres"):
				_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{
					{ID: "col:drama", Type: "collection", Name: "Drama", Poster: "https://img.example/drama.jpg", Collection: &stremio.Collection{}},
					{ID: "col:anim", Type: "collection", Name: "Animation", Poster: "https://img.example/anim.jpg", Collection: &stremio.Collection{}}}})
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(metadata.Close)
		t.Cleanup(func() { close(stop) })
		s.serve(t, metadata.URL)
		start := time.Now()
		_, catalogs := s.catalogLines(t, s.link)
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("the manifest with %s silent took %v", silent, took)
		}
		genres := stremioCatalogPrefix + s.genres.String()
		if want := []string{"collection " + genres + " Genres skip off-home"}; !slices.Equal(catalogs[:min(len(catalogs), 1)], want) ||
			slices.ContainsFunc(catalogs, func(line string) bool { return strings.Contains(line, "genre!") }) {
			t.Errorf("the catalogs with %s silent: %v", silent, catalogs)
		}
		start = time.Now()
		status, body := s.fetch(t, s.link, "catalog/movie/"+genres+"/genre=Drama.json", nil)
		if took := time.Since(start); status != http.StatusOK || strings.TrimSpace(body) != `{"metas":[]}` || took > 10*time.Second {
			t.Errorf("Drama's movies with %s silent: %d %s in %v", silent, status, body, took)
		}
	}
}

// The row of collections lists the library's collections as Jellyfin
// apps list them, with their names, descriptions, Polyfin's images and the
// shapes the addon gives. A collection's page has Polyfin's images, its
// background and logo from its description else the background of its
// first title, its own description, and tells among its facts how many
// titles of each type it holds; it links
// to its titles of each type, then to all of them in Stremio's Discover,
// with the collection chosen by the name the manifest gives it, then to
// the collections within it, which are described as well; a collection
// streams nothing.
func TestStremioAddonDescribesCollections(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	row := s.row(t, s.link)
	var names []string
	for _, meta := range row {
		names = append(names, meta.Name)
	}
	images := strings.TrimSuffix(s.addon, "/stremio/") + "/Items/"
	animation, drama := inRow(t, row, "Animation"), inRow(t, row, "Drama")
	if !slices.Equal(names, []string{"Drama", "Animation", "Thriller", "Family", "Family"}) || animation.Type != "collection" ||
		!strings.HasPrefix(animation.ID, stremioPrefix) || animation.Description != "Drawn and modelled." || animation.PosterShape != stremio.ShapeLandscape ||
		!strings.HasPrefix(animation.Poster, images) || drama.PosterShape != "" {
		t.Fatalf("the row of collections: %+v", row)
	}
	described := func(id string) describedCollection {
		t.Helper()
		var d describedCollection
		if status, body := s.fetch(t, s.link, "meta/collection/"+id+".json", &d); status != http.StatusOK || strings.Contains(body, s.metaURL) {
			t.Fatalf("the description of %s: %d %s", id, status, body)
		}
		return d
	}
	manifest := stremioComponentOf(s.addon + s.link + "/manifest.json")
	discover := func(kind, genre string) string {
		return "stremio:///discover/" + manifest + "/" + kind + "/" + stremioCatalogPrefix + s.genres.String() + "?genre=" + stremioComponentOf(genre)
	}
	page := described(animation.ID)
	var shows string
	for _, link := range page.Meta.Links {
		if link.Name == "Shows" {
			shows, _ = url.PathUnescape(strings.TrimPrefix(link.URL, "stremio:///detail/collection/"))
		}
	}
	if want := []string{"Movies Kite Reel 1 stremio:///detail/movie/tt3000003", "Series Kite Show 1 stremio:///detail/series/tt3000004",
		"Browse Movies (1) " + discover("movie", "Animation"), "Browse Series (1) " + discover("series", "Animation"),
		"Collections Shows stremio:///detail/collection/" + stremioComponentOf(shows)}; !slices.Equal(links(page), want) ||
		!strings.HasPrefix(shows, stremioPrefix) {
		t.Errorf("Animation's links:\n%s\nwant\n%s", strings.Join(links(page), "\n"), strings.Join(want, "\n"))
	}
	if page.Meta.Name != "Animation" || page.Meta.Poster != animation.Poster || page.Meta.Description != "Drawn and modelled." ||
		page.Meta.ReleaseInfo != "1 movie · 1 series" || !strings.HasPrefix(page.Meta.Background, images) ||
		strings.HasPrefix(page.Meta.Background, images+strings.TrimPrefix(animation.ID, stremioPrefix)) || page.Meta.Logo != "" {
		t.Errorf("Animation's page, its background its movie's: %+v", page.Meta)
	}
	page = described(drama.ID)
	if want := []string{"Movies Tide Reel 1 stremio:///detail/movie/tt3000001", "Movies Tide Reel 2 stremio:///detail/movie/tt3000002",
		"Browse Movies (2) " + discover("movie", "Drama")}; !slices.Equal(links(page), want) {
		t.Errorf("Drama's links:\n%s\nwant\n%s", strings.Join(links(page), "\n"), strings.Join(want, "\n"))
	}
	own := images + strings.TrimPrefix(drama.ID, stremioPrefix) + "/Images/"
	if page.Meta.Description != "Stories told straight." || page.Meta.ReleaseInfo != "2 movies" ||
		!strings.HasPrefix(page.Meta.Background, own+"Backdrop") || !strings.HasPrefix(page.Meta.Logo, own+"Logo") {
		t.Errorf("Drama's page, its background and logo its own: %+v", page.Meta)
	}
	if page = described(shows); page.Meta.Name != "Shows" || !slices.Equal(links(page), []string{
		"Series Kite Show 1 stremio:///detail/series/tt3000004", "Browse Series (1) " + discover("series", "Animation › Shows")}) {
		t.Errorf("the description of the collection within: %+v", page.Meta)
	}
	// The second Family is chosen by its numbered name; its page links to
	// its first 12 movies and counts all 14.
	want := []string{"Movies Home Reel 2 stremio:///detail/movie/tt3000007"}
	for i := range 11 {
		want = append(want, fmt.Sprintf("Movies Home Extra %d stremio:///detail/movie/tt31000%02d", i+1, i+1))
	}
	want = append(want, "Browse Movies (14) "+discover("movie", "Family (2)"))
	if page = described(row[4].ID); !slices.Equal(links(page), want) || page.Meta.ReleaseInfo != "14 movies" {
		t.Errorf("the second Family's links:\n%s\nwant\n%s\n%q", strings.Join(links(page), "\n"), strings.Join(want, "\n"), page.Meta.ReleaseInfo)
	}
	var streams stremioStreamList
	if status, body := s.fetch(t, s.link, "stream/collection/"+animation.ID+".json", &streams); status != http.StatusOK || len(streams.Streams) != 0 {
		t.Errorf("a collection's streams: %d %s", status, body)
	}
	if status, _ := s.fetch(t, s.link, "meta/collection/"+stremioPrefix+s.genres.String()+".json", nil); status != http.StatusNotFound {
		t.Errorf("a library described as a collection: %d", status)
	}
}

// A collection's page, the counts of its titles and its links to them and
// to the collections within it, are told, named and filed in the language
// of the user who sees them, as their libraries are named: theirs when the
// server has a translator of it, else the server's; the addon's
// description too. The names of collections and titles stay as they are,
// and the links' addresses, but for the token of the link, are the same
// for everyone.
func TestStremioAddonNamesCollectionLinksInTheUsersLanguage(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	for _, language := range []string{"fr", "en"} {
		translator, err := s.addons.Install(t.Context(), addons.Shared(), catalogAddon(t), false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.addons.SetLanguage(t.Context(), addons.Shared(), translator.ID, language); err != nil {
			t.Fatal(err)
		}
	}
	_, french := s.linked(t, "french", func(c *accounts.UserChanges) { c.MetadataLanguage = new("fr") })
	_, english := s.linked(t, "english", func(c *accounts.UserChanges) { c.MetadataLanguage = new("en") })
	animation := inRow(t, s.row(t, s.link), "Animation")
	described := func(link string) describedCollection {
		t.Helper()
		var d describedCollection
		if status, body := s.fetch(t, link, "meta/collection/"+animation.ID+".json", &d); status != http.StatusOK || d.Meta.Name != "Animation" {
			t.Fatalf("Animation's description: %d %s", status, body)
		}
		return d
	}
	addresses := described(s.link).Meta.Links
	// labels lists the category and name of each link link gets, then the
	// counts the page tells among its facts, and its description, which it
	// keeps as it is.
	labels := func(link string) []string {
		t.Helper()
		page := described(link).Meta
		var lines []string
		for i, l := range page.Links {
			lines = append(lines, l.Category+" "+l.Name)
			if len(page.Links) != len(addresses) || strings.ReplaceAll(l.URL, link, s.link) != addresses[i].URL {
				t.Errorf("a link's address: %+v, the member's %+v", l, addresses)
			}
		}
		return append(lines, page.ReleaseInfo, page.Description)
	}
	inEnglish := []string{"Movies Kite Reel 1", "Series Kite Show 1", "Browse Movies (1)", "Browse Series (1)", "Collections Shows",
		"1 movie · 1 series", "Drawn and modelled."}
	inFrench := []string{"Films Kite Reel 1", "Séries Kite Show 1", "Parcourir Films (1)", "Parcourir Séries (1)", "Collections Shows",
		"1 film · 1 série", "Drawn and modelled."}
	expect := func(who, link string, want []string, description string) {
		t.Helper()
		if got := labels(link); !slices.Equal(got, want) {
			t.Errorf("%s's links: %q, want %q", who, got, want)
		}
		if manifest, _ := s.catalogLines(t, link); manifest.Description != description {
			t.Errorf("%s's addon: %q, want %q", who, manifest.Description, description)
		}
	}
	expect("the member", s.link, inEnglish, "The movies, series, recordings and Live TV channels member has on Polyfin, played from Polyfin.")
	expect("the French user", french, inFrench, "Les films, séries, enregistrements et chaînes de TV en direct de french sur Polyfin, lus depuis Polyfin.")
	expect("the English user", english, inEnglish, "The movies, series, recordings and Live TV channels english has on Polyfin, played from Polyfin.")
	// The server's language is the member's, who chose none.
	s.setting(t, func(settings *accounts.Settings) { settings.Language = "fr" })
	expect("the member", s.link, inFrench, "Les films, séries, enregistrements et chaînes de TV en direct de member sur Polyfin, lus depuis Polyfin.")
	expect("the English user", english, inEnglish, "The movies, series, recordings and Live TV channels english has on Polyfin, played from Polyfin.")
}

// A catalog of a library of collections, with a collection chosen, lists
// the collection's titles of its type, those of the collections within it
// included, named as the addon names titles; a collection within another
// lists its own, and each of two collections of one name its own.
func TestStremioAddonListsACollectionsTitles(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	for _, tc := range []struct{ kind, genre, want string }{
		{"movie", "Drama", "tt3000001 tt3000002"},
		{"movie", "Animation", "tt3000003"},
		{"series", "Animation", "tt3000004"},
		{"series", "Animation › Shows", "tt3000004"},
		{"movie", "Family", "tt3000006"},
		{"movie", "Family (2)", "tt3000007 tt3100001 tt3100002 tt3100003 tt3100004 tt3100005 tt3100006 tt3100007 tt3100008 tt3100009 tt3100010 tt3100011 tt3100012 tt3100013"},
		{"series", "Drama", ""},
		{"movie", "Comedy", ""},
	} {
		if got := s.titles(t, s.link, tc.kind, tc.genre); got != tc.want {
			t.Errorf("the %s of %s: %s, want %s", tc.kind, tc.genre, got, tc.want)
		}
	}
	genres := stremioCatalogPrefix + s.genres.String()
	var page stremioCatalogPage
	if status, _ := s.fetch(t, s.link, "catalog/movie/"+genres+"/genre=Drama&skip=2.json", &page); status != http.StatusOK || len(page.Metas) != 0 {
		t.Errorf("Drama's movies past their end: %d %v", status, metaIDs(page.Metas))
	}
	if status, _ := s.fetch(t, s.link, "catalog/movie/"+genres+".json", &page); status != http.StatusOK || len(page.Metas) != 0 {
		t.Errorf("the movies of the library without a collection: %d %v", status, metaIDs(page.Metas))
	}
}

// Nuvio apps import the library of collections as a collection whose
// folders are its collections, with Polyfin's images and their tiles'
// shapes as Nuvio TV reads them, each showing the addon's catalogs of its
// titles of each type, then those of the collections within it, the
// addon named by its manifest's identifier. A collection without a name
// has no folder: Nuvio Mobile refuses a whole import for one.
func TestStremioAddonServesCollectionsForNuvio(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetupOf(t, true)
	want := []string{"Drama POSTER | movie Drama", "Animation LANDSCAPE | movie Animation | series Animation | series Animation › Shows",
		"Thriller POSTER | movie Thriller", "Family POSTER | movie Family", "Family POSTER | movie Family (2)"}
	for _, link := range []string{s.link, s.link + "/nuvio"} {
		if folders := s.nuvioFolders(t, link); !slices.Equal(folders, want) {
			t.Errorf("the folders at %s:\n%s\nwant\n%s", link, strings.Join(folders, "\n"), strings.Join(want, "\n"))
		}
	}
}

// Nuvio apps, which show a row of collections but cannot open its
// collections, get none: at the addon's address for them, and at its own
// address when they name themselves. They get the same addon otherwise,
// by the same identifier, with the catalogs that choose a collection,
// whose titles they list. A Nuvio app that kept a manifest with the row
// lists nothing in it. Stremio apps keep the row.
func TestStremioAddonLeavesTheRowOfCollectionsToStremioApps(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	genres := stremioCatalogPrefix + s.genres.String()
	declares := func(manifest stremio.Manifest) bool {
		meta := slices.IndexFunc(manifest.Resources, func(r stremio.Resource) bool { return r.Name == "meta" })
		return slices.Contains(manifest.Types, "collection") || meta >= 0 && slices.Contains(manifest.Resources[meta].Types, "collection")
	}
	stremioManifest, catalogs := s.catalogLines(t, s.link)
	if catalogs[0] != "collection "+genres+" Genres skip off-home" || !declares(stremioManifest) {
		t.Fatalf("the addon for Stremio apps: %v %+v", catalogs, stremioManifest.Resources)
	}
	nuvioManifest, nuvio := s.catalogLines(t, s.link+"/nuvio")
	if !slices.Equal(nuvio, catalogs[1:]) || nuvioManifest.ID != stremioManifest.ID || declares(nuvioManifest) {
		t.Errorf("the addon for Nuvio apps: %v %+v %s", nuvio, nuvioManifest.Resources, nuvioManifest.ID)
	}
	var named stremio.Manifest
	response, body := getIPTV(t, s.addon+s.link+"/manifest.json", http.Header{"User-Agent": {"Nuvio/0.9.1"}})
	if err := json.Unmarshal(body, &named); err != nil || response.StatusCode != http.StatusOK || len(named.Catalogs) != len(nuvio) || declares(named) {
		t.Errorf("the addon for a Nuvio app naming itself: %d %s", response.StatusCode, body)
	}
	if status, body := s.fetch(t, s.link+"/nuvio", "catalog/collection/"+genres+".json", nil); status != http.StatusOK || strings.TrimSpace(body) != `{"metas":[]}` {
		t.Errorf("the row for a Nuvio app that kept it: %d %s", status, body)
	}
	if got := s.titles(t, s.link+"/nuvio", "series", "Animation"); got != "tt3000004" {
		t.Errorf("Animation's series for Nuvio apps: %s", got)
	}
}

// Parental control and blocked genres leave out of the row, the genres,
// Nuvio's folders and the descriptions the collections none of whose
// titles the user may see, a collection within another included, and the
// type of titles a collection holds only in one of them; their pages list
// nothing.
func TestStremioAddonLeavesOutHiddenCollections(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	thriller := inRow(t, s.row(t, s.link), "Thriller")
	genres := stremioCatalogPrefix + s.genres.String()
	for _, restricted := range []struct {
		name   string
		change func(*accounts.UserChanges)
	}{
		{"child", func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{MaxRating: new(13)} }},
		{"calm", func(c *accounts.UserChanges) { c.BlockedGenres = &[]string{"Horror"} }},
	} {
		_, link := s.linked(t, restricted.name, restricted.change)
		var names []string
		row := s.row(t, link)
		for _, meta := range row {
			names = append(names, meta.Name)
		}
		if !slices.Equal(names, []string{"Drama", "Animation", "Family", "Family"}) {
			t.Errorf("%s's row: %v", restricted.name, names)
		}
		manifest, catalogs := s.catalogLines(t, link)
		if want := []string{"collection " + genres + " Genres skip off-home",
			"movie " + genres + " Genres genre!=Drama|Animation|Family|Family (2) skip off-home",
			"movie " + stremioSearch + " " + manifest.Name + " search! skip", "series " + stremioSearch + " " + manifest.Name + " search! skip",
		}; !slices.Equal(catalogs, want) {
			t.Errorf("%s's catalogs:\n%s\nwant\n%s", restricted.name, strings.Join(catalogs, "\n"), strings.Join(want, "\n"))
		}
		if folders, want := s.nuvioFolders(t, link), []string{"Drama POSTER | movie Drama", "Animation LANDSCAPE | movie Animation",
			"Family POSTER | movie Family", "Family POSTER | movie Family (2)"}; !slices.Equal(folders, want) {
			t.Errorf("%s's folders:\n%s\nwant\n%s", restricted.name, strings.Join(folders, "\n"), strings.Join(want, "\n"))
		}
		if status, body := s.fetch(t, link, "meta/collection/"+thriller.ID+".json", nil); status != http.StatusNotFound {
			t.Errorf("Thriller's description for %s: %d %s", restricted.name, status, body)
		}
		var described describedCollection
		s.fetch(t, link, "meta/collection/"+inRow(t, row, "Animation").ID+".json", &described)
		if got := links(described); len(got) != 2 || !strings.HasPrefix(got[0], "Movies Kite Reel 1 ") || !strings.HasPrefix(got[1], "Browse Movies (1) ") ||
			described.Meta.ReleaseInfo != "1 movie" {
			t.Errorf("Animation's links for %s: %v, %q", restricted.name, got, described.Meta.ReleaseInfo)
		}
		for _, page := range [][2]string{{"movie", "Thriller"}, {"series", "Animation › Shows"}, {"series", "Animation"}} {
			if got := s.titles(t, link, page[0], page[1]); got != "" {
				t.Errorf("the %s of %s for %s: %s", page[0], page[1], restricted.name, got)
			}
		}
		if got := s.titles(t, link, "movie", "Animation"); got != "tt3000003" {
			t.Errorf("Animation's movies for %s: %s", restricted.name, got)
		}
	}
}

// The search across the libraries finds the movies of an addon's catalog
// as Jellyfin apps' search of movies finds them, named as the addon names
// titles, none of another type, none parental control hides, and none
// past its first page.
func TestStremioAddonSearchesTheLibraries(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	search := func(kind, term, skip string) string {
		t.Helper()
		var page stremioCatalogPage
		status, body := s.fetch(t, s.link, "catalog/"+kind+"/"+stremioSearch+"/search="+url.PathEscape(term)+skip+".json", &page)
		if status != http.StatusOK || strings.Contains(body, s.metaURL) {
			t.Fatalf("a search of %s for %q: %d %s", kind, term, status, body)
		}
		ids := metaIDs(page.Metas)
		slices.Sort(ids)
		return strings.Join(ids, " ")
	}
	if got := search("movie", "Tide", ""); got != "tt3000001 tt3000002" {
		t.Errorf("the movies found: %s", got)
	}
	if got := search("series", "Tide", ""); got != "" {
		t.Errorf("the series found: %s", got)
	}
	for _, skip := range []string{"&skip=100", "&skip=9223372036854775807"} {
		if got := search("movie", "Tide", skip); got != "" {
			t.Errorf("the movies found from %s: %s", skip, got)
		}
	}
	s.limit(t, s.member, func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{BlockUnrated: []string{"Movie"}} })
	if got := search("movie", "Tide", ""); got != "tt3000001" {
		t.Errorf("the movies found under parental control: %s", got)
	}
}

// A user who does not use the server's addons gets none of its
// collections, nor its search: no catalog, no collection, nothing to
// import, nothing found.
func TestStremioAddonKeepsCollectionsToTheirUsers(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	animation := inRow(t, s.row(t, s.link), "Animation")
	_, link := s.linked(t, "loner", func(c *accounts.UserChanges) { c.UseSharedAddons = new(false) })
	genres := stremioCatalogPrefix + s.genres.String()
	var manifest stremio.Manifest
	if status, _ := s.fetch(t, link, "manifest.json", &manifest); status != http.StatusOK || len(manifest.Catalogs) != 0 || slices.Contains(manifest.Types, "collection") {
		t.Errorf("the manifest without the server's addons: %d %+v", status, manifest)
	}
	for _, path := range []string{"catalog/collection/" + genres + ".json", "catalog/movie/" + genres + "/genre=Drama.json",
		"meta/collection/" + animation.ID + ".json"} {
		if status, body := s.fetch(t, link, path, nil); status != http.StatusNotFound {
			t.Errorf("%s without the server's addons: %d %s", path, status, body)
		}
	}
	if status, body := s.fetch(t, link, "nuvio-collections.json", nil); status != http.StatusOK || strings.TrimSpace(body) != "[]" {
		t.Errorf("the collections for Nuvio without the server's addons: %d %s", status, body)
	}
	var page stremioCatalogPage
	if status, _ := s.fetch(t, link, "catalog/movie/"+stremioSearch+"/search=Tide.json", &page); status != http.StatusOK || len(page.Metas) != 0 {
		t.Errorf("a search without the server's addons: %d %v", status, metaIDs(page.Metas))
	}
}

// newStremioPagesSetup is a server whose one library is a metadata
// addon's collection catalog, Genres, of six collections, each of its own
// catalogs, returned by name as the row lists them:
//   - Paramount+, of the catalog of movies plus, of one movie;
//   - Action & Adventure, of the catalog of series action, of one series;
//   - Broken, of the catalog of movies broken, which fails;
//   - Mixed, of a catalog of the type anime, of 2 movies and 3 series;
//   - Big, of the catalog of movies big, of 600 movies, 100 a page;
//   - Rated, of the catalog of movies pg, of one movie rated PG, and of
//     the catalog of series tvma, of one series rated TV-MA.
//
// Listings wait for every rating and every description they look up.
func newStremioPagesSetup(t *testing.T) (*stremioCollectionSetup, map[string]stremio.Meta) {
	t.Helper()
	s := &stremioCollectionSetup{testServer: newTestServer(t, 10)}
	s.waitForEveryLookup()
	s.waitForWholeListings()
	title := func(id, kind, name string) stremio.Meta { return stremio.Meta{ID: id, Type: kind, Name: name} }
	catalogs := map[string][]stremio.Meta{
		"plus":   {title("tt4100001", "movie", "Plus Reel 1")},
		"action": {title("tt4100002", "series", "Action Show 1")},
		"mixed": {title("tt4200001", "movie", "Mixed Reel 1"), title("tt4200002", "series", "Mixed Show 1"), title("tt4200003", "movie", "Mixed Reel 2"),
			title("tt4200004", "series", "Mixed Show 2"), title("tt4200005", "series", "Mixed Show 3")},
		"pg":   {title("tt4400001", "movie", "Rated Reel 1")},
		"tvma": {title("tt4400002", "series", "Rated Show 1")},
	}
	for i := range 600 {
		catalogs["big"] = append(catalogs["big"], title(fmt.Sprintf("tt43%05d", i+1), "movie", fmt.Sprintf("Big Reel %d", i+1)))
	}
	grouping := func(id, name string, sources ...stremio.CollectionSource) stremio.Meta {
		return stremio.Meta{ID: id, Type: "collection", Name: name, Description: name + " described.", Collection: &stremio.Collection{Sources: sources}}
	}
	collections := []stremio.Meta{
		grouping("col:plus", "Paramount+", stremio.CollectionSource{Type: "movie", CatalogID: "plus"}),
		grouping("col:action", "Action & Adventure", stremio.CollectionSource{Type: "series", CatalogID: "action"}),
		grouping("col:broken", "Broken", stremio.CollectionSource{Type: "movie", CatalogID: "broken"}),
		grouping("col:mixed", "Mixed", stremio.CollectionSource{Type: "anime", CatalogID: "mixed"}),
		grouping("col:big", "Big", stremio.CollectionSource{Type: "movie", CatalogID: "big"}),
		grouping("col:rated", "Rated", stremio.CollectionSource{Type: "movie", CatalogID: "pg"}, stremio.CollectionSource{Type: "series", CatalogID: "tvma"}),
	}
	metadata := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimSuffix(r.URL.EscapedPath(), ".json")
		answer := func(key string, value any) { _ = json.NewEncoder(w).Encode(map[string]any{key: value}) }
		parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
		switch {
		case path == "/manifest":
			declared := []stremio.Catalog{{Type: "collection", ID: "genres", Name: "Genres", Extra: []stremio.Extra{{Name: "genre", Options: []string{"None"}, IsRequired: true}}},
				{Type: "movie", ID: "plus", Name: "Plus"}, {Type: "series", ID: "action", Name: "Action"}, {Type: "movie", ID: "broken", Name: "Broken"},
				{Type: "anime", ID: "mixed", Name: "Mixed"}, {Type: "movie", ID: "big", Name: "Big", Extra: []stremio.Extra{{Name: "skip"}}},
				{Type: "movie", ID: "pg", Name: "PG"}, {Type: "series", ID: "tvma", Name: "TV-MA"}}
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "genres", Name: "Genres", Version: "1", Types: []string{"movie", "series", "anime", "collection"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}}, Catalogs: declared})
		case len(parts) >= 3 && parts[0] == "catalog" && parts[1] == "collection":
			var entries []stremio.Meta
			for _, entry := range collections {
				entry.Collection = &stremio.Collection{}
				entries = append(entries, entry)
			}
			answer("metas", entries)
		case len(parts) >= 3 && parts[0] == "catalog" && parts[2] == "broken":
			http.Error(w, "unavailable", http.StatusInternalServerError)
		case len(parts) >= 3 && parts[0] == "catalog":
			skip := 0
			if len(parts) == 4 {
				values, _ := url.ParseQuery(parts[3])
				skip, _ = strconv.Atoi(values.Get("skip"))
			}
			list := catalogs[parts[2]]
			answer("metas", list[min(skip, len(list)):min(skip+100, len(list))])
		case len(parts) == 3 && parts[0] == "meta" && parts[1] == "collection":
			id, _ := url.PathUnescape(parts[2])
			if at := slices.IndexFunc(collections, func(m stremio.Meta) bool { return m.ID == id }); at >= 0 {
				answer("meta", collections[at])
				return
			}
			http.NotFound(w, r)
		case len(parts) == 3 && parts[0] == "meta":
			described := title(parts[2], parts[1], parts[2])
			described.Extras = &stremio.Extras{Certification: "PG"}
			if parts[2] == "tt4400002" {
				described.Extras.Certification = "TV-MA"
			}
			answer("meta", described)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(metadata.Close)
	s.serve(t, metadata.URL)
	named := map[string]stremio.Meta{}
	for _, meta := range s.row(t, s.link) {
		named[meta.Name] = meta
	}
	if len(named) != len(collections) {
		t.Fatalf("the row of collections: %+v", named)
	}
	return s, named
}

// page is the description of the collection meta as link gets it.
func (s *stremioCollectionSetup) page(t *testing.T, link string, meta stremio.Meta) describedCollection {
	t.Helper()
	var described describedCollection
	if status, body := s.fetch(t, link, "meta/collection/"+meta.ID+".json", &described); status != http.StatusOK || described.Meta.Name != meta.Name {
		t.Fatalf("the page of %s: %d %s", meta.Name, status, body)
	}
	return described
}

// A collection whose name a Nuvio app escapes in its address, as it
// escapes every byte but letters, digits and -_.~, lists its titles at
// the address for Nuvio apps as at the addon's own.
func TestStremioAddonChoosesEscapedCollectionsAtTheNuvioAddress(t *testing.T) {
	t.Parallel()
	s, _ := newStremioPagesSetup(t)
	genres := stremioCatalogPrefix + s.genres.String()
	for _, link := range []string{s.link, s.link + "/nuvio"} {
		for _, tc := range []struct{ kind, name, want string }{{"movie", "Paramount+", "tt4100001"}, {"series", "Action & Adventure", "tt4100002"}} {
			var page stremioCatalogPage
			status, body := s.fetch(t, link, "catalog/"+tc.kind+"/"+genres+"/genre="+stremioComponentOf(tc.name)+".json", &page)
			if got := strings.Join(metaIDs(page.Metas), " "); status != http.StatusOK || got != tc.want {
				t.Errorf("the %s of %s at %s: %d %s", tc.kind, tc.name, link, status, body)
			}
		}
	}
}

// A collection whose catalog fails keeps its page, with its name, its
// description and its link to Discover, without a count.
func TestStremioAddonCollectionPageOutlivesAFailingCatalog(t *testing.T) {
	t.Parallel()
	s, named := newStremioPagesSetup(t)
	page := s.page(t, s.link, named["Broken"])
	if got := links(page); len(got) != 1 || !strings.HasPrefix(got[0], "Browse Movies stremio:///discover/") || page.Meta.Description != "Broken described." ||
		page.Meta.ReleaseInfo != "" {
		t.Errorf("the page of a collection whose catalog fails: %v %+v", got, page.Meta)
	}
}

// A collection's page counts and links the titles of each type alone, of
// a catalog that lists both types, and counts 500 titles at most,
// followed by + when more follow.
func TestStremioAddonCountsEachTypesOwnTitles(t *testing.T) {
	t.Parallel()
	s, named := newStremioPagesSetup(t)
	page := s.page(t, s.link, named["Mixed"])
	var labels []string
	for _, link := range page.Meta.Links {
		address := link.URL
		if strings.HasPrefix(address, "stremio:///discover/") {
			address = "stremio:///discover/"
		}
		labels = append(labels, link.Category+" "+link.Name+" "+address)
	}
	if want := []string{"Movies Mixed Reel 1 stremio:///detail/movie/tt4200001", "Movies Mixed Reel 2 stremio:///detail/movie/tt4200003",
		"Series Mixed Show 1 stremio:///detail/series/tt4200002", "Series Mixed Show 2 stremio:///detail/series/tt4200004",
		"Series Mixed Show 3 stremio:///detail/series/tt4200005", "Browse Movies (2) stremio:///discover/", "Browse Series (3) stremio:///discover/",
	}; !slices.Equal(labels, want) || page.Meta.ReleaseInfo != "2 movies · 3 series" {
		t.Errorf("the page of a catalog of both types:\n%s\nwant\n%s\n%q", strings.Join(labels, "\n"), strings.Join(want, "\n"), page.Meta.ReleaseInfo)
	}
	page = s.page(t, s.link, named["Big"])
	if got := links(page); len(got) != 13 || !strings.HasPrefix(got[12], "Browse Movies (500+) ") || page.Meta.ReleaseInfo != "500+ movies" {
		t.Errorf("the page of 600 movies: %v %q", got, page.Meta.ReleaseInfo)
	}
}

// A type of a collection whose titles the user may see none of has no
// links on its page, and no count.
func TestStremioAddonCollectionPageLeavesOutAHiddenType(t *testing.T) {
	t.Parallel()
	s, named := newStremioPagesSetup(t)
	if page := s.page(t, s.link, named["Rated"]); page.Meta.ReleaseInfo != "1 movie · 1 series" || len(page.Meta.Links) != 4 {
		t.Errorf("Rated's page for the member: %v %q", links(page), page.Meta.ReleaseInfo)
	}
	_, child := s.linked(t, "child", func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{MaxRating: new(13)} })
	page := s.page(t, child, named["Rated"])
	if got := links(page); len(got) != 2 || !strings.HasPrefix(got[0], "Movies Rated Reel 1 ") || !strings.HasPrefix(got[1], "Browse Movies (1) ") ||
		page.Meta.ReleaseInfo != "1 movie" {
		t.Errorf("Rated's page for the child: %v %q", got, page.Meta.ReleaseInfo)
	}
}
