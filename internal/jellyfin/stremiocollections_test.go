package jellyfin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/stremio"
)

// stremioCollectionSetup is a server with a metadata addon of the
// server's, Genres, whose two collection catalogs are libraries, Genres
// and Studios, required to be narrowed to the genre None, as a metadata
// addon declares its collection catalogs. Its manifest declares, in order:
//   - Trending, a home catalog of movies, without required extra, whose
//     genres are Action and Kids+: Trend One, rated PG, of both, and
//     Trend Two, rated R, of neither; with trendOff, not for home, as the
//     addon declares a catalog whose Home is off;
//   - Spare, a home catalog of movies no collection uses;
//   - the collection catalogs Genres and Studios;
//   - Studio, a home catalog of one movie, rated PG;
//   - the catalogs of movies Tide, which searches, Kite, Dark, Home One
//     and Home Two, and the catalog of series Kite Shows, each requiring
//     the genre None.
//
// Genres lists five collections:
//   - Popular groups Trending.
//   - Drama groups Tide; the descriptions rate its first movie PG and
//     leave the second unrated.
//   - Animation, its poster landscape, its description laid out in rows
//     without the tab of every member, interleaved and shuffled, groups
//     Kite, rated PG, and Dark of another addon, and holds the collection
//     Shows, which groups Kite Shows, rated TV-MA, of the genre Horror.
//   - Thriller groups Dark, rated R, of the genre Horror.
//   - Family groups Home One and Home Two.
//
// Studios lists Studio A, which groups Studio, laid out in rows without
// the tab of every member. With unnamed, a sixth collection of Genres,
// whose name is only spaces, groups Home One. The catalogs' pages carry
// neither rating nor genre. A member may give Stremio apps links, and has
// one. Listings wait for every rating and every description they look up.
type stremioCollectionSetup struct {
	testServer
	member accounts.User
	// addon is the address of the addon's routes, before the link;
	// metaURL that of the fake metadata addon.
	addon, link, metaURL string
	// genres and studios are the libraries, addonID the metadata addon.
	genres, studios, addonID accounts.ID
	// trendOff turns Trending's Home off, as the addon's setting does.
	trendOff atomic.Bool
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
		"trend":  {{ID: "tt3000008", Type: "movie", Name: "Trend One", Genres: []string{"Action", "Kids+"}}, {ID: "tt3000009", Type: "movie", Name: "Trend Two"}},
		"spare":  {{ID: "tt3000011", Type: "movie", Name: "Spare One"}},
		"studio": {{ID: "tt3000010", Type: "movie", Name: "Studio One"}},
		"tide":   {{ID: "tt3000001", Type: "movie", Name: "Tide Reel 1"}, {ID: "tt3000002", Type: "movie", Name: "Tide Reel 2"}},
		"kite":   {{ID: "tt3000003", Type: "movie", Name: "Kite Reel 1"}},
		"dark":   {{ID: "tt3000005", Type: "movie", Name: "Dark Reel 1"}},
		"home1":  {{ID: "tt3000006", Type: "movie", Name: "Home Reel 1"}},
		"home2":  {{ID: "tt3000007", Type: "movie", Name: "Home Reel 2"}},
	}
	shows := []stremio.Meta{{ID: "tt3000004", Type: "series", Name: "Kite Show 1"}}
	var metadata *httptest.Server
	grouping := func(id, name, description string, sources ...stremio.CollectionSource) stremio.Meta {
		return stremio.Meta{ID: id, Type: "collection", Name: name, Description: description, Poster: metadata.URL + "/posters/" + id + ".jpg",
			Collection: &stremio.Collection{Sources: sources}}
	}
	off := false
	collections := func() []stremio.Meta {
		animation := grouping("col:anim", "Animation", "Drawn and modelled.", stremio.CollectionSource{Type: "movie", CatalogID: "kite", Name: "Kites"},
			stremio.CollectionSource{Type: "movie", CatalogID: "dark", AddonID: "org.other"})
		animation.PosterShape = stremio.ShapeLandscape
		animation.Collection.Items = []stremio.Meta{{ID: "col:anim:shows", Type: "collection", Name: "Shows"}}
		animation.Collection.Layout, animation.Collection.ShowAll, animation.Collection.Merge, animation.Collection.Shuffle = "rows", &off, "interleaved", true
		studio := grouping("col:studio", "Studio A", "", stremio.CollectionSource{Type: "movie", CatalogID: "studio"})
		studio.Collection.Layout, studio.Collection.ShowAll = "rows", &off
		return []stremio.Meta{
			grouping("col:popular", "Popular", "", stremio.CollectionSource{Type: "movie", CatalogID: "trend"}),
			grouping("col:drama", "Drama", "Stories told straight.", stremio.CollectionSource{Type: "movie", CatalogID: "tide"}),
			animation,
			grouping("col:dark", "Thriller", "Kept for later.", stremio.CollectionSource{Type: "movie", CatalogID: "dark"}),
			grouping("col:home", "Family", "", stremio.CollectionSource{Type: "movie", CatalogID: "home1"}, stremio.CollectionSource{Type: "movie", CatalogID: "home2"}),
			grouping("col:anim:shows", "Shows", "", stremio.CollectionSource{Type: "series", CatalogID: "kiteshows"}),
			grouping("col:blank", "  ", "", stremio.CollectionSource{Type: "movie", CatalogID: "home1"}),
			studio,
		}
	}
	metadata = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.EscapedPath()
		answer := func(key string, value any) { _ = json.NewEncoder(w).Encode(map[string]any{key: value}) }
		required := []stremio.Extra{{Name: "genre", Options: []string{"None"}, IsRequired: true}, {Name: "skip"}}
		home, notHome := true, false
		switch {
		case path == "/manifest.json":
			trend := stremio.Catalog{Type: "movie", ID: "trend", Name: "Trending", Extra: []stremio.Extra{{Name: "genre", Options: []string{"Action", "Kids+"}}, {Name: "skip"}}, ShowInHome: &home}
			if s.trendOff.Load() {
				trend.Extra, trend.ShowInHome = []stremio.Extra{{Name: "genre", Options: []string{"None", "Action", "Kids+"}, IsRequired: true}, {Name: "skip"}}, &notHome
			}
			catalogs := []stremio.Catalog{
				trend,
				{Type: "movie", ID: "spare", Name: "Spare", Extra: []stremio.Extra{{Name: "skip"}}, ShowInHome: &home},
				{Type: "collection", ID: "genres", Name: "Genres", Extra: []stremio.Extra{{Name: "genre", Options: []string{"None"}, IsRequired: true}}, ShowInHome: &notHome},
				{Type: "collection", ID: "studios", Name: "Studios", Extra: []stremio.Extra{{Name: "genre", Options: []string{"None"}, IsRequired: true}}, ShowInHome: &notHome},
				{Type: "movie", ID: "studio", Name: "Studio", ShowInHome: &home},
				{Type: "movie", ID: "tide", Name: "Tide", Extra: []stremio.Extra{{Name: "search"}, {Name: "skip"}}, ShowInHome: &notHome},
			}
			for _, id := range []string{"kite", "dark", "home1", "home2"} {
				catalogs = append(catalogs, stremio.Catalog{Type: "movie", ID: id, Name: id, Extra: required, ShowInHome: &notHome})
			}
			catalogs = append(catalogs, stremio.Catalog{Type: "series", ID: "kiteshows", Name: "Kite Shows", Extra: required, ShowInHome: &notHome})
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
		case strings.HasPrefix(path, "/catalog/collection/studios"):
			entry := collections()[7]
			entry.Collection = &stremio.Collection{}
			answer("metas", []stremio.Meta{entry})
		case strings.HasPrefix(path, "/catalog/movie/"):
			catalog, extra, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(path, "/catalog/movie/"), ".json"), "/")
			values, _ := url.ParseQuery(extra)
			found := []stremio.Meta{}
			for _, meta := range movies[catalog] {
				genre := values.Get("genre")
				if strings.Contains(meta.Name, values.Get("search")) && values.Get("skip") == "" && (genre == "" || genre == "None" || slices.Contains(meta.Genres, genre)) {
					meta.Genres = nil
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
					meta.Genres = nil
					switch id {
					case "tt3000002":
					case "tt3000005":
						meta.Extras, meta.Genres = &stremio.Extras{Certification: "R"}, []string{"Horror"}
					case "tt3000009":
						meta.Extras = &stremio.Extras{Certification: "R"}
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
	s.serve(t, metadata.URL, "genres", "studios")
	return s
}

// serve installs the metadata addon at address, whose collection catalogs
// collections are the server's libraries, makes the member and their
// link, and serves the addon's routes.
func (s *stremioCollectionSetup) serve(t *testing.T, address string, collections ...string) {
	t.Helper()
	s.metaURL = address
	addon, err := s.addons.Install(t.Context(), addons.Shared(), address+"/manifest.json", false)
	if err != nil {
		t.Fatal(err)
	}
	s.addonID = addon.ID
	var choices []addons.LibraryChoice
	for _, id := range collections {
		choices = append(choices, addons.LibraryChoice{AddonID: addon.ID, CatalogType: "collection", CatalogID: id})
	}
	if _, err := s.addons.SetLibraries(t.Context(), addons.Shared(), choices); err != nil {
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
	if err != nil || len(catalogs) != len(collections) {
		t.Fatalf("the member's catalogs: %+v %v", catalogs, err)
	}
	s.genres = catalogs[0].ID
	if len(catalogs) > 1 {
		s.studios = catalogs[1].ID
	}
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

// mirror is the identifier the addon serves the metadata addon's catalog
// id under.
func (s *stremioCollectionSetup) mirror(id string) string {
	return stremioMirrorID(s.addonID, id)
}

// page lists the identifiers of a page of a catalog under link, of a
// type, its extra after it when set.
func (s *stremioCollectionSetup) page(t *testing.T, link, kind, id, extra string) []string {
	t.Helper()
	path := "catalog/" + kind + "/" + id + ".json"
	if extra != "" {
		path = "catalog/" + kind + "/" + id + "/" + extra + ".json"
	}
	var page stremioCatalogPage
	if status, body := s.fetch(t, link, path, &page); status != http.StatusOK || strings.Contains(body, s.metaURL) {
		t.Fatalf("%s: %d %s", path, status, body)
	}
	return metaIDs(page.Metas)
}

// collections lists the collections of the collection catalog id under
// link, by name.
func (s *stremioCollectionSetup) collections(t *testing.T, link, id string) map[string]stremio.Meta {
	t.Helper()
	var page stremioCatalogPage
	path := "catalog/collection/" + s.mirror(id) + "/genre=None.json"
	if status, body := s.fetch(t, link, path, &page); status != http.StatusOK || strings.Contains(body, s.metaURL) {
		t.Fatalf("%s: %d %s", path, status, body)
	}
	named := map[string]stremio.Meta{}
	for _, meta := range page.Metas {
		named[meta.Name] = meta
	}
	return named
}

// catalogLines describes the catalogs of the manifest of link, one line
// each: type, identifier, name, extras (required ones marked !, their
// options after =), and whether it is off the home screen.
func (s *stremioCollectionSetup) catalogLines(t *testing.T, link string) (stremio.Manifest, []string) {
	t.Helper()
	var manifest stremio.Manifest
	if status, body := s.fetch(t, link, "manifest.json", &manifest); status != http.StatusOK || strings.Contains(body, s.metaURL) {
		t.Fatalf("the manifest: %d %s", status, body)
	}
	return manifest, catalogLinesOf(manifest)
}

func catalogLinesOf(manifest stremio.Manifest) []string {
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
	return lines
}

// mirroredLines are the lines of catalogLinesOf for the metadata addon's
// catalogs the member reaches, those without required extra first, Tide
// among them as Stremio apps show it on their board, though its home flag
// is off, then the search across the libraries, then the others.
func (s *stremioCollectionSetup) mirroredLines(manifest stremio.Manifest, nuvio bool) []string {
	lines := []string{
		"movie " + s.mirror("trend") + " Trending genre=Action|Kids+ skip",
		"movie " + s.mirror("studio") + " Studio",
		"movie " + s.mirror("tide") + " Tide search skip off-home",
		"movie " + stremioSearch + " " + manifest.Name + " search! skip",
		"series " + stremioSearch + " " + manifest.Name + " search! skip",
		"collection " + s.mirror("genres") + " Genres genre!=None off-home",
		"collection " + s.mirror("studios") + " Studios genre!=None off-home",
	}
	if nuvio {
		lines = slices.DeleteFunc(lines, func(line string) bool { return strings.HasPrefix(line, "collection ") })
	}
	for _, id := range []string{"kite", "dark", "home1", "home2"} {
		lines = append(lines, "movie "+s.mirror(id)+" "+id+" genre!=None skip off-home")
	}
	return append(lines, "series "+s.mirror("kiteshows")+" Kite Shows genre!=None skip off-home")
}

// The manifest mirrors the catalogs of the metadata addon behind the
// user's collection libraries that the user reaches through them: the
// collection catalogs and every catalog their collections use as
// sources, those within them included, with the addon's types, names,
// extras and home flags, in its order, under Polyfin's identifiers. Home
// catalogs come first, the others after the search across the libraries.
// A home catalog no collection uses is not mirrored. Nuvio apps get no
// collection catalog, at their address or naming themselves.
func TestStremioAddonMirrorsTheMetadataAddonsCatalogs(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	manifest, catalogs := s.catalogLines(t, s.link)
	if want := s.mirroredLines(manifest, false); !slices.Equal(catalogs, want) {
		t.Errorf("the catalogs:\n%s\nwant\n%s", strings.Join(catalogs, "\n"), strings.Join(want, "\n"))
	}
	meta := slices.IndexFunc(manifest.Resources, func(r stremio.Resource) bool { return r.Name == "meta" })
	if !slices.Contains(manifest.Types, "collection") || meta < 0 || !slices.Contains(manifest.Resources[meta].Types, "collection") {
		t.Errorf("the types: %v, resources %+v", manifest.Types, manifest.Resources)
	}
	nuvio, lines := s.catalogLines(t, s.link+"/nuvio")
	if want := s.mirroredLines(manifest, true); !slices.Equal(lines, want) || nuvio.ID != manifest.ID || slices.Contains(nuvio.Types, "collection") {
		t.Errorf("the catalogs for Nuvio apps:\n%s\nwant\n%s\n%v", strings.Join(lines, "\n"), strings.Join(want, "\n"), nuvio.Types)
	}
	var named stremio.Manifest
	response, body := getIPTV(t, s.addon+s.link+"/manifest.json", http.Header{"User-Agent": {"Nuvio/0.9.1"}})
	if err := json.Unmarshal(body, &named); err != nil || response.StatusCode != http.StatusOK || !slices.Equal(catalogLinesOf(named), lines) {
		t.Errorf("the catalogs for a Nuvio app naming itself: %d %s", response.StatusCode, body)
	}
	if status, _ := s.fetch(t, s.link, "catalog/movie/"+s.mirror("spare")+".json", nil); status != http.StatusNotFound {
		t.Errorf("the home catalog no collection uses: %d", status)
	}
}

// A home catalog lists its titles through Polyfin, as the collection
// that groups it alone lists them in Jellyfin apps, within the user's
// rules, narrowed to the genre the app chooses, at the address for Nuvio
// apps too, the genre escaped as Nuvio escapes it.
func TestStremioAddonListsAHomeCatalog(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	trend := s.mirror("trend")
	for _, link := range []string{s.link, s.link + "/nuvio"} {
		if got := s.page(t, link, "movie", trend, ""); !slices.Equal(got, []string{"tt3000008", "tt3000009"}) {
			t.Errorf("Trending at %s: %v", link, got)
		}
		if got := s.page(t, link, "movie", trend, "genre="+stremioComponentOf("Kids+")); !slices.Equal(got, []string{"tt3000008"}) {
			t.Errorf("Trending narrowed to Kids+ at %s: %v", link, got)
		}
	}
	popular := s.collections(t, s.link, "genres")["Popular"]
	raw, _ := strings.CutPrefix(popular.ID, stremioPrefix)
	id, err := accounts.ParseID(raw)
	if err != nil {
		t.Fatalf("Popular: %+v", popular)
	}
	listed, err := s.library.Children(t.Context(), s.member, id, 0, 100, "")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, item := range listed.Items {
		ids = append(ids, stremioID(item))
	}
	if !slices.Equal(ids, s.page(t, s.link, "movie", trend, "")) {
		t.Errorf("Popular's titles in Jellyfin apps: %v", ids)
	}
	_, child := s.linked(t, "child", func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{MaxRating: new(13)} })
	if got := s.page(t, child, "movie", trend, ""); !slices.Equal(got, []string{"tt3000008"}) {
		t.Errorf("Trending for a child: %v", got)
	}
}

// The catalogs a user reaches only through a library hidden from them are
// not theirs: neither declared nor listed, nor its collections.
func TestStremioAddonLeavesOutTheSourcesOfAHiddenLibrary(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	studio := s.collections(t, s.link, "studios")["Studio A"]
	_, link := s.linked(t, "partial", func(c *accounts.UserChanges) { c.HiddenLibraries = &[]accounts.ID{s.studios} })
	manifest, catalogs := s.catalogLines(t, link)
	want := slices.DeleteFunc(s.mirroredLines(manifest, false), func(line string) bool {
		return strings.Contains(line, s.mirror("studio")+" ") || strings.Contains(line, s.mirror("studios")+" ")
	})
	if !slices.Equal(catalogs, want) {
		t.Errorf("the catalogs without Studios:\n%s\nwant\n%s", strings.Join(catalogs, "\n"), strings.Join(want, "\n"))
	}
	for _, path := range []string{"catalog/movie/" + s.mirror("studio") + ".json", "catalog/collection/" + s.mirror("studios") + "/genre=None.json",
		"meta/collection/" + studio.ID + ".json"} {
		if status, body := s.fetch(t, link, path, nil); status != http.StatusNotFound {
			t.Errorf("%s without Studios: %d %s", path, status, body)
		}
	}
}

// A collection catalog lists the library's collections as Jellyfin apps
// list them, each marked with an empty collection block, with Polyfin's
// identifiers and images and the shapes the addon gives, on its first
// page only. A collection's description gives its collection block as the
// addon does: its sources, of the addon's own catalogs, named by the
// mirrored catalogs, the collections within it as its items, by Polyfin's
// identifiers, its layout and merge. A collection streams nothing, and the
// catalogs of a manifest from before the mirror list nothing.
func TestStremioAddonServesCollectionsAsTheProtocolHasThem(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	var page struct {
		Metas []struct {
			ID, Type, Name, Poster, PosterShape string
			Collection                          *json.RawMessage
		}
	}
	if status, body := s.fetch(t, s.link, "catalog/collection/"+s.mirror("genres")+"/genre=None.json", &page); status != http.StatusOK ||
		strings.Contains(body, s.metaURL) {
		t.Fatalf("Genres: %d %s", status, body)
	}
	var names []string
	images := strings.TrimSuffix(s.addon, "/stremio/") + "/Items/"
	for _, meta := range page.Metas {
		names = append(names, meta.Name)
		if meta.Type != "collection" || !strings.HasPrefix(meta.ID, stremioPrefix) || !strings.HasPrefix(meta.Poster, images) ||
			meta.Collection == nil || string(*meta.Collection) != "{}" || (meta.PosterShape == stremio.ShapeLandscape) != (meta.Name == "Animation") {
			t.Errorf("a collection of Genres: %+v", meta)
		}
	}
	if !slices.Equal(names, []string{"Popular", "Drama", "Animation", "Thriller", "Family"}) {
		t.Errorf("the collections of Genres: %v", names)
	}
	if got := s.page(t, s.link, "collection", s.mirror("genres"), "genre=None&skip=100"); len(got) != 0 {
		t.Errorf("Genres past its first page: %v", got)
	}
	animation := s.collections(t, s.link, "genres")["Animation"]
	var described struct {
		Meta struct {
			ID, Type, Name, Description, Poster string
			Links                               []any
			Collection                          stremio.Collection
		}
	}
	if status, body := s.fetch(t, s.link, "meta/collection/"+animation.ID+".json", &described); status != http.StatusOK || strings.Contains(body, s.metaURL) {
		t.Fatalf("Animation's description: %d %s", status, body)
	}
	got := described.Meta
	block := got.Collection
	if got.Name != "Animation" || got.Description != "Drawn and modelled." || got.Poster != animation.Poster || got.Links != nil ||
		!slices.Equal(block.Sources, []stremio.CollectionSource{{Type: "movie", CatalogID: s.mirror("kite"), Name: "Kites"}}) ||
		block.Layout != "rows" || block.ShowAll == nil || *block.ShowAll || block.Merge != "interleaved" || !block.Shuffle ||
		len(block.Items) != 1 || block.Items[0].Name != "Shows" || !strings.HasPrefix(block.Items[0].ID, stremioPrefix) {
		t.Errorf("Animation's description: %+v", got)
	}
	// Its Jellyfin listing reads its own addon's catalogs only.
	raw, _ := strings.CutPrefix(animation.ID, stremioPrefix)
	if id, err := accounts.ParseID(raw); err != nil {
		t.Errorf("Animation's identifier: %s", animation.ID)
	} else if listed, err := s.library.Children(t.Context(), s.member, id, 0, 100, ""); err != nil ||
		slices.ContainsFunc(listed.Items, func(item library.Item) bool { return stremioID(item) == "tt3000005" }) {
		t.Errorf("Animation's titles in Jellyfin apps: %+v %v", listed.Items, err)
	}
	shows := block.Items[0].ID
	var within struct {
		Meta struct{ Collection stremio.Collection }
	}
	if s.fetch(t, s.link, "meta/collection/"+shows+".json", &within); !slices.Equal(within.Meta.Collection.Sources,
		[]stremio.CollectionSource{{Type: "series", CatalogID: s.mirror("kiteshows")}}) || len(within.Meta.Collection.Items) != 0 {
		t.Errorf("the description of the collection within: %+v", within.Meta)
	}
	var streams stremioStreamList
	if status, body := s.fetch(t, s.link, "stream/collection/"+animation.ID+".json", &streams); status != http.StatusOK || len(streams.Streams) != 0 {
		t.Errorf("a collection's streams: %d %s", status, body)
	}
	if status, _ := s.fetch(t, s.link, "meta/collection/"+stremioPrefix+s.genres.String()+".json", nil); status != http.StatusNotFound {
		t.Errorf("a library described as a collection: %d", status)
	}
	old := stremioCatalogPrefix + s.genres.String()
	for _, path := range []string{"catalog/collection/" + old + ".json", "catalog/movie/" + old + "/genre=Drama.json"} {
		if status, body := s.fetch(t, s.link, path, nil); status != http.StatusOK || strings.TrimSpace(body) != `{"metas":[]}` {
			t.Errorf("%s from before: %d %s", path, status, body)
		}
	}
	if got := s.page(t, s.link+"/nuvio", "collection", s.mirror("genres"), "genre=None"); len(got) != 0 {
		t.Errorf("Genres for a Nuvio app that kept it: %v", got)
	}
}

// Parental control and blocked genres leave out of a collection catalog,
// and of the items of their collections, the collections none of whose
// titles the user may see, which describe as nothing, and out of the
// manifest the catalogs only such collections, or another addon's source
// of the same identifier, use.
func TestStremioAddonLeavesOutHiddenCollections(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	thriller := s.collections(t, s.link, "genres")["Thriller"]
	for _, restricted := range []struct {
		name   string
		change func(*accounts.UserChanges)
	}{
		{"child", func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{MaxRating: new(13)} }},
		{"calm", func(c *accounts.UserChanges) { c.BlockedGenres = &[]string{"Horror"} }},
	} {
		_, link := s.linked(t, restricted.name, restricted.change)
		shown := s.collections(t, link, "genres")
		if _, ok := shown["Thriller"]; ok || len(shown) != 4 {
			t.Errorf("%s's collections: %v", restricted.name, shown)
		}
		if status, body := s.fetch(t, link, "meta/collection/"+thriller.ID+".json", nil); status != http.StatusNotFound {
			t.Errorf("Thriller's description for %s: %d %s", restricted.name, status, body)
		}
		var described struct {
			Meta struct{ Collection stremio.Collection }
		}
		if s.fetch(t, link, "meta/collection/"+shown["Animation"].ID+".json", &described); len(described.Meta.Collection.Items) != 0 {
			t.Errorf("Animation's items for %s: %+v", restricted.name, described.Meta.Collection.Items)
		}
		if _, catalogs := s.catalogLines(t, link); slices.ContainsFunc(catalogs, func(line string) bool {
			return strings.Contains(line, s.mirror("kiteshows")+" ") || strings.Contains(line, s.mirror("dark")+" ")
		}) {
			t.Errorf("%s's catalogs:\n%s", restricted.name, strings.Join(catalogs, "\n"))
		}
	}
}

// Nuvio apps import the library of collections as the metadata addon
// exports its own: a collection whose folders are its collections, with
// Polyfin's images and their tiles' shapes, each showing its sources then
// those of the collections within it, as the mirrored catalogs of the
// addon at the address the import came from, by its manifest's
// identifier. A collection without a name has no folder: Nuvio Mobile
// refuses a whole import for one.
func TestStremioAddonServesCollectionsForNuvio(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetupOf(t, true)
	for _, link := range []string{s.link, s.link + "/nuvio"} {
		var manifest stremio.Manifest
		s.fetch(t, link, "manifest.json", &manifest)
		var imported []nuvioCollection
		status, body := s.fetch(t, link, "nuvio-collections.json", &imported)
		if status != http.StatusOK || len(imported) != 2 || imported[0].ID != s.genres.String() || imported[0].Title != "Genres" ||
			imported[1].Title != "Studios" || imported[0].ViewMode != "TABBED_GRID" || !imported[0].ShowAllTab || imported[1].ViewMode != "ROWS" ||
			imported[1].ShowAllTab || strings.Contains(body, s.metaURL) {
			t.Fatalf("the collections for Nuvio at %s: %d %s", link, status, body)
		}
		var folders []string
		for _, folder := range imported[0].Folders {
			line := folder.Title + " " + folder.TileShape
			for i, source := range folder.Sources {
				if source.Provider != "addon" || source.AddonID != manifest.ID || source.AddonBaseURL != s.addon+link || source.AddonName != manifest.Name ||
					folder.CatalogSources[i] != source.nuvioCatalogSource || source.Genre != nil {
					t.Errorf("a source of %s: %+v", folder.Title, source)
				}
				line += " | " + source.Type + " " + source.CatalogID + " " + source.Title
			}
			if folder.CoverImageURL == nil || !strings.HasPrefix(*folder.CoverImageURL, strings.TrimSuffix(s.addon, "/stremio/")+"/Items/") {
				t.Errorf("the cover of %s: %v", folder.Title, folder.CoverImageURL)
			}
			folders = append(folders, line)
		}
		want := []string{"Popular POSTER | movie " + s.mirror("trend") + " Trending", "Drama POSTER | movie " + s.mirror("tide") + " Tide",
			"Animation LANDSCAPE | movie " + s.mirror("kite") + " Kites | series " + s.mirror("kiteshows") + " Kite Shows",
			"Thriller POSTER | movie " + s.mirror("dark") + " dark",
			"Family POSTER | movie " + s.mirror("home1") + " home1 | movie " + s.mirror("home2") + " home2"}
		if !slices.Equal(folders, want) {
			t.Errorf("the folders at %s:\n%s\nwant\n%s", link, strings.Join(folders, "\n"), strings.Join(want, "\n"))
		}
	}
}

// A home flag the metadata addon changes reaches the manifest once Polyfin
// refreshed the addon, as its daily refresh or Refresh does: a catalog
// whose Home is off moves off the home rows, to Discover.
func TestStremioAddonFollowsTheAddonsHomeFlags(t *testing.T) {
	t.Parallel()
	s := newStremioCollectionSetup(t)
	s.trendOff.Store(true)
	if _, catalogs := s.catalogLines(t, s.link); catalogs[0] != "movie "+s.mirror("trend")+" Trending genre=Action|Kids+ skip" {
		t.Errorf("the catalogs before the addon is refreshed: %v", catalogs)
	}
	if _, _, err := s.addons.Refresh(t.Context(), addons.Shared(), s.addonID, false); err != nil {
		t.Fatal(err)
	}
	manifest, catalogs := s.catalogLines(t, s.link)
	if at := slices.Index(catalogs, "movie "+s.mirror("trend")+" Trending genre!=None|Action|Kids+ skip off-home"); at < 0 ||
		catalogs[0] != "movie "+s.mirror("studio")+" Studio" || at < slices.Index(catalogs, "series "+stremioSearch+" "+manifest.Name+" search! skip") {
		t.Errorf("the catalogs once Trending's Home is off:\n%s", strings.Join(catalogs, "\n"))
	}
}

// The manifest waits for the libraries' collections and their
// descriptions as a whole Jellyfin listing waits for addons: with a
// metadata addon that never describes them, or never lists them, it still
// answers in time, with the collection catalog and no catalog it would
// reach through them.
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
					Catalogs: []stremio.Catalog{{Type: "collection", ID: "genres", Name: "Genres", Extra: []stremio.Extra{{Name: "genre", Options: []string{"None"}, IsRequired: true}}},
						{Type: "movie", ID: "tide", Name: "Tide"}}})
			case strings.HasPrefix(path, "/catalog/collection/genres"):
				_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{
					{ID: "col:drama", Type: "collection", Name: "Drama", Poster: "https://img.example/drama.jpg", Collection: &stremio.Collection{}}}})
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(metadata.Close)
		t.Cleanup(func() { close(stop) })
		s.serve(t, metadata.URL, "genres")
		start := time.Now()
		_, catalogs := s.catalogLines(t, s.link)
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("the manifest with %s silent took %v", silent, took)
		}
		if want := "collection " + s.mirror("genres") + " Genres genre!=None"; !slices.Contains(catalogs, want) ||
			slices.ContainsFunc(catalogs, func(line string) bool { return strings.Contains(line, s.mirror("tide")) }) {
			t.Errorf("the catalogs with %s silent: %v", silent, catalogs)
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
	animation := s.collections(t, s.link, "genres")["Animation"]
	_, link := s.linked(t, "loner", func(c *accounts.UserChanges) { c.UseSharedAddons = new(false) })
	var manifest stremio.Manifest
	if status, _ := s.fetch(t, link, "manifest.json", &manifest); status != http.StatusOK || len(manifest.Catalogs) != 0 || slices.Contains(manifest.Types, "collection") {
		t.Errorf("the manifest without the server's addons: %d %+v", status, manifest)
	}
	for _, path := range []string{"catalog/collection/" + s.mirror("genres") + "/genre=None.json", "catalog/movie/" + s.mirror("trend") + ".json",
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

// A source the collections protocol names with its genre after it is
// named in the import without it, as Nuvio apps add the genre themselves.
func TestNuvioFolderNamesASourceWithoutItsGenre(t *testing.T) {
	t.Parallel()
	folder := nuvioFolderOf("http://polyfin.test", nuvioCatalogSource{AddonID: "org.polyfin.test"}, nil, library.AppCollection{Addon: accounts.ID{1},
		Sources: []stremio.CollectionSource{{Type: "movie", CatalogID: "trend", Genre: "Action", Name: "Trending · Action"}}})
	if len(folder.Sources) != 1 || folder.Sources[0].CatalogName != "Trending" || folder.Sources[0].Title != "Trending" ||
		folder.Sources[0].Genre == nil || *folder.Sources[0].Genre != "Action" {
		t.Errorf("the sources: %+v", folder.Sources)
	}
}

// stremioComponentOf escapes s as encodeURIComponent does, as Stremio's
// and Nuvio's addresses escape their parts: as a query escapes it, but
// spaces as %20, and !'()* as they are.
func stremioComponentOf(s string) string {
	return strings.NewReplacer("+", "%20", "%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*").Replace(url.QueryEscape(s))
}
