package accounts

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/testdb"
)

// A deletion that holds the user and waits for a lock another transaction
// holds, which then waits for the user, is the one PostgreSQL aborts, its
// deadlock check running first. It deletes the user on its next attempt,
// and runs its leavers' after-hooks once, those of that attempt: not the
// one a leaver told before the deadlock returned.
func TestDeletingAUserTriesAgainAfterADeadlock(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	bob := mustCreate(t, store, NewUser{Name: "bob", Password: "correct horse"})
	const held = 7310429 // the advisory lock the other transaction holds
	var attempts, after atomic.Int32
	store.OnDelete(func(context.Context, pgx.Tx, ID) (func(), error) {
		attempts.Add(1)
		return func() { after.Add(1) }, nil
	})
	var blocked atomic.Bool
	store.OnDelete(func(ctx context.Context, tx pgx.Tx, _ ID) (func(), error) {
		if blocked.Swap(true) {
			return nil, nil
		}
		_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", held)
		return nil, err
	})
	other := testdb.HoldRows(t, store.db, "SELECT pg_advisory_xact_lock($1)", held)
	deleted := make(chan error, 1)
	go func() { deleted <- store.DeleteUser(ctx, bob.ID) }()
	other.AwaitWaiting(func(waiting int) bool { return waiting == 1 })
	// The other transaction waits for the user after the deletion waits.
	other.Lock("SELECT FROM users WHERE id = $1 FOR UPDATE", bob.ID)
	other.Release()
	if err := <-deleted; err != nil {
		t.Fatalf("deleting: %v", err)
	}
	var exists bool
	if err := store.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)", bob.ID).Scan(&exists); err != nil || exists {
		t.Fatalf("user left: %v, %v", exists, err)
	}
	if attempts.Load() != 2 || after.Load() != 1 {
		t.Errorf("leaver told %d times, after-hooks run %d times; want 2 and 1", attempts.Load(), after.Load())
	}
}
