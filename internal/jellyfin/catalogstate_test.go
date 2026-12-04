package jellyfin

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/userdata"
)

// manyTitles is a fake addon of one movie catalog of n titles, Title 0000
// to the last, in pages of 100 read with skip.
type manyTitles struct {
	manifest string
	metas    []stremio.Meta
}

func newManyTitles(t *testing.T, n int) *manyTitles {
	t.Helper()
	c := &manyTitles{}
	for i := range n {
		c.metas = append(c.metas, stremio.Meta{ID: fmt.Sprintf("tt9%06d", i), Type: "movie", Name: fmt.Sprintf("Title %04d", i),
			Year: stremio.Text(strconv.Itoa(1950 + i%70))})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimSuffix(r.URL.EscapedPath(), ".json")
		switch {
		case path == "/manifest":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "many", Name: "Many", Version: "1", Types: []string{"movie"},
				Resources: []stremio.Resource{{Name: "catalog"}},
				Catalogs:  []stremio.Catalog{{Type: "movie", ID: "many", Name: "Many", Extra: []stremio.Extra{{Name: "skip"}}}}})
		case strings.HasPrefix(path, "/catalog/movie/many"):
			skip := 0
			if _, value, ok := strings.Cut(path, "skip="); ok {
				skip, _ = strconv.Atoi(value)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": c.metas[min(skip, len(c.metas)):min(skip+100, len(c.metas))]})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	c.manifest = server.URL + "/manifest.json"
	return c
}

// An addon's library of 3,000 titles, narrowed or sorted by what the user
// did, pages through all of them: titles past the first 2,000 included,
// none twice, no page empty before the total its listing gives, and that
// total true once the listing reached its end. The played titles are
// found though no listing of the library showed them, and a sort by date
// played or by play count puts the user's titles first.
func TestAddonLibrariesListWhatTheUserDidPastTheirFirstTitles(t *testing.T) {
	t.Parallel()
	const titles = 3000
	s := newTestServer(t, 10)
	s.setting(t, func(settings *accounts.Settings) { settings.CatalogLimit = 10000 })
	member := s.user("member", nil)
	catalog := newManyTitles(t, titles)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), catalog.manifest, false); err != nil {
		t.Fatal(err)
	}
	token := s.signIn("member", "tv")
	many := s.viewIDs(t, token)["Many"]
	listing := func(query string) QueryResult {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/Items?ParentId="+many+"&IncludeItemTypes=Movie&Recursive=true"+query, nil)
		request.Header.Set("Authorization", app("tv", token))
		recorder := httptest.NewRecorder()
		s.handler.ServeHTTP(recorder, request)
		var page QueryResult
		if recorder.Code != http.StatusOK || json.Unmarshal(recorder.Body.Bytes(), &page) != nil {
			t.Fatalf("%s: %d", query, recorder.Code)
		}
		return page
	}
	// The catalog is read to its end, as the library's last page is
	// listed: its other titles were never on a page an app showed.
	if page := listing("&StartIndex=" + strconv.Itoa(titles-100) + "&Limit=100"); len(page.Items) != 100 {
		t.Fatalf("the last page: %d titles of %d", len(page.Items), page.TotalRecordCount)
	}

	store := userdata.New(s.pool)
	base := time.Now().Add(-24 * 365 * time.Hour).Truncate(time.Second)
	var played, favorites, resumable, unplayed []string
	var playedItems, favoriteItems, resumableItems []userdata.Item
	lastPlayed := map[accounts.ID]time.Time{}
	names := map[accounts.ID]string{}
	for i, meta := range catalog.metas {
		item := userdata.Item{ID: library.TitleItemID(library.KindMovie, meta.ID)}
		names[item.ID] = meta.Name
		switch {
		case i%7 == 3:
			played, playedItems = append(played, meta.Name), append(playedItems, item)
			lastPlayed[item.ID] = base.Add(time.Duration(i*37%titles) * time.Minute)
		case i%300 == 152:
			resumable, resumableItems = append(resumable, meta.Name), append(resumableItems, item)
			lastPlayed[item.ID] = base.Add(time.Duration(titles+i) * time.Minute)
			unplayed = append(unplayed, meta.Name)
		default:
			unplayed = append(unplayed, meta.Name)
		}
		if i%50 == 10 {
			favorites, favoriteItems = append(favorites, meta.Name), append(favoriteItems, item)
		}
	}
	if _, err := store.ChangeEach(t.Context(), member.ID, playedItems, func(item userdata.Item, d *userdata.Data) {
		d.Played, d.PlayCount, d.LastPlayed = true, 1+int(item.ID[0])%3, new(lastPlayed[item.ID])
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Change(t.Context(), member.ID, favoriteItems, func(d *userdata.Data) { d.Favorite = true }); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ChangeEach(t.Context(), member.ID, resumableItems, func(item userdata.Item, d *userdata.Data) {
		d.Position, d.Runtime, d.LastPlayed = 20*time.Minute, 100*time.Minute, new(lastPlayed[item.ID])
	}); err != nil {
		t.Fatal(err)
	}

	// pageThrough lists query page after page, limit titles at a time, as
	// far as the totals the pages give, and returns the titles listed.
	pageThrough := func(query string, limit int) []string {
		t.Helper()
		var listed []string
		for start := 0; ; start += limit {
			page := listing(query + "&StartIndex=" + strconv.Itoa(start) + "&Limit=" + strconv.Itoa(limit))
			listed = append(listed, itemNames(page.Items)...)
			switch {
			case page.TotalRecordCount < start+len(page.Items):
				t.Fatalf("%s from %d: %d titles, out of %d", query, start, len(page.Items), page.TotalRecordCount)
			case start+limit < page.TotalRecordCount && len(page.Items) < limit:
				t.Fatalf("%s from %d: %d titles, out of %d", query, start, len(page.Items), page.TotalRecordCount)
			case start+limit >= page.TotalRecordCount:
				if page.TotalRecordCount != len(listed) {
					t.Errorf("%s: %d titles listed, out of %d", query, len(listed), page.TotalRecordCount)
				}
				return listed
			case start > 2*titles:
				t.Fatalf("%s: never ends", query)
			}
		}
	}
	same := func(query string, listed, want []string) {
		t.Helper()
		got := slices.Sorted(slices.Values(listed))
		if want = slices.Sorted(slices.Values(want)); !slices.Equal(got, want) {
			missing := slices.DeleteFunc(slices.Clone(want), func(name string) bool { _, found := slices.BinarySearch(got, name); return found })
			t.Errorf("%s: %d titles listed, %d wanted, %d of them missing, such as %v", query, len(got), len(want), len(missing),
				missing[:min(3, len(missing))])
		}
	}

	byName := "&SortBy=SortName,ProductionYear&SortOrder=Ascending"
	// The titles the user played, favorited or started, from their data,
	// though the library listed none of them but those of its last page.
	for filter, want := range map[string][]string{"IsPlayed": played, "IsFavorite": favorites, "IsResumable": resumable} {
		query := byName + "&Filters=" + filter
		listed := pageThrough(query, 100)
		same(query, listed, want)
		if !slices.IsSorted(listed) {
			t.Errorf("%s: not by name", query)
		}
	}
	// The titles not played, in the catalog's order, to its end, in pages
	// of 300: each reads the catalog from its start.
	query := byName + "&Filters=IsUnplayed"
	if listed := pageThrough(query, 300); !slices.Equal(listed, unplayed) {
		same(query, listed, unplayed)
		t.Errorf("%s: not in the catalog's order", query)
	}

	// By date played, the titles played or started last first, then the
	// others in the catalog's order.
	touched := append(slices.Clone(playedItems), resumableItems...)
	slices.SortFunc(touched, func(a, b userdata.Item) int { return lastPlayed[b.ID].Compare(lastPlayed[a.ID]) })
	want := make([]string, 0, titles)
	for _, item := range touched {
		want = append(want, names[item.ID])
	}
	for _, meta := range catalog.metas {
		if _, ok := lastPlayed[library.TitleItemID(library.KindMovie, meta.ID)]; !ok {
			want = append(want, meta.Name)
		}
	}
	query = "&SortBy=DatePlayed,SortName&SortOrder=Descending"
	if listed := pageThrough(query, 600); !slices.Equal(listed, want) {
		same(query, listed, want)
		t.Errorf("%s: %v first, wanted %v", query, listed[:min(3, len(listed))], want[:3])
	}
	// Played last, after the titles not played in the catalog's order.
	query = "&SortBy=IsPlayed,SortName&SortOrder=Ascending"
	if listed := pageThrough(query, 600); !slices.Equal(listed, append(slices.Clone(unplayed), played...)) {
		same(query, listed, append(slices.Clone(unplayed), played...))
		t.Errorf("%s: not the titles not played, then those played", query)
	}
	// Played first, by name.
	query = "&SortBy=IsUnplayed,SortName&SortOrder=Ascending&Limit=100"
	if got := itemNames(listing(query).Items); !slices.Equal(got, played[:100]) {
		t.Errorf("%s: %v first", query, got[:min(3, len(got))])
	}
	// Most played first, those of one count by name, descending as the
	// order asks.
	byCount := slices.Clone(playedItems)
	slices.SortFunc(byCount, func(a, b userdata.Item) int {
		return cmp.Or(cmp.Compare(int(b.ID[0])%3, int(a.ID[0])%3), strings.Compare(names[b.ID], names[a.ID]))
	})
	query = "&SortBy=PlayCount,SortName&SortOrder=Descending&Limit=100"
	page := listing(query)
	for i, item := range byCount[:100] {
		if i >= len(page.Items) || page.Items[i].Name != names[item.ID] {
			t.Errorf("%s: %v first", query, itemNames(page.Items)[:min(3, len(page.Items))])
			break
		}
	}
	if page.TotalRecordCount < len(played) {
		t.Errorf("%s: out of %d", query, page.TotalRecordCount)
	}
}
