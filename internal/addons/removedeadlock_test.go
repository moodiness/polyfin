package addons

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/testdb"
)

// A removal that holds the addon and waits, in its cleanup, for a lock
// another transaction holds, which then waits for the addon, is the one
// PostgreSQL aborts, its deadlock check running first. It removes the
// addon on its next attempt, and runs the after of that attempt's cleanup
// only.
func TestRemovingTriesAgainAfterADeadlock(t *testing.T) {
	t.Parallel()
	store, _ := newStore(t)
	ctx := t.Context()
	installed, err := store.Install(ctx, Shared(), newFakeAddon(t, catalogs("movie", 1)).url("a"), false)
	if err != nil {
		t.Fatal(err)
	}
	const held = 7310430 // the advisory lock the other transaction holds
	var attempts, after atomic.Int32
	store.SetCleanup(func(ctx context.Context, tx pgx.Tx, _ Addon) (func(), error) {
		if attempts.Add(1) == 1 {
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", held); err != nil {
				return nil, err
			}
		}
		return func() { after.Add(1) }, nil
	})
	other := testdb.HoldRows(t, store.db, "SELECT pg_advisory_xact_lock($1)", held)
	type result struct {
		removed Addon
		err     error
	}
	removing := make(chan result, 1)
	go func() {
		removed, err := store.Remove(ctx, Shared(), installed.ID)
		removing <- result{removed, err}
	}()
	other.AwaitWaiting(func(waiting int) bool { return waiting == 1 })
	// The other transaction waits for the addon after the removal waits.
	other.Lock("SELECT FROM addons WHERE id = $1 FOR UPDATE", installed.ID)
	other.Release()
	r := <-removing
	if r.err != nil || r.removed.ID != installed.ID {
		t.Fatalf("removing: %v, removed %v", r.err, r.removed.ID)
	}
	var exists bool
	if err := store.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM addons WHERE id = $1)", installed.ID).Scan(&exists); err != nil || exists {
		t.Fatalf("addon left: %v, %v", exists, err)
	}
	if attempts.Load() != 2 || after.Load() != 1 {
		t.Errorf("cleanup run %d times, its after %d times; want 2 and 1", attempts.Load(), after.Load())
	}
}
