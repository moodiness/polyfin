package backup

import (
	"log/slog"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/database"
	"github.com/moodiness/polyfin/internal/testdb"
)

// A backup made before playlist imports is migrated once restored: the
// imports and Spotify connections made since are gone, its playlists and
// music folders' songs stay, without ISRC, and no Spotify app is saved.
func TestARestoreOfABackupBeforePlaylistImports(t *testing.T) {
	t.Parallel()
	testdb.LockRestores(t)
	r := newRestoring(t)
	ctx := t.Context()
	if _, err := r.pool.Exec(ctx, `DROP TABLE playlist_import_entries, playlist_imports, spotify_connections;
		ALTER TABLE local_tracks DROP COLUMN isrc;
		ALTER TABLE settings DROP COLUMN spotify_client_id, DROP COLUMN spotify_client_secret;
		DELETE FROM schema_migrations WHERE name = 'playlist_imports';
		INSERT INTO users (name, password_hash) VALUES ('alex', 'x');
		INSERT INTO playlists (owner_id, name) SELECT id, 'Morning' FROM users WHERE name = 'alex'`); err != nil {
		t.Fatal(err)
	}
	old := r.backUp(t, time.Date(2026, 11, 1, 4, 0, 0, 0, time.Local))
	if err := database.Migrate(ctx, r.pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE settings SET spotify_client_id = 'app';
		INSERT INTO spotify_connections (user_id, refresh_token) SELECT id, 'token' FROM users WHERE name = 'alex';
		INSERT INTO playlist_imports (user_id, source, source_ref, name, state)
		SELECT id, 'listenbrainz', 'x', 'Evening', 'ready' FROM users WHERE name = 'alex'`); err != nil {
		t.Fatal(err)
	}
	plan, err := r.service.Prepare(ctx, nil, old)
	if err != nil {
		t.Fatal(err)
	}
	r.service.now = func() time.Time { return time.Date(2026, 11, 2, 4, 0, 0, 0, time.Local) }
	r.restore(t, plan, false)
	if n := r.count(t, "SELECT count(*) FROM schema_migrations WHERE name = 'playlist_imports'"); n != 1 {
		t.Fatal("the restored database was not migrated")
	}
	if n := r.count(t, "SELECT count(*) FROM playlist_imports") + r.count(t, "SELECT count(*) FROM spotify_connections"); n != 0 {
		t.Errorf("%d imports and connections after the restore", n)
	}
	if n := r.count(t, "SELECT count(*) FROM playlists WHERE name = 'Morning'"); n != 1 {
		t.Error("the playlist backed up is gone")
	}
	if n := r.count(t, "SELECT count(*) FROM settings WHERE spotify_client_id = ''"); n != 1 {
		t.Error("a Spotify app after the restore")
	}
}
