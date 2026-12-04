package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// Upgrading a server of Polyfin 0.103.0, whose last migration was
// next_up_series, keeps its playlists and music folders' songs, which
// have no ISRC until read again, offers Spotify to no one, and holds no
// playlist import; a file's import cannot follow its source.
func TestPlaylistImportsMigrationUpgradesAServerOf0103(t *testing.T) {
	t.Parallel()
	pool := testdb.Empty(t)
	ctx := t.Context()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	released := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "next_up_series" })
	if released < 0 || !slices.ContainsFunc(migrations[released:], func(m migration) bool { return m.name == "playlist_imports" }) {
		t.Fatal("no next_up_series migration before playlist_imports")
	}
	if err := migrate(ctx, pool, migrations[:released+1]); err != nil {
		t.Fatal(err)
	}
	var user, playlist, folder string
	if err := pool.QueryRow(ctx, "INSERT INTO users (name, password_hash) VALUES ('alex', 'x') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO playlists (owner_id, name) VALUES ($1, 'Morning') RETURNING id", user).Scan(&playlist); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO playlist_entries (playlist_id, item_id, position) VALUES ($1, gen_random_uuid(), 0)", playlist); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO addons (kind, manifest_url, manifest, position) VALUES ('local', '/music', '{}', 0) RETURNING id`).
		Scan(&folder); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO local_folders (addon_id, kind) VALUES ($1, 'music')", folder); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO local_tracks (addon_id, path, size, modified, title) VALUES ($1, 'a.flac', 1, now(), 'Paper Lanterns')`,
		folder); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var entries, imports, connections int
	var isrc, clientID, secret string
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM playlist_entries WHERE playlist_id = $1),
			(SELECT count(*) FROM playlist_imports), (SELECT count(*) FROM spotify_connections),
			(SELECT isrc FROM local_tracks), s.spotify_client_id, s.spotify_client_secret FROM settings s`, playlist).
		Scan(&entries, &imports, &connections, &isrc, &clientID, &secret); err != nil {
		t.Fatal(err)
	}
	if entries != 1 || imports != 0 || connections != 0 || isrc != "" || clientID != "" || secret != "" {
		t.Errorf("after the upgrade: %d entries, %d imports, %d connections, ISRC %q, Spotify %q %q", entries, imports, connections, isrc,
			clientID, secret)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO playlist_imports (user_id, source, name, follow) VALUES ($1, 'file', 'Morning', 'daily')`,
		user); err == nil {
		t.Error("a file's import follows its source")
	}
	var id string
	if err := pool.QueryRow(ctx, `INSERT INTO playlist_imports (user_id, source, source_ref, name, playlist_id, follow, state)
		VALUES ($1, 'listenbrainz', 'x', 'Morning', $2, 'weekly', 'saved') RETURNING id`, user, playlist).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM playlists WHERE id = $1", playlist); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM playlist_imports").Scan(&left); err != nil || left != 0 {
		t.Errorf("the import of a deleted playlist: %d %v", left, err)
	}
}
