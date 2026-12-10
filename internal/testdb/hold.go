package testdb

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Hold keeps rows locked for a test, from a connection of its own outside
// the pool, so that the requests that lock or write them wait in the
// database until the test releases them.
type Hold struct {
	t  testing.TB
	tx pgx.Tx
}

// HoldRows locks the rows that query locks, such as SELECT … FOR UPDATE,
// in the database of a pool of Copy, until Release or the end of the test.
func HoldRows(t testing.TB, pool *pgxpool.Pool, query string, args ...any) *Hold {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), CopyURL(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
	return &Hold{t: t, tx: tx}
}

// awaitTimeout bounds AwaitWaiting: a connection that never comes to wait
// fails the test rather than running it to the timeout of go test, with
// room for a busy machine running the tests under the race detector.
const awaitTimeout = 10 * time.Second

// AwaitWaiting returns once done, given how many connections of the
// database wait on a lock, says so, and fails the test when it has not
// within awaitTimeout.
func (h *Hold) AwaitWaiting(done func(waiting int) bool) {
	h.t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.Now().Add(awaitTimeout)
	for {
		// Within the transaction, the activity read is kept unless cleared.
		if _, err := h.tx.Exec(h.t.Context(), "SELECT pg_stat_clear_snapshot()"); err != nil {
			h.t.Fatal(err)
		}
		var waiting int
		if err := h.tx.QueryRow(h.t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			h.t.Fatal(err)
		}
		if done(waiting) {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("after %v, %d connections wait on a lock, not as many as awaited", awaitTimeout, waiting)
		}
		<-ticker.C
	}
}

// Lock locks, in the hold, the rows that query locks too, waiting for them
// as long as another transaction holds them. The hold looks for a deadlock
// only after a minute, so that of a deadlock it closes, the other
// transaction, checking after PostgreSQL's usual second, is the one
// aborted, however late it gets to check on a busy machine.
func (h *Hold) Lock(query string, args ...any) {
	h.t.Helper()
	if _, err := h.tx.Exec(h.t.Context(), "SET LOCAL deadlock_timeout = '1min'"); err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.tx.Exec(h.t.Context(), query, args...); err != nil {
		h.t.Fatal(err)
	}
}

// Release unlocks the rows.
func (h *Hold) Release() {
	h.t.Helper()
	if err := h.tx.Rollback(h.t.Context()); err != nil {
		h.t.Fatal(err)
	}
}
