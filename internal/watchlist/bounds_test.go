package watchlist

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/playlists"
)

// fill gives the member's watchlist count entries more, after those it
// holds, of movies of their own, as one that filled up holds.
func (h harness) fill(t *testing.T, count int) {
	t.Helper()
	playlist, exists := h.playlist(t)
	if !exists {
		t.Fatal("the member has no watchlist")
	}
	if _, err := h.pool.Exec(t.Context(), `INSERT INTO playlist_entries (playlist_id, item_id, title_id, position)
		SELECT $1, c.id, c.id, coalesce((SELECT max(position) + 1 FROM playlist_entries WHERE playlist_id = $1), 0) + c.n - 1
		FROM (SELECT gen_random_uuid() AS id, n FROM generate_series(1, $2::int) n) c`, playlist, count); err != nil {
		t.Fatal(err)
	}
}

// count counts the entries of the member's watchlist.
func (h harness) count(t *testing.T) int {
	t.Helper()
	var count int
	if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM playlist_entries e JOIN playlists p ON p.id = e.playlist_id
		WHERE p.owner_id = $1 AND p.watchlist`, h.user).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// numbered returns count distinct movies, one group each.
func numbered(count int) []Group {
	groups := make([]Group, count)
	for i := range groups {
		id := accounts.ID{12: 0x5a, 13: byte(i >> 16), 14: byte(i >> 8), 15: byte(i)}
		groups[i] = Group{Title: id, Items: []accounts.ID{id}}
	}
	return groups
}

// A watchlist holds playlists.MaxEntries entries at the most, as any
// playlist. What the member adds past them is refused whole, even by adds
// made at once, each counting the entries the others left; an item it
// holds already takes no room. A replacement past the bound is refused
// whole too, unless the watchlist holds as many already.
func TestTheMembersChangesStopAtTheBound(t *testing.T) {
	t.Parallel()
	h := setup(t)
	ctx := t.Context()
	movie := func(n byte) Group { return Group{Title: item(n), Items: items(n)} }
	h.fill(t, playlists.MaxEntries-3)

	// Room for three: of four adds of two made at once, one goes in.
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { errs[i] = h.Add(ctx, h.user, []Group{movie(byte(2*i + 1)), movie(byte(2*i + 2))}, 0) })
	}
	wg.Wait()
	in := -1
	for i, err := range errs {
		switch {
		case err == nil && in < 0:
			in = i
		case err == nil:
			t.Errorf("adds %d and %d both went in", in, i)
		case !errors.Is(err, playlists.ErrTooManyEntries):
			t.Fatalf("add %d: %v", i, err)
		}
	}
	if in < 0 || h.count(t) != playlists.MaxEntries-1 {
		t.Fatalf("after the adds made at once: %d entries, want %d (%v)", h.count(t), playlists.MaxEntries-1, errs)
	}
	// What was refused is not on the member's own list either.
	for i := range errs {
		for _, n := range []byte{byte(2*i + 1), byte(2*i + 2)} {
			if got, want := h.lists(t, item(n)), map[bool][]string{true: {Own}, false: nil}[i == in]; !slices.Equal(got, want) {
				t.Errorf("lists holding title %d: %v, want %v", n, got, want)
			}
		}
	}

	// An item held already takes no room; the last entry fits, the next
	// does not, nor a series whose episodes would pass the bound.
	must(t, h.Add(ctx, h.user, []Group{movie(byte(2*in + 1)), movie(20)}, 0))
	if err := h.Add(ctx, h.user, []Group{movie(21)}, 0); !errors.Is(err, playlists.ErrTooManyEntries) {
		t.Errorf("an add to a full watchlist: %v", err)
	}
	series := Group{Title: item(101), Series: item(101), Items: episodes(101, 1, 2)}
	if err := h.Add(ctx, h.user, []Group{series}, 0); !errors.Is(err, playlists.ErrTooManyEntries) {
		t.Errorf("a series added to a full watchlist: %v", err)
	}
	must(t, h.Add(ctx, h.user, []Group{movie(20)}, 0))
	if got := h.count(t); got != playlists.MaxEntries {
		t.Fatalf("the full watchlist holds %d entries, want %d", got, playlists.MaxEntries)
	}

	// A replacement past the bound changes nothing; one of the bound's
	// size goes through, and so does one by as many as a watchlist over
	// the bound holds, never one by more.
	over := numbered(playlists.MaxEntries + 2)
	if err := h.Replace(ctx, h.user, over[:playlists.MaxEntries+1]); !errors.Is(err, playlists.ErrTooManyEntries) {
		t.Fatalf("a replacement past the bound: %v", err)
	}
	if got := h.titles(t); len(got) != playlists.MaxEntries || got[0] != item(20) {
		t.Fatalf("after the refused replacement: %d entries, the first %v", len(got), got[0])
	}
	must(t, h.Replace(ctx, h.user, over[:playlists.MaxEntries]))
	h.fill(t, 1)
	must(t, h.Replace(ctx, h.user, over[:playlists.MaxEntries+1]))
	if err := h.Replace(ctx, h.user, over); !errors.Is(err, playlists.ErrTooManyEntries) {
		t.Errorf("a replacement by more than the watchlist over the bound holds: %v", err)
	}
	if got := h.count(t); got != playlists.MaxEntries+1 {
		t.Errorf("the watchlist over the bound holds %d entries, want %d", got, playlists.MaxEntries+1)
	}
}

// The lists' titles stop at the bound too: an import adds what fits, the
// latest title first, and nothing once the watchlist is full; it fails
// not.
func TestAnImportAddsWhatFitsUnderTheBound(t *testing.T) {
	t.Parallel()
	h := setup(t)
	trakt := Tracking("trakt")
	h.fill(t, playlists.MaxEntries-1)
	h.lib.air(item(101), episodes(101, 1, 2, 3)...)
	if added := h.save(t, trakt, true, dated(1, 1), dated(101, 2)); added != 1 {
		t.Errorf("the import added %d titles, want 1", added)
	}
	if got := h.titles(t); len(got) != playlists.MaxEntries || got[0] != episodes(101, 1)[0] {
		t.Fatalf("after the import: %d entries, the first %v", len(got), got[0])
	}
	if got := h.pending(t); len(got) != 0 {
		t.Errorf("still waiting: %v", got)
	}
	if added := h.save(t, Tracking("simkl"), true, dated(2, 3)); added != 0 || h.count(t) != playlists.MaxEntries {
		t.Errorf("an import to the full watchlist added %d titles, leaving %d entries", added, h.count(t))
	}
}
