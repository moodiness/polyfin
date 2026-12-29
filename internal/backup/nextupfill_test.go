package backup

import (
	"log/slog"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/database"
	"github.com/moodiness/polyfin/internal/testdb"
)

// A backup made before Polyfin kept Next Up is migrated once restored,
// which leaves the fill of its Next Up rows pending for the next start
// (see library.Service.FillNextUp); a backup made after a start filled
// them leaves none pending.
func TestARestoreOfABackupBeforeNextUpWasKeptLeavesItsFillPending(t *testing.T) {
	t.Parallel()
	testdb.LockRestores(t)
	r := newRestoring(t)
	ctx := t.Context()
	if _, err := r.pool.Exec(ctx, `DROP TABLE next_up_fill, next_up_series;
		DELETE FROM schema_migrations WHERE name IN ('next_up_series', 'next_up_seasons')`); err != nil {
		t.Fatal(err)
	}
	older := r.backUp(t, time.Date(2026, 10, 1, 4, 0, 0, 0, time.Local))
	if err := database.Migrate(ctx, r.pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	// A start filled the rows.
	if _, err := r.pool.Exec(ctx, `DELETE FROM next_up_fill`); err != nil {
		t.Fatal(err)
	}
	newer := r.backUp(t, time.Date(2026, 10, 2, 4, 0, 0, 0, time.Local))
	for i, c := range []struct {
		name    string
		pending int
	}{{older, 1}, {newer, 0}} {
		plan, err := r.service.Prepare(ctx, nil, c.name)
		if err != nil {
			t.Fatal(err)
		}
		r.service.now = func() time.Time { return time.Date(2026, 10, 3+i, 4, 0, 0, 0, time.Local) }
		r.restore(t, plan, false)
		if n := r.count(t, "SELECT count(*) FROM next_up_fill WHERE pending"); n != c.pending {
			t.Errorf("%s restored: %d fills pending, want %d", c.name, n, c.pending)
		}
		if n := r.count(t, "SELECT count(season_keys) FROM next_up_series"); n != 0 {
			t.Errorf("%s restored: unexpected season keys", c.name)
		}
	}
}
