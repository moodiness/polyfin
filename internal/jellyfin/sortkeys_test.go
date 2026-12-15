package jellyfin

import (
	"cmp"
	"fmt"
	"net/http/httptest"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/userdata"
)

// A sort walks the sortBy keys it compares by, each once, lowered, in the
// direction asked at its place: keys it knows not, and those asked again,
// change no order and are dropped, so that however many a request sends,
// it walks no more than it knows.
func TestSortKeysAreTheKeysThatOrder(t *testing.T) {
	t.Parallel()
	got := sortKeysOf([]string{"Unknown", "B", "a", "A", "b", "c"}, func(i int) bool { return i%2 == 0 }, []string{"a", "b"})
	if want := []sortKey{{name: "b", descending: false}, {name: "a", descending: true}}; !slices.Equal(got, want) {
		t.Errorf("sortKeysOf = %v, want %v", got, want)
	}
	var keys []string
	for i := range 3000 {
		for _, key := range compareByKeys {
			keys = append(keys, strings.ToUpper(key), fmt.Sprintf("Unknown%d", i))
		}
	}
	sorts := compareBySortKeys(keys, []string{"Descending"})
	if len(sorts) != len(compareByKeys) {
		t.Fatalf("%d keys asked kept %d, want %d", len(keys), len(sorts), len(compareByKeys))
	}
	for i, key := range sorts {
		if key != (sortKey{name: compareByKeys[i], descending: true}) {
			t.Errorf("key %d = %v, want %s descending", i, key, compareByKeys[i])
		}
	}
}

// Every sort follows every key that orders, however many come before it,
// in the direction asked at its place.
func TestSortsFollowTheKeysAfterTheEighth(t *testing.T) {
	t.Parallel()
	a, b := accounts.ID{1}, accounts.ID{2}
	state := userState{data: map[accounts.ID]userdata.Data{a: {PlayCount: 0}, b: {PlayCount: 1}}}
	ids := func(items []library.Item) []accounts.ID {
		got := make([]accounts.ID, len(items))
		for i := range items {
			got[i] = items[i].ID
		}
		return got
	}
	ninth := strings.Repeat("SortName,", 8) + "PlayCount"
	cases := []struct {
		sortBy, sortOrder string
		want              []accounts.ID
	}{
		{ninth, "Descending", []accounts.ID{b, a}},
		{ninth, "Ascending", []accounts.ID{a, b}},
		{"Unknown,SortName,Unknown,sortname,PlayCount", "Ascending,Ascending,Ascending,Ascending,Descending", []accounts.ID{b, a}},
		{"Unknown,SortName,Unknown,sortname,PlayCount", "Descending,Descending,Descending,Descending,Ascending", []accounts.ID{a, b}},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/Items?"+url.Values{"sortBy": {c.sortBy}, "sortOrder": {c.sortOrder}}.Encode(), nil)
		titles := []library.Item{{ID: a, Kind: library.KindMovie, Name: "Same"}, {ID: b, Kind: library.KindMovie, Name: "Same"}}
		nameKeys := []string{library.NameKey(titles[0]), library.NameKey(titles[1])}
		places := []int32{0, 1}
		sortPlaces(r, titles, nameKeys, places, state, nil)
		if got := []accounts.ID{titles[places[0]].ID, titles[places[1]].ID}; !slices.Equal(got, c.want) {
			t.Errorf("sortPlaces %s %s = %v, want %v", c.sortBy, c.sortOrder, got, c.want)
		}
		items := slices.Clone(titles)
		sortItems(r, items, state)
		if got := ids(items); !slices.Equal(got, c.want) {
			t.Errorf("sortItems %s %s = %v, want %v", c.sortBy, c.sortOrder, got, c.want)
		}
		tracks := []library.Item{{ID: a, Kind: library.KindTrack, Name: "Same"}, {ID: b, Kind: library.KindTrack, Name: "Same"}}
		sortMusic(tracks, listQuery(r, "sortBy"), listQuery(r, "sortOrder"), state)
		if got := ids(tracks); !slices.Equal(got, c.want) {
			t.Errorf("sortMusic %s %s = %v, want %v", c.sortBy, c.sortOrder, got, c.want)
		}
	}
	// Series of one date come by the keys after the first, the tenth too.
	r := httptest.NewRequest("GET", "/Items?"+url.Values{"sortBy": {"DatePlayed," + strings.Repeat("Unknown,", 8) + "Name"},
		"sortOrder": {"Descending"}}.Encode(), nil)
	series := []library.Item{{ID: a, Kind: library.KindSeries, Name: "x"}, {ID: b, Kind: library.KindSeries, Name: "y"}}
	sortByDates(r, series, map[accounts.ID]time.Time{})
	if got, want := ids(series), []accounts.ID{b, a}; !slices.Equal(got, want) {
		t.Errorf("sortByDates = %v, want %v", got, want)
	}
}

// A listing sorted from the order by name holds values for no more keys
// than compareBy knows, however many a request sends: 50,000 keys of
// 5,000 titles would otherwise hold 2 GB.
func TestSortPlacesHoldsValuesForTheKeysThatOrderAlone(t *testing.T) {
	// Not parallel: it counts the bytes the sort allocates.
	titles := make([]library.Item, 5000)
	state := userState{data: map[accounts.ID]userdata.Data{}}
	for i := range titles {
		id := accounts.ID{byte(i >> 8), byte(i), 2}
		titles[i] = library.Item{ID: id, Kind: library.KindMovie, Name: fmt.Sprintf("title %02d", i%60)}
		state.data[id] = userdata.Data{PlayCount: i % 7}
	}
	slices.SortFunc(titles, func(a, b library.Item) int {
		return cmp.Or(cmp.Compare(library.NameKey(a), library.NameKey(b)), slices.Compare(a.ID[:], b.ID[:]))
	})
	nameKeys := make([]string, len(titles))
	places := make([]int32, len(titles))
	for i := range titles {
		nameKeys[i], places[i] = library.NameKey(titles[i]), int32(i)
	}
	keys := make([]string, 0, 50001)
	for i := range 50000 {
		if i%2 == 0 {
			keys = append(keys, "SortName")
		} else {
			keys = append(keys, fmt.Sprintf("unknown%d", i))
		}
	}
	keys = append(keys, "PlayCount")
	r := httptest.NewRequest("GET", "/Items?sortBy="+strings.Join(keys, ",")+"&sortOrder=Descending", nil)
	allocated := func(f func()) uint64 {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		f()
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	var sorts []sortKey
	read := allocated(func() { sorts = compareBySortKeys(listQuery(r, "sortBy"), listQuery(r, "sortOrder")) })
	if want := []sortKey{{name: "sortname", descending: true}, {name: "playcount", descending: true}}; !slices.Equal(sorts, want) {
		t.Fatalf("sort keys = %v, want %v", sorts, want)
	}
	sorted := allocated(func() { sortPlaces(r, titles, nameKeys, places, state, nil) })
	// Besides what reading the keys takes, a value of each title for each
	// key compareBy knows at most, and room to spare for the rest.
	if bound := read + uint64(len(compareByKeys)*len(places)*8) + 4<<20; sorted > bound {
		t.Errorf("sorting %d titles by %d keys allocated %d bytes, want at most %d", len(places), len(keys), sorted, bound)
	}
	want := slices.Clone(titles)
	sortItems(r, want, state)
	for i, place := range places {
		if compareKeys(sorts, titles[place], want[i], state) != 0 {
			t.Fatalf("at %d %s (%d plays), want %s (%d plays)", i, titles[place].Name, state.data[titles[place].ID].PlayCount,
				want[i].Name, state.data[want[i].ID].PlayCount)
		}
	}
}
