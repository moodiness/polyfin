package library

import (
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

func TestCatalogGroupsKeepConflictingCopiesApart(t *testing.T) {
	t.Parallel()
	movie := func(id byte, year int, imdb, tmdb string) Item {
		return Item{ID: accounts.ID{id}, Kind: KindMovie, Name: "Light", ProductionYear: year, ProviderIDs: map[string]string{"Imdb": imdb, "Tmdb": tmdb}}
	}
	items := []Item{
		movie(1, 1999, "tt1", "2"), movie(2, 0, "tt1", ""),
		movie(3, 2020, "tt1", "2"), movie(4, 2020, "tt1", "2"),
		movie(5, 1999, "tt1", "3"), movie(6, 1999, "", ""),
		movie(7, 1999, "tt1", "2"), movie(8, 1999, "", "2"),
	}
	items[6].Kind = KindSeries
	if got := CatalogGroups(items); !slices.Equal(got, []int{0, 0, 2, 2, 4, 5, 6, 0}) {
		t.Fatalf("group slots %v", got)
	}
	places := []int{1, 0, 2, 3, 4, 5, 6, 7}
	owned := make([]bool, len(items))
	check := func(want ...byte) {
		t.Helper()
		got, _ := oneEach(items, make([]match, len(items)), places, owned)
		var ids []byte
		for _, i := range got {
			ids = append(ids, i.ID[0])
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("copies %v, want %v", ids, want)
		}
	}
	check(2, 3, 5, 6, 7)
	owned[7] = true
	check(2, 3, 5, 6, 7, 8)
}

// A search lists a movie two sources found once when its copies share an
// identifier, as the source first in the order found it: a copy of an
// addon's search, before the titles Polyfin keeps. It ranks as the best
// matching copy. Copies sharing no identifier show apart, whatever their
// names and years: one known by IMDb only and the other by TMDB only are
// asked for their versions by different identifiers.
func TestSearchesListATitleOnceByIdentifier(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	movie := func(id, name, year, imdb string) stremio.Meta {
		return stremio.Meta{ID: id, Type: "movie", Name: name, ReleaseInfo: stremio.Text(year), ImdbID: imdb}
	}
	// The kept copy of Lantern Isle, by its TMDB identifier only.
	e.install(addons.Shared(), &fakeAddon{
		manifest: stremio.Manifest{ID: "shelf", Name: "Shelf", Version: "1", Types: []string{"movie"}, Resources: []stremio.Resource{{Name: "catalog"}},
			Catalogs: []stremio.Catalog{{Type: "movie", ID: "shelf", Name: "Shelf"}}},
		catalogs: map[string][]stremio.Meta{"movie/shelf": {movie("tmdb:105", "Lantern Isle", "2005", "")}},
	})
	e.children(e.member, "Shelf", 0, 20)
	first := searchAddon("first", "First", false)
	first.catalogs["movie/first_search"] = []stremio.Meta{
		movie("tmdb:101", "Lantern Bay", "2001", ""),
		movie("tmdb:102", "Lantern Cove", "2002", "tt0000102"),
		movie("tmdb:103", "Lantern Reef", "2003", ""),
		movie("tmdb:104", "Lantern Dune", "", ""),
		movie("tmdb:106", "Lantern Rising", "2006", "tt0000106"),
	}
	second := searchAddon("second", "Second", false)
	second.catalogs["movie/second_search"] = []stremio.Meta{
		movie("tt0000101", "LANTERN BAY!", "2001", ""),
		movie("tt0000902", "Lantern Cove", "2002", ""),
		movie("tt0000103", "Lantern Reef", "2004", ""),
		movie("tt0000104", "Lantern Dune", "", ""),
		movie("tt0000105", "LANTERN ISLE", "2005", ""),
		movie("tt0000106", "Lantern", "2006", ""),
	}
	e.install(addons.Shared(), first)
	e.install(addons.Shared(), second)
	found := func() []string {
		t.Helper()
		return searchNames(e, e.member, "lantern")
	}
	apart := []string{"Lantern Cove", "Lantern Cove", "Lantern Dune", "Lantern Dune", "Lantern Reef", "Lantern Reef"}
	got := found()
	if want := slices.Sorted(slices.Values(append([]string{"LANTERN BAY!", "LANTERN ISLE", "Lantern Bay", "Lantern Isle", "Lantern Rising"}, apart...))); !slices.Equal(slices.Sorted(slices.Values(got)), want) || got[0] != "Lantern Rising" {
		t.Errorf("found:\n got %v\nwant %v, Lantern Rising first", got, want)
	}
	if err := e.addons.Reorder(t.Context(), addons.Shared(), []accounts.ID{e.addonID("second"), e.addonID("shelf"), e.addonID("first")}); err != nil {
		t.Fatal(err)
	}
	got = found()
	if want := slices.Sorted(slices.Values(append([]string{"LANTERN BAY!", "LANTERN ISLE", "Lantern", "Lantern Bay", "Lantern Isle"}, apart...))); !slices.Equal(slices.Sorted(slices.Values(got)), want) || got[0] != "Lantern" {
		t.Errorf("found, the second addon first:\n got %v\nwant %v, Lantern first", got, want)
	}
}

// An IPTV source's or a local folder's copy of a title shows beside an
// addon's copy sharing its IMDb identifier, whichever comes first in the
// order: each plays its own files or streams.
func TestOwnSourcesKeepTheirCopyInSearches(t *testing.T) {
	t.Parallel()
	ridge := xtreamMovie(1, "Ridge", 0, "1")
	ridge["imdb"] = "tt31"
	shelf := []stremio.Meta{{ID: "polyfin-plain:lantern", Type: "movie", Name: "Lantern Bay", Year: "2001", ImdbID: "tt0000101"}}
	e := newScopeEnv(t, []map[string]any{ridge}, shelf, nil)
	finder := searchAddon("finder", "Finder", false)
	finder.catalogs["movie/finder_search"] = []stremio.Meta{
		{ID: "tt31", Type: "movie", Name: "Ridge", ReleaseInfo: "2010"},
		{ID: "tt0000101", Type: "movie", Name: "Lantern Bay", ReleaseInfo: "2001"},
	}
	e.install(addons.Shared(), finder)
	check := func(order string) {
		t.Helper()
		for term, name := range map[string]string{"ridge": "Ridge", "lantern bay": "Lantern Bay"} {
			found, err := e.service.Search(t.Context(), e.admin, term, []Kind{KindMovie, KindSeries, KindVideo}, 100)
			if err != nil {
				t.Fatal(err)
			}
			ids := map[accounts.ID]bool{}
			for _, item := range found {
				if item.Name == name {
					ids[item.ID] = true
				}
			}
			if len(ids) != 2 {
				t.Errorf("%s, %q: %d copies of %s in %v", order, term, len(ids), name, names(found))
			}
		}
	}
	check("the addon last")
	list, err := e.addons.Addons(t.Context(), addons.Shared())
	if err != nil {
		t.Fatal(err)
	}
	order := []accounts.ID{e.addonID("finder")}
	for _, addon := range list {
		if addon.Manifest.ID != "finder" {
			order = append(order, addon.ID)
		}
	}
	if err := e.addons.Reorder(t.Context(), addons.Shared(), order); err != nil {
		t.Fatal(err)
	}
	check("the addon first")
}

// A third catalog may be the first to supply both identifiers. It must
// connect the two earlier slots, whichever order the catalogs answered in.
func TestSearchJoinsCopiesEvenWhenTheLinkComesLast(t *testing.T) {
	t.Parallel()
	for _, kind := range []Kind{KindMovie, KindSeries} {
		item := func(id byte, imdb, tmdb string, year int) Item {
			return Item{ID: accounts.ID{id}, Kind: kind, Name: "Ridge", ProductionYear: year,
				ProviderIDs: map[string]string{"Imdb": imdb, "Tmdb": tmdb}}
		}
		a := item(1, "tt0000123", "", 2003)
		b := item(2, "", "123", 2003)
		link := item(3, "tt0000123", "123", 2003)
		remake := item(4, "tt0000999", "123", 2024)
		for _, order := range [][]Item{{a, b, link}, {b, a, link}, {link, a, b}, {a, link, b}, {link, b, a}, {b, link, a}} {
			items := []Item{order[0], remake, order[1], order[2]}
			// Exercise both a small availability page and a large list.
			for _, size := range []int{8, 100} {
				page := make([]Item, size)
				copy(page, items)
				if groups := CatalogGroups(page); !slices.Equal(groups[:4], []int{0, 1, 0, 0}) {
					t.Errorf("%s %d,%d,%d: groups on a page of %d: %v", kind, order[0].ID[0], order[1].ID[0], order[2].ID[0], size, groups[:4])
				}
			}
			found, ranks := oneEach(items, []match{matchNearWords, matchPrefix, matchExact, matchAllWords}, []int{3, 2, 1, 0}, make([]bool, 4))
			if len(found) != 2 || found[0].ID != order[2].ID || found[1].ID != remake.ID || !slices.Equal(ranks, []match{matchExact, matchPrefix}) {
				t.Errorf("%s: got %d titles, ranks %v, want the preferred copy with the best match and the remake", kind, len(found), ranks)
			}
		}
	}
}

func TestSearchKeepsBothPlayableIdentifiers(t *testing.T) {
	t.Parallel()
	checkSearchLinks(t, "shelf:42")
}

func TestSearchKeepsBothPlayableIdentifiersOnRepeatedIMDb(t *testing.T) {
	t.Parallel()
	checkSearchLinks(t, "tt0000123")
}

func TestSearchKeepsBothPlayableIdentifiersOnRepeatedTMDB(t *testing.T) {
	t.Parallel()
	checkSearchLinks(t, "tmdb:123")
}

// The link can have a third identifier or repeat either of the first
// two. A repeat shares the same item ID and has only one row in items.
func checkSearchLinks(t *testing.T, link string) {
	t.Helper()
	e := newEnv(t)
	ctx := t.Context()
	for i, m := range []stremio.Meta{
		{ID: "tt0000123", Name: "Ridge", Type: "movie", Year: "2003"},
		{ID: "tmdb:123", Name: "Ridge", Type: "movie", Year: "2003"},
		{ID: link, Name: "Ridge Alternate", Type: "movie", ImdbID: "tt0000123", TmdbID: "123", Year: "2003"},
	} {
		id := [...]string{"first", "second", "last"}[i]
		source := searchAddon(id, id, false)
		source.catalogs["movie/"+id+"_search"] = []stremio.Meta{m}
		e.install(addons.Shared(), source)
	}
	imdb := streamsOnly("imdb", "tt", "First", "movie/tt0000123")
	tmdb := streamsOnly("tmdb", "tmdb:", "Second", "movie/tmdb:123")
	e.install(addons.Shared(), imdb)
	e.install(addons.Shared(), tmdb)
	for _, limit := range []int{1, 2, 100} {
		found, err := e.service.Search(ctx, e.member, "Ridge", []Kind{KindMovie}, limit)
		if err != nil || len(found) == 0 {
			t.Fatalf("search: %v %v", names(found), err)
		}
		if len(found) != 1 || found[0].StremioID != "tt0000123" || found[0].Name != "Ridge" {
			t.Errorf("got %d results, first %s", len(found), found[0].StremioID)
		}
		versions, err := e.service.Versions(ctx, e.member, found[0].ID)
		if err != nil || !slices.Equal(versionNames(versions), []string{"First", "Second"}) {
			t.Fatalf("versions %v, %v", versionNames(versions), err)
		}
	}
	if len(imdb.streamRequests()) != 1 || len(tmdb.streamRequests()) != 1 {
		t.Errorf("requests: %v %v", imdb.streamRequests(), tmdb.streamRequests())
	}
}

func TestSearchKeepsPrivateLinksOffSharedTitles(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	first := searchAddon("first", "First", false)
	first.catalogs["movie/first_search"] = []stremio.Meta{{ID: "tt123", Name: "Ridge", Type: "movie"}}
	e.install(addons.Shared(), first)
	last := searchAddon("last", "Last", false)
	last.catalogs["movie/last_search"] = []stremio.Meta{{ID: "tt123", Name: "Ridge private", Type: "movie", TmdbID: "123"}}
	e.install(addons.Personal(e.admin.ID), last)
	e.install(addons.Shared(), streamsOnly("links", "tmdb:", "Second", "movie/tmdb:123"))
	found, err := e.service.Search(ctx, e.admin, "Ridge", []Kind{KindMovie}, 1)
	if err != nil || len(found) != 1 || found[0].Name != "Ridge" || found[0].ProviderIDs["Tmdb"] != "" {
		t.Fatalf("shared search got %v, %v", names(found), err)
	}
	if versions, err := e.service.Versions(ctx, e.member, found[0].ID); err != nil || len(versions) != 0 {
		t.Fatalf("another account got the private link: %v, %v", versionNames(versions), err)
	}
}

func TestSearchKeepsContradictoryLinksOffRepeatedTitles(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for i, tmdb := range []stremio.Text{"", "17", "19", "17"} {
		id := [...]string{"first", "second", "third", "last"}[i]
		source := searchAddon(id, id, false)
		source.catalogs["movie/"+id+"_search"] = []stremio.Meta{{ID: "tt123", Name: "Peak", Type: "movie", TmdbID: tmdb}}
		e.install(addons.Shared(), source)
	}
	found, err := e.service.Search(t.Context(), e.member, "Peak", []Kind{KindMovie}, 1)
	if err != nil || len(found) != 1 || found[0].ProviderIDs["Tmdb"] != "" {
		t.Fatalf("ambiguous link on %v, %v", names(found), err)
	}
}

func TestGenreMergesCopiesBeforePaging(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, id := range []string{"first", "second"} {
		meta := stremio.Meta{ID: "tt0000123", Type: "movie", Name: "Ridge", Year: "2003", Genres: []string{"Drama"}}
		if id == "second" {
			meta.ID, meta.ImdbID = "tmdb:123", "tt0000123"
		}
		other := stremio.Meta{ID: id + ":other", Type: "movie", Name: id, Genres: []string{"Drama"}}
		source := catalogOf("movie", id, meta, other)
		source.manifest.ID, source.manifest.Name = id, id
		source.manifest.Catalogs[0].Extra = []stremio.Extra{{Name: "genre", Options: []string{"Drama"}}}
		e.install(addons.Shared(), source)
	}
	e.install(addons.Shared(), streamsOnly("links", "tmdb:", "Second", "movie/tmdb:123"))
	page := func(start, count int) Page {
		p, err := e.service.Narrowed(t.Context(), e.member, func(g string) bool { return g == "Drama" }, []Kind{KindMovie}, start, count)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := page(0, 20)
	if p.Total != 3 || !slices.Equal(names(p.Items), []string{"Ridge", "first", "second"}) {
		t.Fatalf("merged %v, total %d", names(p.Items), p.Total)
	}
	if p.Items[0].StremioID != "tt0000123" {
		t.Fatalf("the preferred catalog lost its item: %q", p.Items[0].StremioID)
	}
	if versions, err := e.service.Versions(t.Context(), e.member, p.Items[0].ID); err != nil || !slices.Equal(versionNames(versions), []string{"Second"}) {
		t.Fatalf("versions %v, %v", versionNames(versions), err)
	}
	for i, want := range []string{"Ridge", "first", "second"} {
		if p := page(i, 1); !slices.Equal(names(p.Items), []string{want}) {
			t.Errorf("at %d: %v", i, names(p.Items))
		}
	}
}

func TestCatalogGroupsIgnorePlaceholderIDs(t *testing.T) {
	t.Parallel()
	for _, ids := range []map[string]string{
		{"Imdb": "tt0000000"}, {"Imdb": "missing"}, {"Tmdb": "0"}, {"Tmdb": "-1"}, {"Tvdb": "unknown"},
	} {
		item := Item{Kind: KindMovie, Name: "Peak", ProviderIDs: ids}
		if groups := CatalogGroups([]Item{item, item}); !slices.Equal(groups, []int{0, 1}) {
			t.Errorf("%v joined unrelated movies: %v", ids, groups)
		}
	}
}

// A late link gives the older movie an ID already supplied by a remake.
// A listing with only that ID must still use its first actual supplier.
func TestCatalogGroupsKeepTheSameOrderAcrossPageSizes(t *testing.T) {
	t.Parallel()
	for _, size := range []int{8, 100} {
		page := make([]Item, size)
		page[0] = Item{Kind: KindMovie, ProductionYear: 2000, ProviderIDs: map[string]string{"Imdb": "tt1"}}
		page[1] = Item{Kind: KindMovie, ProductionYear: 2020, ProviderIDs: map[string]string{"Tmdb": "7"}}
		page[2] = Item{Kind: KindMovie, ProductionYear: 2000, ProviderIDs: map[string]string{"Imdb": "tt1", "Tmdb": "7"}}
		page[3] = Item{Kind: KindMovie, ProviderIDs: map[string]string{"Tmdb": "7"}}
		if got := CatalogGroups(page)[:4]; !slices.Equal(got, []int{0, 1, 0, 1}) {
			t.Errorf("page size %d: %v", size, got)
		}
	}
}

func TestRenamedSearchReadsOnePageAndKeepsViewerRestrictions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	e := newEnv(t)
	e.install(addons.Shared(), ratedAddon())
	e, log := e.restartedLogging()
	items := e.children(e.member, "Top", 0, 10).Items
	if len(items) < 4 {
		t.Fatalf("got %d titles", len(items))
	}
	for _, item := range items {
		if err := e.service.SaveOverrides(ctx, item, Overrides{Name: new("Edition " + item.Name)}); err != nil {
			t.Fatal(err)
		}
	}
	v, err := e.service.view(ctx, e.member)
	if err != nil {
		t.Fatal(err)
	}
	matches := e.service.renamedMatches("Edition")
	v.hidden = HiddenTitles{matches[0]: true}
	found := []Item{{ID: matches[1]}}
	const single = "SELECT key, data FROM items WHERE id = $1"
	const batch = "SELECT id, key, data FROM items WHERE id = ANY"
	before, batches := log.sending(single), log.sending(batch)
	got := e.service.renamed(ctx, v, "Edition", []Kind{KindMovie}, found, 3)
	if len(got) != 2 || got[0].ID != matches[2] || got[1].ID != matches[3] {
		t.Fatalf("renamed results %v", names(got))
	}
	if n, m := log.sending(single)-before, log.sending(batch)-batches; n != 0 || m != 1 {
		t.Errorf("%d individual reads, %d batches", n, m)
	}
	if got := e.service.renamed(ctx, v, "Edition", []Kind{KindSeries}, nil, 10); len(got) != 0 {
		t.Errorf("wrong kind: %v", names(got))
	}
	if got := e.service.renamed(ctx, v, "Edition", []Kind{KindMovie}, found, len(found)); len(got) != 0 {
		t.Errorf("full page: %v", names(got))
	}
}
