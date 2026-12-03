package backup

import (
	"log/slog"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/database"
	"github.com/moodiness/polyfin/internal/secrets"
	"github.com/moodiness/polyfin/internal/testdb"
)

// A backup made before the Subsonic apps restores and is migrated: its
// IPTV links come back, the app passwords made since are gone, and the
// apps are off again. App passwords a backup holds sealed with another
// key are flagged as such.
func TestABackupFromBeforeSubsonicAppsRestores(t *testing.T) {
	t.Parallel()
	testdb.LockRestores(t)
	r := newRestoring(t)
	ctx := t.Context()
	// The schema before the Subsonic apps: their migration undone.
	if _, err := r.pool.Exec(ctx, `DROP TABLE subsonic_play_queues;
		DROP INDEX local_tracks_album_names, local_tracks_album_artists, items_kept_music, app_links_subsonic_secret;
		ALTER TABLE app_links DROP CONSTRAINT app_links_password_check, DROP COLUMN password,
			DROP CONSTRAINT app_links_kind_check, ADD CONSTRAINT app_links_kind_check CHECK (kind IN ('iptv', 'stremio'));
		ALTER TABLE settings DROP COLUMN subsonic_apps;
		ALTER TABLE users DROP COLUMN subsonic_apps;
		ALTER TABLE user_groups DROP COLUMN subsonic_apps;
		DELETE FROM schema_migrations WHERE name = 'subsonic_apps'`); err != nil {
		t.Fatal(err)
	}
	var user string
	if err := r.pool.QueryRow(ctx, "INSERT INTO users (name, password_hash) VALUES ('alex', 'x') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, "INSERT INTO app_links (user_id, kind, name, secret_hash) VALUES ($1, 'iptv', 'Box', decode(repeat('ab', 32), 'hex'))",
		user); err != nil {
		t.Fatal(err)
	}
	old := r.backUp(t, time.Date(2026, 10, 1, 4, 0, 0, 0, time.Local))
	if err := database.Migrate(ctx, r.pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE settings SET subsonic_apps = true; UPDATE users SET subsonic_apps = true`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `INSERT INTO app_links (user_id, kind, name, secret_hash, password)
		VALUES ($1, 'subsonic', 'Car', decode(repeat('cd', 32), 'hex'), $2)`, user, r.service.cfg.Secrets.Seal("app password")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, "INSERT INTO subsonic_play_queues (user_id, songs) VALUES ($1, '{}')", user); err != nil {
		t.Fatal(err)
	}

	plan, err := r.service.Prepare(ctx, nil, old)
	if err != nil || plan.UnreadableCount() != 0 {
		t.Fatalf("prepared: %+v %v", plan, err)
	}
	r.service.now = func() time.Time { return time.Date(2026, 10, 2, 4, 0, 0, 0, time.Local) }
	r.restore(t, plan, false)
	if n := r.count(t, "SELECT count(*) FROM schema_migrations WHERE name = 'subsonic_apps'"); n != 1 {
		t.Error("the restored database was not migrated")
	}
	if n := r.count(t, "SELECT count(*) FROM app_links WHERE kind = 'iptv' AND name = 'Box' AND password IS NULL"); n != 1 {
		t.Error("the backup's IPTV link is not back")
	}
	if n := r.count(t, "SELECT count(*) FROM app_links WHERE kind = 'subsonic'"); n != 0 {
		t.Errorf("app passwords made since the backup: %d", n)
	}
	if n := r.count(t, "SELECT count(*) FROM subsonic_play_queues"); n != 0 {
		t.Errorf("play queues saved since the backup: %d", n)
	}
	if n := r.count(t, `SELECT (SELECT count(*) FROM settings WHERE subsonic_apps) + (SELECT count(*) FROM users WHERE subsonic_apps)`); n != 0 {
		t.Error("the Subsonic apps are on after the restore")
	}

	// An app password sealed with another key.
	other := newBox(t, []byte("fedcba9876543210fedcba9876543210"))
	if _, err := r.pool.Exec(ctx, `INSERT INTO app_links (user_id, kind, name, secret_hash, password)
		VALUES ((SELECT id FROM users WHERE name = 'alex'), 'subsonic', 'Car', decode(repeat('cd', 32), 'hex'), $1)`, other.Seal("app password")); err != nil {
		t.Fatal(err)
	}
	sealed := r.backUp(t, time.Date(2026, 10, 3, 4, 0, 0, 0, time.Local))
	plan, err = r.service.Prepare(ctx, nil, sealed)
	if err != nil || plan.UnreadableCount() != 1 || plan.Unreadable[secrets.KindAppPassword] != 1 {
		t.Errorf("an app password of another key: %+v %v", plan.Unreadable, err)
	}
}
