package jellyfin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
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
//   - Animation, its poster landscape, groups the catalog of movies Kite,
//     rated PG, and holds the collection Shows, which groups the catalog
//     of series Kite Shows, rated TV-MA, of the genre Horror.
//   - Thriller groups the catalog of movies Dark, rated R, of the genre
//     Horror.
//   - Family and another Family each group a catalog of one movie rated
//     PG, Home One and Home Two.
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
		"kite":  {{ID: "tt3000003", Type: "movie", Name: "Kite Reel 1"}},
		"dark":  {{ID: "tt3000005", Type: "movie", Name: "Dark Reel 1"}},
		"home1": {{ID: "tt3000006", Type: "movie", Name: "Home Reel 1"}},
		"home2": {{ID: "tt3000007", Type: "movie", Name: "Home Reel 2"}},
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
				answer("meta", collections()[at])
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
		ID, Type, Name, Poster, Description string
		Links                               []stremioLink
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
// shapes the addon gives. A collection's description links to its titles
// of each type in Stremio's Discover, with the collection chosen by the
// name the manifest gives it, and to the collections within it, which are
// described as well; a collection streams nothing.
func TestStremioAddonDescribesCollections(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	row := s.row(t, s.link)
	var names []string
	for _, meta := range row {
		names = append(names, meta.Name)
	}
	animation, drama := inRow(t, row, "Animation"), inRow(t, row, "Drama")
	if !slices.Equal(names, []string{"Drama", "Animation", "Thriller", "Family", "Family"}) || animation.Type != "collection" ||
		!strings.HasPrefix(animation.ID, stremioPrefix) || animation.Description != "Drawn and modelled." || animation.PosterShape != stremio.ShapeLandscape ||
		!strings.HasPrefix(animation.Poster, strings.TrimSuffix(s.addon, "/stremio/")+"/Items/") || drama.PosterShape != "" {
		t.Fatalf("the row of collections: %+v", row)
	}
	var described describedCollection
	if status, body := s.fetch(t, s.link, "meta/collection/"+animation.ID+".json", &described); status != http.StatusOK ||
		described.Meta.Name != "Animation" || described.Meta.Description != "Drawn and modelled." || described.Meta.Poster != animation.Poster ||
		strings.Contains(body, s.metaURL) {
		t.Fatalf("Animation's description: %d %s", status, body)
	}
	manifest := stremioComponentOf(s.addon + s.link + "/manifest.json")
	discover := func(kind, genre string) string {
		return "stremio:///discover/" + manifest + "/" + kind + "/" + stremioCatalogPrefix + s.genres.String() + "?genre=" + stremioComponentOf(genre)
	}
	var shows string
	for _, link := range described.Meta.Links {
		if link.Name == "Shows" {
			shows, _ = url.PathUnescape(strings.TrimPrefix(link.URL, "stremio:///detail/collection/"))
		}
	}
	if want := []string{"Titles Movies " + discover("movie", "Animation"), "Titles Series " + discover("series", "Animation"),
		"Collections Shows stremio:///detail/collection/" + stremioComponentOf(shows)}; !slices.Equal(links(described), want) ||
		!strings.HasPrefix(shows, stremioPrefix) {
		t.Errorf("Animation's links:\n%s\nwant\n%s", strings.Join(links(described), "\n"), strings.Join(want, "\n"))
	}
	if status, body := s.fetch(t, s.link, "meta/collection/"+shows+".json", &described); status != http.StatusOK || described.Meta.Name != "Shows" ||
		!slices.Equal(links(described), []string{"Titles Series " + discover("series", "Animation › Shows")}) {
		t.Errorf("the description of the collection within: %d %s", status, body)
	}
	// The second Family is chosen by its numbered name.
	if status, body := s.fetch(t, s.link, "meta/collection/"+row[4].ID+".json", &described); status != http.StatusOK ||
		!slices.Equal(links(described), []string{"Titles Movies " + discover("movie", "Family (2)")}) {
		t.Errorf("the second Family's description: %d %s", status, body)
	}
	var streams stremioStreamList
	if status, body := s.fetch(t, s.link, "stream/collection/"+animation.ID+".json", &streams); status != http.StatusOK || len(streams.Streams) != 0 {
		t.Errorf("a collection's streams: %d %s", status, body)
	}
	if status, _ := s.fetch(t, s.link, "meta/collection/"+stremioPrefix+s.genres.String()+".json", nil); status != http.StatusNotFound {
		t.Errorf("a library described as a collection: %d", status)
	}
}

// A collection's links to its titles and to the collections within it
// are named and filed in the language of the user who sees them, as their
// libraries are named: theirs when the server has a translator of it,
// else the server's; the addon's description too. The collections' names
// stay as they are, and the links' addresses, but for the token of the
// link, are the same for everyone.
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
	// labels lists the category and name of each link link gets.
	labels := func(link string) []string {
		t.Helper()
		got := described(link).Meta.Links
		var lines []string
		for i, l := range got {
			lines = append(lines, l.Category+" "+l.Name)
			if len(got) != len(addresses) || strings.ReplaceAll(l.URL, link, s.link) != addresses[i].URL {
				t.Errorf("a link's address: %+v, the member's %+v", l, addresses)
			}
		}
		return lines
	}
	inEnglish := []string{"Titles Movies", "Titles Series", "Collections Shows"}
	inFrench := []string{"Titres Films", "Titres Séries", "Collections Shows"}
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
		{"movie", "Family (2)", "tt3000007"},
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
	if folders := s.nuvioFolders(t, s.link); !slices.Equal(folders, want) {
		t.Errorf("the folders:\n%s\nwant\n%s", strings.Join(folders, "\n"), strings.Join(want, "\n"))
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
		if s.fetch(t, link, "meta/collection/"+inRow(t, row, "Animation").ID+".json", &described); len(described.Meta.Links) != 1 ||
			described.Meta.Links[0].Name != "Movies" {
			t.Errorf("Animation's links for %s: %v", restricted.name, links(described))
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
