package jellyfin

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// deepAddon serves one movie catalog of 150 titles, Movie 001 to Movie 150,
// in pages of 25 read with skip. Movie 030 is rated R, Movie 040 is a crime
// title; the others are PG dramas.
func deepAddon(t *testing.T) string {
	t.Helper()
	var movies []stremio.Meta
	for i := 1; i <= 150; i++ {
		m := stremio.Meta{ID: fmt.Sprintf("tt7%04d", i), Type: "movie", Name: fmt.Sprintf("Movie %03d", i),
			Genres: []string{"Drama"}, Extras: &stremio.Extras{Certification: "PG"}}
		switch i {
		case 30:
			m.Extras.Certification = "R"
		case 40:
			m.Genres = []string{"Crime"}
		}
		movies = append(movies, m)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimSuffix(r.URL.EscapedPath(), ".json")
		switch {
		case path == "/manifest":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "deep", Name: "Deep", Version: "1", Types: []string{"movie"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}},
				Catalogs:  []stremio.Catalog{{Type: "movie", ID: "deep", Name: "Deep", Extra: []stremio.Extra{{Name: "skip"}}}}})
		case strings.HasPrefix(path, "/catalog/movie/deep"):
			skip := 0
			if _, value, ok := strings.Cut(path, "skip="); ok {
				skip, _ = strconv.Atoi(value)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": movies[min(skip, len(movies)):min(skip+25, len(movies))]})
		case strings.HasPrefix(path, "/meta/movie/"):
			id := path[strings.LastIndex(path, "/")+1:]
			for _, meta := range movies {
				if meta.ID == id {
					_ = json.NewEncoder(w).Encode(map[string]any{"meta": meta})
					return
				}
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/manifest.json"
}

// A listing of a library's titles at random, as the LumaaGlaass carousel
// and jellyfin-web's shuffle ask for it, draws among the library's first
// 100 titles, not its first page, and says so in its total. Its pages
// follow one order while the draw lasts, each title once; a listing two
// minutes later draws anew. A draw never holds what the user may not see:
// titles above their parental control, of a blocked genre, or that they
// hid, even after the draw.
func TestRandomListingsDrawAmongALibrarysFirstTitles(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	var clock atomic.Pointer[time.Time]
	now := time.Now()
	clock.Store(&now)
	s.handler.now = func() time.Time { return *clock.Load() }
	s.user("member", nil)
	s.user("child", func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{MaxRating: new(13)} })
	s.user("calm", func(c *accounts.UserChanges) { c.BlockedGenres = &[]string{"crime"} })
	if _, err := s.addons.Install(t.Context(), addons.Shared(), deepAddon(t), false); err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{}
	for _, name := range []string{"member", "child", "calm"} {
		tokens[name] = s.signIn(name, "tv")
	}
	library := s.viewIDs(t, tokens["member"])["Deep"]
	listing := func(name string, query string) QueryResult {
		t.Helper()
		var page QueryResult
		if status := s.get(t, "/Items?ParentId="+library+"&IncludeItemTypes=Movie,Series&Recursive=true"+query, tokens[name], &page); status != http.StatusOK {
			t.Fatalf("%s %s: %d", name, query, status)
		}
		return page
	}
	// A listing for a user who blocks genres waits a few seconds for the
	// descriptions that tell its titles' genres, then leaves out those
	// still unknown (see ratingWait in internal/library): the calm user's
	// listing of 100 would need 100 descriptions within that wait, which a
	// busy machine misses. The member first opens the titles it reaches,
	// Movie 001 to Movie 101, whose genres are then known as after any
	// user's visit, so that the listings below know them all at once.
	var reached []string
	for _, item := range listing("member", "&Limit=101").Items {
		reached = append(reached, item.Id)
	}
	var opened QueryResult
	if status := s.get(t, "/Items?Ids="+strings.Join(reached, ","), tokens["member"], &opened); status != http.StatusOK || len(opened.Items) != 101 {
		t.Fatalf("opening the first 101 titles: %d, %d opened", status, len(opened.Items))
	}
	// Each user's listing reads the library's first 100 titles, as a
	// listing of 100 asks: the draws then find them kept.
	for name := range tokens {
		if page := listing(name, "&Limit=100"); len(page.Items) < 99 {
			t.Fatalf("%s's first 100 titles: %d", name, len(page.Items))
		}
	}
	// drawn pages through the draw of a user ten titles at a time.
	drawn := func(name string) (names []string, total int) {
		t.Helper()
		for start := 0; start < 120; start += 10 {
			page := listing(name, "&SortBy=Random,SortName&StartIndex="+strconv.Itoa(start)+"&Limit=10")
			names = append(names, itemNames(page.Items)...)
			total = page.TotalRecordCount
		}
		return names, total
	}
	var first100 []string
	for i := 1; i <= 100; i++ {
		first100 = append(first100, fmt.Sprintf("Movie %03d", i))
	}

	order, total := drawn("member")
	if sorted := slices.Sorted(slices.Values(order)); total != 100 || !slices.Equal(sorted, first100) {
		t.Fatalf("the member's draw: total %d, %d titles %v", total, len(order), sorted)
	}
	if slices.Equal(order[:25], first100[:25]) {
		t.Errorf("the draw keeps the catalog's order: %v", order[:25])
	}
	if beyond := slices.IndexFunc(order[:30], func(name string) bool { return name > "Movie 025" }); beyond < 0 {
		t.Errorf("the first 30 titles drawn are all on the catalog's first page: %v", order[:30])
	}
	again, _ := drawn("member")
	if !slices.Equal(again, order) {
		t.Errorf("the same draw paged again:\n%v\nwant\n%v", again, order)
	}

	later := now.Add(drawLife + time.Second)
	clock.Store(&later)
	if redrawn, _ := drawn("member"); slices.Equal(redrawn, order) {
		t.Errorf("a listing after %v drew the same order again", drawLife)
	}

	for name, gone := range map[string]string{"child": "Movie 030", "calm": "Movie 040"} {
		titles, total := drawn(name)
		if total != 100 || len(titles) != 100 || slices.Contains(titles, gone) || slices.Contains(titles, "Movie 101") == false {
			t.Errorf("%s's draw: total %d, %d titles, with %s: %v, with Movie 101: %v", name, total, len(titles), gone,
				slices.Contains(titles, gone), slices.Contains(titles, "Movie 101"))
		}
	}

	// A title the member hides leaves the draw they are paging through.
	ids := map[string]string{}
	for _, item := range listing("member", "&Limit=100").Items {
		ids[item.Name] = item.Id
	}
	if status, _ := s.call(http.MethodPost, "/Polyfin/UserItems/"+ids["Movie 050"]+"/Hidden", app("tv", tokens["member"]), nil); status != http.StatusNoContent {
		t.Fatalf("hiding: %d", status)
	}
	if titles, _ := drawn("member"); slices.Contains(titles, "Movie 050") || len(titles) != 99 {
		t.Errorf("after hiding Movie 050: %d titles, with it: %v", len(titles), slices.Contains(titles, "Movie 050"))
	}
}

// A collection library listed at random gives its collections' titles, as
// its other listings of titles do, never its collections.
func TestRandomListingsOfACollectionLibraryDrawItsTitles(t *testing.T) {
	t.Parallel()
	s, token, views := browsing(t)
	var titles, random QueryResult
	s.get(t, "/Items?ParentId="+views["Groups"]+"&IncludeItemTypes=Movie,Series&Recursive=true&Limit=50", token, &titles)
	s.get(t, "/Items?ParentId="+views["Groups"]+"&IncludeItemTypes=Movie,Series&Recursive=true&SortBy=Random&Limit=50", token, &random)
	if len(titles.Items) == 0 || !slices.Equal(slices.Sorted(slices.Values(itemNames(random.Items))), slices.Sorted(slices.Values(itemNames(titles.Items)))) {
		t.Errorf("titles at random %v, want those of %v", itemNames(random.Items), itemNames(titles.Items))
	}
	for _, item := range random.Items {
		if item.Type == "BoxSet" {
			t.Errorf("a collection among the titles at random: %s", item.Name)
		}
	}
}

// A print takes the same room whatever text it prints, and tells two
// texts apart.
func TestDrawPrintsTakeTheSameRoomWhateverTheirText(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("movie,", 1<<17)
	for _, text := range []string{"", "movie", long} {
		if n := len(drawPrint(text)); n != sha256.Size {
			t.Errorf("the print of %d bytes takes %d", len(text), n)
		}
	}
	if drawPrint(long) != drawPrint(strings.Clone(long)) {
		t.Error("one text has two prints")
	}
	if drawPrint(long) == drawPrint(long+"series") || drawPrint("movie") == drawPrint("series") || drawPrint("") == drawPrint("|") {
		t.Error("two texts have one print")
	}
}

// The keys of the draws and of the orders by name hold what a listing
// sends by its print alone (see drawPrint): listings that send tens of
// kilobytes of types, sorts or ratings are kept under keys no larger than
// those of the listings apps send.
func TestDrawKeysHoldWhatListingsSendByItsPrint(t *testing.T) {
	t.Parallel()
	x, _ := nameOrderShelf(t)
	movies := x.viewsByType(t, x.account)["movies"]
	kinds := strings.Repeat("Movie,", 8<<10) + "Movie"
	sorts := "DatePlayed" + strings.Repeat(",SortName", 4<<10)
	rating := strings.Repeat("r", 32<<10)
	for _, query := range []url.Values{
		// A library's titles at random (see randomLibraryListing).
		{"ParentId": {movies}, "Recursive": {"true"}, "IncludeItemTypes": {kinds}, "SortBy": {"Random"}, "Limit": {"10"}},
		// Its series by their episodes (see episodeOrderListing).
		{"ParentId": {movies}, "Recursive": {"true"}, "IncludeItemTypes": {"Series"}, "SortBy": {sorts}, "Limit": {"10"}},
		// Its titles by name, narrowed to ratings (see orderKeys).
		{"ParentId": {movies}, "Recursive": {"true"}, "IncludeItemTypes": {"Movie"}, "SortBy": {"SortName"}, "MinOfficialRating": {rating},
			"Limit": {"10"}},
		// The titles of every library at random (see writePool).
		{"Recursive": {"true"}, "IncludeItemTypes": {"Movie"}, "SortBy": {"Random"}, "MinOfficialRating": {rating}, "Limit": {"10"}},
	} {
		if status, data := x.call(http.MethodGet, "/Items?"+query.Encode(), app("tv", x.account), nil); status != http.StatusOK {
			t.Fatalf("%.200s: %d %s", query.Encode(), status, data)
		}
	}
	if x.handler.draws.Len() == 0 || x.handler.nameOrders.Len() == 0 {
		t.Fatalf("%d draws and %d orders kept", x.handler.draws.Len(), x.handler.nameOrders.Len())
	}
	held := func(key drawKey) {
		if len(key.kinds) > sha256.Size || len(key.order) > sha256.Size {
			t.Errorf("a key holds %d bytes of types and %d of order", len(key.kinds), len(key.order))
		}
	}
	x.handler.draws.DeleteFunc(func(key drawKey, _ draw) bool { held(key); return false })
	x.handler.nameOrders.DeleteFunc(func(key drawKey, _ nameOrder) bool { held(key); return false })
}
