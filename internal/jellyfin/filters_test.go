package jellyfin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/smartlists"
	"github.com/moodiness/polyfin/internal/stremio"
)

// A catalog preview can be just a name. Once the movie page has supplied
// the genre and year, both filter menus should find them without opening
// the movie again or looking up the rest of the catalog.
func TestVideoFiltersUseListedAndDescribedTitles(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	member := s.user("member", nil)
	var descriptions atomic.Int32
	movie := stremio.Meta{ID: "tt1000", Type: "movie", Name: "First"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enc := json.NewEncoder(w)
		path := r.URL.Path
		switch {
		case path == "/manifest.json":
			_ = enc.Encode(stremio.Manifest{ID: "filters", Name: "Filters", Version: "1", Types: []string{"movie", "series"}, IDPrefixes: []string{"tt"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}},
				Catalogs:  []stremio.Catalog{{Type: "movie", ID: "one", Name: "One"}, {Type: "movie", ID: "two", Name: "Two"}, {Type: "series", ID: "shows", Name: "Shows"}}})
		case strings.HasPrefix(path, "/catalog/movie/one"):
			_ = enc.Encode(map[string]any{"metas": []stremio.Meta{movie, {ID: "tt1001", Type: "movie", Name: "Unknown"}}})
		case strings.HasPrefix(path, "/catalog/movie/two"):
			_ = enc.Encode(map[string]any{"metas": []stremio.Meta{
				{ID: "tt1002", Type: "movie", Name: "Second", Genres: []string{"Comedy", "drama"}, Year: "2018"},
				{ID: "tt1003", Type: "movie", Name: "Third", Genres: []string{" Comedy "}, Year: "2018"}}})
		case strings.HasPrefix(path, "/catalog/series/shows"):
			_ = enc.Encode(map[string]any{"metas": []stremio.Meta{{ID: "tt2000", Type: "series", Name: "Show", Genres: []string{"Mystery"}, ReleaseInfo: "2021-"}}})
		case strings.HasPrefix(path, "/meta/"):
			descriptions.Add(1)
			if path == "/meta/movie/tt1000.json" {
				detail := movie
				detail.Genres, detail.ReleaseInfo, detail.Year = []string{"Action", "Drama", "Adventure"}, "2005", "2006"
				_ = enc.Encode(map[string]any{"meta": detail})
				return
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	a, err := s.addons.Install(t.Context(), addons.Shared(), server.URL+"/manifest.json", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.addons.SetLibraries(t.Context(), addons.Shared(), []addons.LibraryChoice{
		{AddonID: a.ID, CatalogType: "movie", CatalogID: "one"}, {AddonID: a.ID, CatalogType: "movie", CatalogID: "two"},
		{AddonID: a.ID, CatalogType: "series", CatalogID: "shows"},
	}); err != nil {
		t.Fatal(err)
	}
	token := s.signIn("member", "tv")
	var views, page QueryResult
	s.get(t, "/UserViews", token, &views)
	ids := map[string]string{}
	for _, v := range views.Items {
		ids[v.Name] = v.Id
	}
	s.get(t, "/Items?parentId="+ids["One"], token, &page)
	if len(page.Items) != 2 {
		t.Fatalf("catalog: %v", itemNames(page.Items))
	}
	var detail BaseItemDto
	user := "userId=" + member.ID.String()
	if status := s.get(t, "/Users/"+member.ID.String()+"/Items/"+page.Items[0].Id, token, &detail); status != http.StatusOK || detail.Genres == nil || len(*detail.Genres) != 3 {
		t.Fatalf("movie details: %d %v", status, detail.Genres)
	}
	calls := descriptions.Load()
	check := func(token, q string, names []string, years []int) {
		t.Helper()
		var genres QueryResult
		if code := s.get(t, "/Genres?"+q, token, &genres); code != http.StatusOK || !slices.Equal(itemNames(genres.Items), names) || genres.TotalRecordCount != len(names) {
			t.Errorf("genres %s: %d %v of %d, want %v", q, code, itemNames(genres.Items), genres.TotalRecordCount, names)
		}
		var f struct {
			Genres, Tags, OfficialRatings []string
			Years                         []int
		}
		if code := s.get(t, "/Items/Filters?"+q, token, &f); code != http.StatusOK || !slices.Equal(f.Genres, names) || !slices.Equal(f.Years, years) || f.Years == nil || f.Genres == nil || f.Tags == nil || f.OfficialRatings == nil {
			t.Errorf("filters %s: %d %+v, want %v %v", q, code, f, names, years)
		}
		var f2 struct{ Genres []NameGuidPair }
		code := s.get(t, "/Items/Filters2?"+q, token, &f2)
		if code != http.StatusOK || len(f2.Genres) != len(names) {
			t.Errorf("filters2 %s: %d %+v", q, code, f2)
			return
		}
		for i, name := range names {
			if got := f2.Genres[i]; got.Name != name || got.Id != nameID("genre", name) {
				t.Errorf("filters2 %s: %+v, want %s", q, got, name)
			}
		}
	}
	movies := user + "&includeItemTypes=Movie"
	first := movies + "&parentId=" + ids["One"]
	check(token, first, []string{"Action", "Adventure", "Drama"}, []int{2005})
	check(token, movies, []string{"Action", "Adventure", "Comedy", "Drama"}, []int{2005, 2018})
	check(token, user+"&includeItemTypes=Series", []string{"Mystery"}, []int{2021})
	check(token, user+"&excludeItemTypes=Movie", []string{"Mystery"}, []int{2021})
	check(token, user, []string{"Action", "Adventure", "Comedy", "Drama", "Mystery"}, []int{2005, 2018, 2021})
	check(token, movies+"&parentId="+ids["Shows"], nil, nil)
	var sorted QueryResult
	s.get(t, "/Genres?"+movies+"&sortBy=SortName&sortOrder=Descending&startIndex=1&limit=1", token, &sorted)
	if !slices.Equal(itemNames(sorted.Items), []string{"Comedy"}) || sorted.TotalRecordCount != 4 || sorted.StartIndex != 1 {
		t.Errorf("page: %v of %d at %d", itemNames(sorted.Items), sorted.TotalRecordCount, sorted.StartIndex)
	}
	s.user("restricted", func(c *accounts.UserChanges) { c.HiddenLibraries = &[]accounts.ID{mustID(t, ids["Two"])} })
	restricted := s.signIn("restricted", "other")
	check(restricted, "includeItemTypes=Movie", []string{"Action", "Adventure", "Drama"}, []int{2005})
	for _, path := range []string{"/Genres", "/Items/Filters", "/Items/Filters2"} {
		if code, _ := s.call(http.MethodGet, path+"?"+movies, app("other", restricted), nil); code != http.StatusForbidden {
			t.Errorf("%s for another member: %d", path, code)
		}
		if code, _ := s.call(http.MethodGet, path+"?parentId="+ids["Two"], app("other", restricted), nil); code != http.StatusUnauthorized {
			t.Errorf("%s for a hidden library: %d", path, code)
		}
	}
	s.get(t, "/Genres?"+movies+"&searchTerm=adV", token, &sorted)
	if !slices.Equal(itemNames(sorted.Items), []string{"Adventure"}) || sorted.TotalRecordCount != 1 {
		t.Errorf("search: %v of %d", itemNames(sorted.Items), sorted.TotalRecordCount)
	}
	if got := descriptions.Load(); got != calls {
		t.Errorf("reading filters opened %d extra titles", got-calls)
	}
	for _, q := range []string{first + "&genres=Drama", first + "&genreIds=" + nameID("genre", "Action"), first + "&years=2005", movies + "&years=2005", movies + "&genreIds=" + nameID("genre", "Action")} {
		if got, total := listed(t, s, token, "/Items?recursive=true&"+q); total != 1 || !slices.Equal(got, []string{"First"}) {
			t.Errorf("%s lists %v of %d", q, got, total)
		}
	}
	// The menu for a smart list follows its members. Selecting a choice
	// must use the same set of titles as the menu.
	both := s.makeSmartList(t, nil, "Both", smartlists.ShownAsLibrary, []string{"movie/one", "movie/two"}, smartlists.SortName)
	parent := "ParentId=" + both
	check(token, parent, []string{"Action", "Adventure", "Comedy", "Drama"}, []int{2005, 2018})
	check(token, parent+"&IncludeItemTypes=Series", nil, nil)
	for _, q := range []string{"Genres=Comedy", "GenreIds=" + nameID("genre", "Comedy"), "Years=2018", "Genres=Action|Comedy&Years=2018"} {
		if got, total := listed(t, s, token, "/Items?"+parent+"&"+q); total != 2 || !slices.Equal(got, []string{"Second", "Third"}) {
			t.Errorf("%s lists %v of %d", q, got, total)
		}
	}
	if got := s.listingNames(t, token, "/Items?"+parent+"&GenreIds="+nameID("genre", "Drama")+"&Years=2005,2018&StartIndex=1&Limit=1"); !slices.Equal(got, []string{"Second"}) {
		t.Errorf("page across saved and listed genres: %v", got)
	}
	if got := descriptions.Load(); got != calls {
		t.Errorf("filtering fetched %d more descriptions", got-calls)
	}
}

func editedFilterTitles(t *testing.T) edited {
	t.Helper()
	e := newEdited(t)
	e.waitForEveryLookup()
	for _, name := range []string{"Allowed", "Restricted"} {
		id := e.ids[name]
		edit := editorBody(id, map[string]any{"Name": name, "Tags": []string{name}, "ProductionYear": map[string]string{"Allowed": "2004", "Restricted": "2009"}[name]})
		if code, _ := e.call(http.MethodPost, "/Items/"+id, app("dashboard", e.admin), edit); code != http.StatusNoContent {
			t.Fatalf("edit: %d", code)
		}
	}
	e.listed(t, e.child, "Top")
	return e
}

func TestGlobalFiltersRespectViewerAndEdits(t *testing.T) {
	t.Parallel()
	e := editedFilterTitles(t)
	for _, test := range []struct {
		user  string
		tags  []string
		years []int
	}{
		{e.memberID, []string{"Allowed", "Restricted"}, []int{2004, 2009}},
		{e.childID, []string{"Allowed"}, []int{2004}},
	} {
		var f struct {
			Tags  []string
			Years []int
		}
		if code := e.get(t, "/Items/Filters?userId="+test.user+"&includeItemTypes=Movie", e.admin, &f); code != http.StatusOK || !slices.Equal(f.Tags, test.tags) || !slices.Equal(f.Years, test.years) {
			t.Errorf("viewer %s: %d %+v", test.user, code, f)
		}
	}
}

func TestLocalVideoFiltersListTheYearOfAScannedMovie(t *testing.T) {
	t.Parallel()
	p, _, _ := localMovie(t)
	var views QueryResult
	p.get(t, "/UserViews", p.token, &views)
	for _, v := range views.Items {
		if v.Name != "Shelf" {
			continue
		}
		query := "?ParentId=" + v.Id + "&IncludeItemTypes=Movie"
		var filters struct{ Years []int }
		if code := p.get(t, "/Items/Filters"+query, p.token, &filters); code != http.StatusOK || !slices.Equal(filters.Years, []int{2008}) {
			t.Errorf("local movie years: %d %v", code, filters.Years)
		}
		if got, total := listed(t, p.testServer, p.token, "/Items"+query+"&Years=2008"); total != 1 || len(got) != 1 {
			t.Errorf("local movie: %v of %d", got, total)
		}
		return
	}
	t.Fatal("missing local movie library")
}

// With no explicit limit a client can still ask for the next page.
// The default limit applies from StartIndex, including for a year or
// genre offered by titles beyond the first page.
func TestVideoFiltersPageThroughMatchingTitles(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	s.user("member", nil)
	movies := rowsMovies("Movie", "555", library.WholeListing+1, 2000)
	for i := range movies {
		movies[i].ReleaseInfo, movies[i].Released = "2005", ""
	}
	catalog := rowsCatalog{kind: "movie", id: "movies", name: "Movies", titles: movies}
	manifest := catalogsAddon(t, "deep", []rowsCatalog{catalog}, new(atomic.Int32), 0)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), manifest, false); err != nil {
		t.Fatal(err)
	}
	token := s.signIn("member", "tv")
	id := s.viewIDs(t, token)["Movies"]
	query := "/Items?ParentId=" + id + "&IncludeItemTypes=Movie&StartIndex=" + strconv.Itoa(library.WholeListing)
	for _, filter := range []string{"&Years=2005", "&Genres=Drama"} {
		if got, total := listed(t, s, token, query+filter); total != len(movies) || !slices.Equal(got, []string{movies[len(movies)-1].Name}) {
			t.Errorf("%s lists %v of %d", filter, got, total)
		}
	}
}

// A smart list can draw from multiple sources yet include only a subset
// of their titles. A menu must never reveal an excluded title's metadata.
func TestSmartListFiltersFollowTheViewersMatches(t *testing.T) {
	t.Parallel()
	e := editedFilterTitles(t)
	list := e.makeSmartList(t, nil, "All films", smartlists.ShownAsLibrary, []string{"movie/top"}, smartlists.SortName)
	for _, test := range []struct {
		token                 string
		genres, tags, ratings []string
	}{
		{e.member, []string{"Crime", "Drama"}, []string{"Allowed", "Restricted"}, []string{"PG", "R"}},
		{e.child, []string{"Drama"}, []string{"Allowed"}, []string{"PG"}},
	} {
		var f videoFilters
		if status := e.get(t, "/Items/Filters?ParentId="+list, test.token, &f); status != http.StatusOK || !slices.Equal(f.Genres, test.genres) || !slices.Equal(f.Tags, test.tags) || !slices.Equal(f.OfficialRatings, test.ratings) {
			t.Errorf("filters: %d %+v, want %v %v %v", status, f, test.genres, test.tags, test.ratings)
		}
		var f2 struct{ Tags []string }
		if status := e.get(t, "/Items/Filters2?ParentId="+list, test.token, &f2); status != http.StatusOK || !slices.Equal(f2.Tags, test.tags) {
			t.Errorf("filters2: %d %v", status, f2.Tags)
		}
		for _, q := range []string{"Tags=Allowed", "Tags=Allowed|Restricted&Genres=Drama&Years=2004"} {
			if got := e.listingNames(t, test.token, "/Items?ParentId="+list+"&"+q); !slices.Equal(got, []string{"Allowed"}) {
				t.Errorf("%s: %v", q, got)
			}
		}
	}
	if got := e.listingNames(t, e.member, "/Items?ParentId="+list+"&Tags=Restricted&Years=2004"); len(got) != 0 {
		t.Errorf("a title must match both the tag and year: %v", got)
	}
	restricted := e.makeSmartList(t, nil, "Crime", smartlists.ShownAsLibrary, []string{"movie/top"}, smartlists.SortName,
		smartlists.Rule{Field: smartlists.FieldGenre, Value: "Crime"})
	var f videoFilters
	if status := e.get(t, "/Items/Filters?ParentId="+restricted, e.member, &f); status != http.StatusOK || !slices.Equal(f.Tags, []string{"Restricted"}) || !slices.Equal(f.OfficialRatings, []string{"R"}) {
		t.Errorf("by rule: %d %+v", status, f)
	}
	if got := e.listingNames(t, e.child, "/Genres?ParentId="+restricted); len(got) != 0 {
		t.Errorf("genres of a list empty for this viewer: %v", got)
	}
}

// The list chooses its two newest titles before the app asks for movies.
// Neither the series nor an older movie should contribute any choices.
func TestSmartListFiltersRespectTheMaximumBeforeTypeSelection(t *testing.T) {
	t.Parallel()
	s, token, _ := grouping(t)
	a, err := s.addons.Addons(t.Context(), addons.Shared())
	if err != nil || len(a) != 1 {
		t.Fatalf("addons: %v %v", a, err)
	}
	list, err := smartlists.New(s.pool).Create(t.Context(), smartlists.List{
		Name: "Latest", ShownAs: smartlists.ShownAsCollection, Sort: smartlists.SortPremiere, MaxItems: 2,
		Catalogs: []smartlists.Catalog{{AddonID: a[0].ID, Type: "movie", ID: "top"}, {AddonID: a[0].ID, Type: "series", ID: "shows"}},
		Rules:    smartlists.Rule{Field: smartlists.FieldGroup, Match: smartlists.MatchAll},
	})
	if err != nil {
		t.Fatal(err)
	}
	q := "?ParentId=" + library.SmartListItemID(list.ID).String() + "&IncludeItemTypes=Movie"
	var f videoFilters
	if code := s.get(t, "/Items/Filters"+q, token, &f); code != http.StatusOK || !slices.Equal(f.Years, []int{2005}) || !slices.Equal(f.Genres, []string{"Drama"}) {
		t.Errorf("movie filters: %d %+v", code, f)
	}
	if got := s.listingNames(t, token, "/Items"+q+"&Genres=Animation|Drama"); !slices.Equal(got, []string{"Adults"}) {
		t.Errorf("movies in the top two: %v", got)
	}
}

// A request for filters can be the first time any app opens a list.
// The catalog records arrivals without a parent. Only the movies the
// listing actually returns should be saved with the smart list as parent.
func TestSmartListFiltersStoreOnlyReturnedTitles(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	s.user("member", nil)
	movies := rowsMovies("Film", "553", 6, 2000)
	catalog := rowsCatalog{kind: "movie", id: "movies", name: "Movies", titles: movies}
	manifest := catalogsAddon(t, "fresh", []rowsCatalog{catalog}, new(atomic.Int32), 0)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), manifest, false); err != nil {
		t.Fatal(err)
	}
	token := s.signIn("member", "tv")
	id := s.makeSmartList(t, nil, "Fresh", smartlists.ShownAsLibrary, []string{"movie/movies"}, smartlists.SortName)
	q := "?ParentId=" + id
	listedMovies := func(want int) {
		t.Helper()
		var count int
		if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM items WHERE kind = 'movie' AND data ? 'parent'").Scan(&count); err != nil || count != want {
			t.Fatalf("stored %d movies with a parent, want %d: %v", count, want, err)
		}
	}
	var f videoFilters
	if code := s.get(t, "/Items/Filters"+q, token, &f); code != http.StatusOK || len(f.Years) != len(movies) || !slices.Equal(f.OfficialRatings, []string{"PG"}) {
		t.Fatalf("first menu: %d %+v", code, f)
	}
	listedMovies(0)
	for i, sort := range []string{"", "&SortBy=SortName&SortOrder=Descending"} {
		var page QueryResult
		code := s.get(t, "/Items"+q+"&Genres=Drama&Limit=1&StartIndex=1"+sort, token, &page)
		want := []string{"Film 02", "Film 05"}[i]
		if code != http.StatusOK || page.TotalRecordCount != len(movies) || page.StartIndex != 1 || !slices.Equal(itemNames(page.Items), []string{want}) {
			t.Fatalf("page %s: %d %v of %d", sort, code, itemNames(page.Items), page.TotalRecordCount)
		}
		listedMovies(i + 1)
		var detail BaseItemDto
		if code := s.get(t, "/Items/"+page.Items[0].Id, token, &detail); code != http.StatusOK || detail.Name != want {
			t.Fatalf("open %s by ID: %d %q", want, code, detail.Name)
		}
	}
}
