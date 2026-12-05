package library

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// The second read of the kept titles stops in the database at its bound:
// a search past it finds no kept title and fails nothing, no backend
// still runs the read once it returned, and the connection it ran on
// stays the pool's, as a context's deadline would close it. The log
// names the bound that stopped it.
func TestTheSecondReadOfKeptTitlesStopsInTheDatabase(t *testing.T) {
	t.Parallel()
	e := newSearchEnv(t)
	ctx := t.Context()
	if _, err := e.service.db.Exec(ctx, `INSERT INTO items (id, key, kind, data)
		SELECT gen_random_uuid(), 'movie|kept' || i, 'movie',
			jsonb_set(jsonb_set(seed.data, '{meta,name}', to_jsonb('Harbor Velmor ' || i)), '{meta,id}', to_jsonb('tt' || (2000000 + i)))
		FROM (SELECT data FROM items WHERE kind = 'movie' AND data ? 'addon' LIMIT 1) AS seed, generate_series(1, 20000) AS i`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.db.Exec(ctx, "ANALYZE items"); err != nil {
		t.Fatal(err)
	}
	watch := e.service.db
	config := watch.Config()
	config.MaxConns = 1
	one, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(one.Close)
	e.service.db = one
	log := &lockedBuffer{}
	e.service.logger = slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.service.storedNear = time.Millisecond
	v, err := e.service.view(ctx, e.admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.storedTitles(ctx, v, "harbor", []Kind{KindMovie}, 10, false); err != nil {
		t.Fatal(err)
	}
	made := one.Stat().NewConnsCount()
	// Held by no name as typed, its two long words are read nearly.
	found, err := e.service.storedTitles(ctx, v, "quillbornes harborages", []Kind{KindMovie}, 10, false)
	if err != nil || len(found) != 0 {
		t.Fatalf("past its bound: %d found, %v", len(found), err)
	}
	if !strings.Contains(log.String(), "ran past its bound") || !strings.Contains(log.String(), "bound=1ms") {
		t.Errorf("the log does not name the bound that stopped the read: %s", log)
	}
	var running int
	if err := watch.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND state = 'active' AND query LIKE '%LIKE ANY%' AND pid <> pg_backend_pid()`).Scan(&running); err != nil {
		t.Fatal(err)
	}
	if running != 0 {
		t.Errorf("%d backends still run the read", running)
	}
	// The connection serves the next search: no other is made for it.
	if found, err := e.service.storedTitles(ctx, v, "harbor", []Kind{KindMovie}, 10, false); err != nil || len(found) == 0 {
		t.Errorf("the next search: %d found, %v", len(found), err)
	}
	if got := one.Stat().NewConnsCount(); got != made {
		t.Errorf("the pool made %d connections after the read", got-made)
	}
}
