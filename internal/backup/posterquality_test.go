package backup

import (
	"log/slog"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/database"
	"github.com/moodiness/polyfin/internal/testdb"
)

// A backup made before the quality badges over posters came is restored
// with the badges it had, and the quality badges as a new server has
// them: none, at the first place, in the first style.
func TestARestoreOfABackupBeforeQualityBadgesDrawsNone(t *testing.T) {
	t.Parallel()
	testdb.LockRestores(t)
	r := newRestoring(t)
	ctx := t.Context()
	if _, err := r.pool.Exec(ctx, `ALTER TABLE settings DROP COLUMN poster_quality, DROP COLUMN poster_quality_place,
			DROP COLUMN poster_quality_style;
		DELETE FROM schema_migrations WHERE name = 'poster_quality_badges';
		UPDATE settings SET poster_badges = true, poster_badge_size = 'large'`); err != nil {
		t.Fatal(err)
	}
	old := r.backUp(t, time.Date(2026, 12, 1, 4, 0, 0, 0, time.Local))
	if err := database.Migrate(ctx, r.pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE settings SET poster_quality = '{4k,atmos}', poster_quality_place = 'bottom-right',
		poster_quality_style = 'band', poster_badges = false`); err != nil {
		t.Fatal(err)
	}
	plan, err := r.service.Prepare(ctx, nil, old)
	if err != nil {
		t.Fatal(err)
	}
	r.service.now = func() time.Time { return time.Date(2026, 12, 2, 4, 0, 0, 0, time.Local) }
	r.restore(t, plan, false)
	if n := r.count(t, "SELECT count(*) FROM schema_migrations WHERE name = 'poster_quality_badges'"); n != 1 {
		t.Error("the restored database was not migrated")
	}
	if n := r.count(t, `SELECT count(*) FROM settings WHERE poster_badges AND poster_badge_size = 'large' AND poster_quality = '{}'
		AND poster_quality_place = 'bottom-left' AND poster_quality_style = 'pills'`); n != 1 {
		t.Error("the restored settings are not the backup's, with no quality badge")
	}
}
