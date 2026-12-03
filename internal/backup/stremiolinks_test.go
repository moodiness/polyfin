package backup

import (
	"log/slog"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/database"
	"github.com/moodiness/polyfin/internal/testdb"
)

// A backup made before the links of Stremio apps restores with the Stremio
// addon off for the server, each user and each group, the links of IPTV
// apps it holds kept, and the links of Stremio apps made since gone.
func TestARestoreFromBeforeStremioLinksIsMigrated(t *testing.T) {
	t.Parallel()
	testdb.LockRestores(t)
	r := newRestoring(t)
	ctx := t.Context()
	r.addUser(t, "member")
	if _, err := r.pool.Exec(ctx, `INSERT INTO user_groups (name) VALUES ('family');
		INSERT INTO app_links (user_id, kind, name, secret_hash)
		SELECT id, 'iptv', 'Box', decode(repeat('ab', 32), 'hex') FROM users WHERE name = 'member'`); err != nil {
		t.Fatal(err)
	}
	// The schema before the links of Stremio apps.
	if _, err := r.pool.Exec(ctx, `ALTER TABLE settings DROP COLUMN stremio_addon;
		ALTER TABLE users DROP COLUMN stremio_addon;
		ALTER TABLE user_groups DROP COLUMN stremio_addon;
		ALTER TABLE app_links DROP CONSTRAINT app_links_kind_check, ADD CONSTRAINT app_links_kind_check CHECK (kind IN ('iptv'));
		DELETE FROM schema_migrations WHERE name = 'stremio_addon_links'`); err != nil {
		t.Fatal(err)
	}
	old := r.backUp(t, time.Date(2026, 12, 1, 4, 0, 0, 0, time.Local))
	if err := database.Migrate(ctx, r.pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE settings SET stremio_addon = true; UPDATE users SET stremio_addon = true;
		UPDATE user_groups SET stremio_addon = true;
		INSERT INTO app_links (user_id, kind, name, secret_hash)
		SELECT id, 'stremio', 'Phone', decode(repeat('cd', 32), 'hex') FROM users WHERE name = 'member'`); err != nil {
		t.Fatal(err)
	}
	plan, err := r.service.Prepare(ctx, nil, old)
	if err != nil {
		t.Fatal(err)
	}
	r.service.now = func() time.Time { return time.Date(2026, 12, 2, 4, 0, 0, 0, time.Local) }
	r.restore(t, plan, false)
	if n := r.count(t, "SELECT count(*) FROM schema_migrations WHERE name = 'stremio_addon_links'"); n != 1 {
		t.Error("the restored database was not migrated")
	}
	if n := r.count(t, `SELECT (SELECT count(*) FROM settings WHERE stremio_addon) + (SELECT count(*) FROM users WHERE stremio_addon)
		+ (SELECT count(*) FROM user_groups WHERE stremio_addon)`); n != 0 {
		t.Errorf("the addon is on for %d after the restore", n)
	}
	if n := r.count(t, "SELECT count(*) FROM app_links WHERE kind = 'iptv'"); n != 1 {
		t.Errorf("the IPTV app's links after the restore: %d", n)
	}
	if n := r.count(t, "SELECT count(*) FROM app_links WHERE kind = 'stremio'"); n != 0 {
		t.Errorf("the Stremio app's links after the restore: %d", n)
	}
}
