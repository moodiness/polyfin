package library

import (
	"fmt"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

// The two sides of a music list, the local folders' and those kept of the
// addons, each in its own order, which differs from the merge's: paged one
// item at a time, each item comes once, and a page past the end is empty.
// For a user whose filters hide items, a side is read further until the
// window is full, and the hidden ones never come.
func TestMusicListsPageEachItemOnce(t *testing.T) {
	t.Parallel()
	n := 0
	items := func(names ...string) []Item {
		list := make([]Item, len(names))
		for i, name := range names {
			n++
			var id accounts.ID
			id[15] = byte(n)
			list[i] = Item{ID: id, Name: name}
		}
		return list
	}
	// In the database's order, which sorts letters before their accents
	// and spaces after them: not the merge's.
	local := items("A Day", "a-ha", "Ab", "Abba", "Echo", "Écho Two", "Zed")
	kept := items("Greatest Hits", "Greatest Hits", "Greatest Hits", "alpha", "Zulu", "Greatest Hits")
	side := func(list []Item, hidden func(Item) bool) musicSide {
		return func(start, count int) ([]Item, bool, error) {
			rows := list[min(start, len(list)):min(start+count, len(list))]
			var shown []Item
			for _, item := range rows {
				if !hidden(item) {
					shown = append(shown, item)
				}
			}
			return shown, len(rows) >= count, nil
		}
	}
	for _, c := range []struct {
		what   string
		hidden func(Item) bool
	}{
		{"nothing hidden", func(Item) bool { return false }},
		{"most hidden", func(item Item) bool { return item.Name != "Zed" && strings.ToLower(item.Name) != item.Name }},
	} {
		sides := [2]musicSide{side(local, c.hidden), side(kept, c.hidden)}
		want := map[accounts.ID]bool{}
		for _, item := range append(append([]Item{}, local...), kept...) {
			if !c.hidden(item) {
				want[item.ID] = true
			}
		}
		seen := map[accounts.ID]bool{}
		for start := range len(want) + 1 {
			page, err := mergeWindow(MusicWindow{Order: KeptByName, Start: start, Count: 1}, true, sides, albumOrder(MusicWindow{Order: KeptByName}))
			if err != nil {
				t.Fatal(err)
			}
			if start == len(want) {
				if len(page) != 0 {
					t.Errorf("%s: past the end, %v", c.what, page)
				}
				continue
			}
			if len(page) != 1 || !want[page[0].ID] || seen[page[0].ID] {
				t.Errorf("%s: at %d, %v", c.what, start, page)
				continue
			}
			seen[page[0].ID] = true
		}
	}
}

// A window of a list read from its start begins at MaxMergedOffset at
// most: past it, the list is empty, and neither side is read; a side
// alone that nothing narrows is read at the window, wherever it is.
func TestMergedMusicListsEndAtTheirOffsetBound(t *testing.T) {
	t.Parallel()
	read := 0
	side := func(start, count int) ([]Item, bool, error) {
		read += count
		return []Item{{Name: fmt.Sprint(start)}}, true, nil
	}
	order := albumOrder(MusicWindow{Order: KeptByName})
	past := MusicWindow{Order: KeptByName, Start: MaxMergedOffset + 1, Count: 10}
	for name, sides := range map[string][2]musicSide{"merged": {side, side}, "filtered": {side, nil}} {
		read = 0
		if page, err := mergeWindow(past, true, sides, order); err != nil || len(page) != 0 || read != 0 {
			t.Errorf("%s, past the bound: %v %v, %d rows read", name, page, err, read)
		}
	}
	if page, err := mergeWindow(past, false, [2]musicSide{side, nil}, order); err != nil || len(page) != 1 {
		t.Errorf("a side alone, past the bound: %v %v", page, err)
	}
}

// Past maxKeptIndex too, a restricted user's page reads further until it
// is full: one side of 25,000 items, every 1,000th hidden, paged 500 at a
// time from the 19,000th item, lists each item the user may see in order.
func TestMusicListsPageFullPastTheKeptIndex(t *testing.T) {
	t.Parallel()
	const total = 25000
	list := make([]Item, total)
	for i := range list {
		var id accounts.ID
		id[14], id[15] = byte(i>>8), byte(i)
		list[i] = Item{ID: id, Name: fmt.Sprintf("Album %05d", i)}
	}
	hidden := func(i int) bool { return i%1000 == 999 }
	side := func(start, count int) ([]Item, bool, error) {
		end := min(start+count, total)
		var shown []Item
		for i := min(start, total); i < end; i++ {
			if !hidden(i) {
				shown = append(shown, list[i])
			}
		}
		return shown, end-start >= count, nil
	}
	var want []string
	for i := range total {
		if !hidden(i) {
			want = append(want, list[i].Name)
		}
	}
	want = want[19000:]
	var got []string
	for start := 19000; ; start += 500 {
		page, err := mergeWindow(MusicWindow{Order: KeptByName, Start: start, Count: 500}, true, [2]musicSide{side, nil}, albumOrder(MusicWindow{Order: KeptByName}))
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		if len(page) != 500 && start+500 < 19000+len(want) {
			t.Errorf("at %d, %d items", start, len(page))
		}
		for _, item := range page {
			got = append(got, item.Name)
		}
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("%d items listed of %d", len(got), len(want))
	}
}
