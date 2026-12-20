package playlists

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

func setup(t testing.TB) (*Store, *accounts.Store) {
	t.Helper()
	pool := migrated.New(t)
	users, err := accounts.Open(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	return New(pool), users
}

func createUser(t testing.TB, users *accounts.Store, name string) accounts.User {
	t.Helper()
	user, err := users.CreateUser(t.Context(), accounts.NewUser{Name: name, Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	return user
}

// item returns a distinct title identifier.
func item(n byte) accounts.ID { return accounts.ID{15: n} }

func items(t *testing.T, store *Store, id accounts.ID) []accounts.ID {
	t.Helper()
	p, err := store.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	result := make([]accounts.ID, len(p.Entries))
	for i, entry := range p.Entries {
		result[i] = entry.Item
	}
	return result
}

// shares lists a playlist's shares, by user, as the store holds them.
func shares(t *testing.T, store *Store, id accounts.ID) map[accounts.ID]bool {
	t.Helper()
	p, err := store.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	held := map[accounts.ID]bool{}
	for _, share := range p.Shares {
		held[share.User] = share.CanEdit
	}
	return held
}

// A user a playlist is shared with to edit renames it, closes it and
// changes their own share, kept, lowered to viewing or left out, but
// opens it, shares it and lets anyone edit it never: only its owner does,
// and a change that tries changes nothing. The others' shares, which the
// editor is not told of, stay as they are.
func TestAnEditorChangesItsOwnShareAlone(t *testing.T) {
	t.Parallel()
	store, users := setup(t)
	ctx := t.Context()
	owner, first, second := createUser(t, users, "owner"), createUser(t, users, "first"), createUser(t, users, "second")
	viewer, stranger := createUser(t, users, "viewer"), createUser(t, users, "stranger")
	id, err := store.Create(ctx, Draft{Owner: owner.ID, Name: "Mix"})
	if err != nil {
		t.Fatal(err)
	}
	all := []Share{{User: first.ID, CanEdit: true}, {User: second.ID, CanEdit: true}, {User: viewer.ID}}
	if err := store.Update(ctx, id, Changes{Shares: &all, By: owner.ID}); err != nil {
		t.Fatal(err)
	}
	opened, closed, renamed := true, false, "Renamed"
	for name, c := range map[string]Changes{
		"opening it":                 {OpenAccess: &opened},
		"opening it as it renames":   {OpenAccess: &opened, Name: &renamed},
		"sharing it with a stranger": {Shares: &[]Share{{User: first.ID, CanEdit: true}, {User: stranger.ID}}},
		"letting the viewer edit":    {Shares: &[]Share{{User: first.ID, CanEdit: true}, {User: viewer.ID, CanEdit: true}}},
	} {
		c.By = first.ID
		if err := store.Update(ctx, id, c); !errors.Is(err, ErrOwnerOnly) {
			t.Errorf("the editor %s: %v", name, err)
		}
	}
	if p, _ := store.Get(ctx, id); p.Name != "Mix" || p.OpenAccess || !maps.Equal(shares(t, store, id), map[accounts.ID]bool{first.ID: true, second.ID: true, viewer.ID: false}) {
		t.Fatalf("after refused changes: %q, open %v, shares %v", p.Name, p.OpenAccess, p.Shares)
	}

	// Their own share named alone leaves the others' as they are.
	if err := store.Update(ctx, id, Changes{Name: &renamed, Shares: &[]Share{{User: first.ID, CanEdit: true}}, By: first.ID}); err != nil {
		t.Fatal(err)
	}
	if got := shares(t, store, id); !maps.Equal(got, map[accounts.ID]bool{first.ID: true, second.ID: true, viewer.ID: false}) {
		t.Errorf("after the editor named their own share alone: %v", got)
	}
	// The owner opens it; an editor closes it, and may not open it again.
	if err := store.Update(ctx, id, Changes{OpenAccess: &opened, By: owner.ID}); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(ctx, id, Changes{OpenAccess: &closed, By: first.ID}); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(ctx, id, Changes{OpenAccess: &opened, By: first.ID}); !errors.Is(err, ErrOwnerOnly) {
		t.Errorf("an editor opening it again: %v", err)
	}
	// The second lowers their own share, naming the viewer's as it is.
	if err := store.Update(ctx, id, Changes{Shares: &[]Share{{User: second.ID}, {User: viewer.ID}}, By: second.ID}); err != nil {
		t.Fatal(err)
	}
	// The first leaves it.
	if err := store.Update(ctx, id, Changes{Shares: &[]Share{}, By: first.ID}); err != nil {
		t.Fatal(err)
	}
	if p, _ := store.Get(ctx, id); p.Name != "Renamed" || p.OpenAccess || !maps.Equal(shares(t, store, id), map[accounts.ID]bool{second.ID: false, viewer.ID: false}) {
		t.Errorf("at the end: %q, open %v, shares %v", p.Name, p.OpenAccess, p.Shares)
	}
	// The owner replaces the list whole.
	if err := store.Update(ctx, id, Changes{Shares: &[]Share{{User: stranger.ID, CanEdit: true}}, By: owner.ID}); err != nil {
		t.Fatal(err)
	}
	if got := shares(t, store, id); !maps.Equal(got, map[accounts.ID]bool{stranger.ID: true}) {
		t.Errorf("the owner's list: %v", got)
	}
}

// A share removed while the list is being replaced waits for the
// replacement, under the playlist's lock, and then leaves the list
// replaced: the removal is never lost.
func TestARemovedShareStaysRemovedWhileTheListIsReplaced(t *testing.T) {
	t.Parallel()
	store, users := setup(t)
	ctx := t.Context()
	owner, editor, other := createUser(t, users, "owner"), createUser(t, users, "editor"), createUser(t, users, "other")
	id, err := store.Create(ctx, Draft{Owner: owner.ID, Name: "Mix"})
	if err != nil {
		t.Fatal(err)
	}
	list := []Share{{User: editor.ID, CanEdit: true}, {User: other.ID}}
	if err := store.Update(ctx, id, Changes{Shares: &list, By: owner.ID}); err != nil {
		t.Fatal(err)
	}
	// A replacement under way, as Update makes it: the playlist locked,
	// its shares deleted and written again.
	tx, err := store.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, "SELECT owner_id FROM playlists WHERE id = $1 FOR UPDATE", id); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM playlist_shares WHERE playlist_id = $1", id); err != nil {
		t.Fatal(err)
	}
	if err := setShares(ctx, tx, id, owner.ID, list); err != nil {
		t.Fatal(err)
	}
	removed := make(chan error, 1)
	go func() { removed <- store.RemoveShare(ctx, id, other.ID) }()
	// The removal waits for a lock the replacement holds.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var waiting int
		if err := store.db.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the removal never waited for the replacement")
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
	if got := shares(t, store, id); !maps.Equal(got, map[accounts.ID]bool{editor.ID: true}) {
		t.Errorf("shares once the removal ran: %v", got)
	}
}

func TestEntriesKeepTheirIdentityThroughChanges(t *testing.T) {
	t.Parallel()
	store, users := setup(t)
	owner := createUser(t, users, "owner")
	ctx := t.Context()
	id, err := store.Create(ctx, Draft{Owner: owner.ID, Name: "Mix", Items: []accounts.ID{item(1), item(2), item(1)}})
	if err != nil {
		t.Fatal(err)
	}
	created, _ := store.Get(ctx, id)
	if created.Entries[0].ID == created.Entries[2].ID || created.LastAdded == nil {
		t.Fatalf("a title added twice shares one entry, or the addition is not dated: %+v", created)
	}

	if err := store.Add(ctx, id, []accounts.ID{item(3), item(4)}, 1); err != nil {
		t.Fatal(err)
	}
	if err := store.Add(ctx, id, []accounts.ID{item(5)}, 99); err != nil {
		t.Fatal(err)
	}
	if err := store.Add(ctx, id, []accounts.ID{item(6)}, -3); err != nil {
		t.Fatal(err)
	}
	want := []accounts.ID{item(6), item(1), item(3), item(4), item(2), item(1), item(5)}
	if got := items(t, store, id); !slices.Equal(got, want) {
		t.Fatalf("after insertions: %v, want %v", got, want)
	}

	// Moving the second copy of item 1 first, then removing the first copy,
	// keeps the moved one.
	p, _ := store.Get(ctx, id)
	first, second := p.Entries[1].ID, p.Entries[5].ID
	if err := store.Move(ctx, id, second, p.Entries[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(ctx, id, []accounts.ID{first, item(9)}); err != nil {
		t.Fatal(err)
	}
	want = []accounts.ID{item(1), item(6), item(3), item(4), item(2), item(5)}
	if got := items(t, store, id); !slices.Equal(got, want) {
		t.Fatalf("after a move and a removal: %v, want %v", got, want)
	}
	if p, _ := store.Get(ctx, id); p.Entries[0].ID != second {
		t.Errorf("the moved entry lost its identifier")
	}

	// Moving before nothing puts the entry last; positions stay dense, so
	// a later insertion lands where asked.
	if err := store.Move(ctx, id, second, accounts.ID{}); err != nil {
		t.Fatal(err)
	}
	if err := store.Add(ctx, id, []accounts.ID{item(7)}, 5); err != nil {
		t.Fatal(err)
	}
	want = []accounts.ID{item(6), item(3), item(4), item(2), item(5), item(7), item(1)}
	if got := items(t, store, id); !slices.Equal(got, want) {
		t.Fatalf("after moving last: %v, want %v", got, want)
	}

	if err := store.Update(ctx, id, Changes{Items: &[]accounts.ID{item(8)}}); err != nil {
		t.Fatal(err)
	}
	if got := items(t, store, id); !slices.Equal(got, []accounts.ID{item(8)}) {
		t.Errorf("replaced titles: %v", got)
	}
}

func TestMoveWithinPlaylistWithDuplicateItems(t *testing.T) {
	t.Parallel()
	store, users := setup(t)
	user := createUser(t, users, "owner")
	ctx := t.Context()
	id, e, err := store.CreateWithEntries(ctx, Draft{Owner: user.ID, Name: "Mix", Items: repeated(5, item(1))})
	if err != nil {
		t.Fatal(err)
	}
	move := func(entry, before accounts.ID, order ...int) {
		t.Helper()
		if err := store.Move(ctx, id, entry, before); err != nil {
			t.Fatal(err)
		}
		p, err := store.Get(ctx, id)
		if err != nil || len(p.Entries) != len(order) {
			t.Fatalf("got %d entries after move: %v", len(p.Entries), err)
		}
		for i, original := range order {
			if p.Entries[i].ID != e[original] {
				t.Fatalf("position %d: wanted original entry %d, got %v", i, original, p.Entries[i].ID)
			}
		}
	}
	move(e[0], e[4], 1, 2, 3, 0, 4)
	move(e[3], e[0], 1, 2, 3, 0, 4)
	move(e[1], e[1], 1, 2, 3, 0, 4)
	move(item(9), e[2], 1, 2, 3, 0, 4)
	move(e[2], item(9), 1, 3, 0, 4, 2)
	move(e[4], e[1], 4, 1, 3, 0, 2)
}

// Moving one song by one position should only involve the two entries,
// even on a full playlist where the same song occurs many times.
func BenchmarkMoveAdjacent(b *testing.B) {
	store, users := setup(b)
	owner := createUser(b, users, "owner")
	ctx := b.Context()
	id, entries, err := store.CreateWithEntries(ctx, Draft{Owner: owner.ID, Name: "Mix", Items: repeated(MaxEntries, item(1))})
	if err != nil {
		b.Fatal(err)
	}
	left, right := entries[MaxEntries/2], entries[MaxEntries/2+1]
	b.ReportAllocs()
	for b.Loop() {
		if err := store.Move(ctx, id, right, left); err != nil {
			b.Fatal(err)
		}
		left, right = right, left
	}
	p, err := store.Get(ctx, id)
	if err != nil || len(p.Entries) != MaxEntries || p.Entries[MaxEntries/2].ID != left || p.Entries[MaxEntries/2+1].ID != right {
		b.Fatalf("adjacent entries out of order after %d moves: %v", b.N, err)
	}
}

func TestSharesAndVisibility(t *testing.T) {
	t.Parallel()
	store, users := setup(t)
	owner, guest, other := createUser(t, users, "owner"), createUser(t, users, "guest"), createUser(t, users, "other")
	ctx := t.Context()
	// The owner needs no share, an unknown user gets none, and a user named
	// twice keeps the last.
	id, err := store.Create(ctx, Draft{Owner: owner.ID, Name: "Mix", Shares: []Share{
		{User: owner.ID, CanEdit: true}, {User: item(1)}, {User: guest.ID, CanEdit: true}, {User: guest.ID},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := store.Get(ctx, id)
	if !slices.Equal(p.Shares, []Share{{User: guest.ID}}) {
		t.Fatalf("shares: %+v", p.Shares)
	}
	if !p.Visible(guest.ID) || p.Editable(guest.ID) || p.Visible(other.ID) || !p.Editable(owner.ID) {
		t.Errorf("a read-only share: %+v", p)
	}

	if err := store.SetShare(ctx, id, Share{User: other.ID, CanEdit: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetShare(ctx, id, Share{User: guest.ID, CanEdit: true}); err != nil {
		t.Fatal(err)
	}
	p, _ = store.Get(ctx, id)
	if !slices.Equal(p.Shares, []Share{{User: other.ID, CanEdit: true}, {User: guest.ID, CanEdit: true}}) {
		t.Errorf("a changed share does not come last: %+v", p.Shares)
	}

	// A stranger sees their own watchlist alone, then the open playlist.
	stranger := createUser(t, users, "stranger")
	if lists, _ := store.Visible(ctx, stranger.ID); len(lists) != 1 || !lists[0].Watchlist || lists[0].Owner != stranger.ID {
		t.Errorf("a private playlist is visible to a stranger: %+v", lists)
	}
	if err := store.Update(ctx, id, Changes{OpenAccess: new(true)}); err != nil {
		t.Fatal(err)
	}
	if lists, _ := store.Visible(ctx, stranger.ID); len(lists) != 2 || lists[0].ID != id {
		t.Errorf("an open playlist is not visible to everyone: %+v", lists)
	}

	if err := store.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted playlist: %v", err)
	}
	if err := store.Add(ctx, id, []accounts.ID{item(1)}, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("adding to a deleted playlist: %v", err)
	}
}

// Every user has their watchlist from their creation, under the default
// name, which an empty name brings back; an ordinary playlist keeps the
// name it is given.
func TestEveryUserHasAWatchlistUnderTheDefaultName(t *testing.T) {
	t.Parallel()
	store, users := setup(t)
	ctx := t.Context()
	alice := createUser(t, users, "alice")
	lists, err := store.Visible(ctx, alice.ID)
	if err != nil || len(lists) != 1 || !lists[0].Watchlist || lists[0].Name != "" || lists[0].Owner != alice.ID {
		t.Fatalf("a new user's playlists: %+v %v", lists, err)
	}
	watchlist := lists[0].ID
	name := func(id accounts.ID) string {
		t.Helper()
		p, err := store.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return p.Name
	}
	if err := store.Update(ctx, watchlist, Changes{Name: new("To watch")}); err != nil || name(watchlist) != "To watch" {
		t.Errorf("renamed: %q %v", name(watchlist), err)
	}
	if err := store.Update(ctx, watchlist, Changes{Name: new("")}); err != nil || name(watchlist) != "" {
		t.Errorf("an empty name: %q %v", name(watchlist), err)
	}
	mix, err := store.Create(ctx, Draft{Owner: alice.ID, Name: "Mix"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(ctx, mix, Changes{Name: new("")}); err != nil {
		t.Fatal(err)
	}
	if p, err := store.Get(ctx, mix); err != nil || p.Watchlist || p.Name != "" {
		t.Errorf("an ordinary playlist named empty: %+v %v", p, err)
	}
	if lists, _ := store.Visible(ctx, alice.ID); len(lists) != 2 {
		t.Errorf("one watchlist for each user: %+v", lists)
	}
}
