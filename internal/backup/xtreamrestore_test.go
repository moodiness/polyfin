package backup

import (
	"log/slog"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/database"
	"github.com/moodiness/polyfin/internal/testdb"
)

// A backup made before the Xtream API restores migrated: the playlist
// links it holds are kept, the Xtream sign-ins made since are gone, and
// so are the numbers given to Xtream apps since, which they get again.
func TestARestoreFromBeforeXtreamSignInsIsMigrated(t *testing.T) {
	t.Parallel()
	testdb.LockRestores(t)
	r := newRestoring(t)
	ctx := t.Context()
	r.addUser(t, "member")
	if _, err := r.pool.Exec(ctx, `UPDATE users SET live_tv = true, iptv_playlists = true WHERE name = 'member';
		INSERT INTO app_links (user_id, kind, name, secret_hash)
		SELECT id, 'iptv', 'Box', decode(repeat('ab', 32), 'hex') FROM users WHERE name = 'member'`); err != nil {
		t.Fatal(err)
	}
	// The schema before the Xtream API, Polyfin 0.104.0's.
	if _, err := r.pool.Exec(ctx, `DROP TABLE xtream_ids;
		ALTER TABLE app_links DROP CONSTRAINT app_links_user_name_check, DROP COLUMN user_name,
			DROP CONSTRAINT app_links_kind_check, ADD CONSTRAINT app_links_kind_check CHECK (kind IN ('iptv', 'stremio', 'subsonic'));
		DELETE FROM schema_migrations WHERE name = 'xtream_apps'`); err != nil {
		t.Fatal(err)
	}
	old := r.backUp(t, time.Date(2026, 12, 1, 4, 0, 0, 0, time.Local))
	if err := database.Migrate(ctx, r.pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `INSERT INTO app_links (user_id, kind, name, secret_hash, user_name)
		SELECT id, 'xtream', 'Phone', decode(repeat('cd', 32), 'hex'), 'abcdefgh' FROM users WHERE name = 'member';
		INSERT INTO xtream_ids (item_id) VALUES (gen_random_uuid())`); err != nil {
		t.Fatal(err)
	}
	plan, err := r.service.Prepare(ctx, nil, old)
	if err != nil {
		t.Fatal(err)
	}
	r.service.now = func() time.Time { return time.Date(2026, 12, 2, 4, 0, 0, 0, time.Local) }
	r.restore(t, plan, false)
	if n := r.count(t, "SELECT count(*) FROM schema_migrations WHERE name = 'xtream_apps'"); n != 1 {
		t.Error("the restored database was not migrated")
	}
	if n := r.count(t, "SELECT count(*) FROM app_links WHERE kind = 'iptv' AND user_name IS NULL"); n != 1 {
		t.Errorf("the playlist links after the restore: %d", n)
	}
	if n := r.count(t, "SELECT count(*) FROM app_links WHERE kind = 'xtream'"); n != 0 {
		t.Errorf("the Xtream sign-ins after the restore: %d", n)
	}
	if n := r.count(t, "SELECT count(*) FROM xtream_ids"); n != 0 {
		t.Errorf("the numbers given to Xtream apps after the restore: %d", n)
	}
}
