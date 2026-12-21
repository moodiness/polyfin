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
