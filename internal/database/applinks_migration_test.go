package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// The migration leaves the playlists for IPTV apps off on a server that
// had users and groups, for the server, each user and each group, and
// keeps a link while its user lasts.
func TestAppLinksMigrationLeavesPlaylistsOff(t *testing.T) {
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
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "app_links" })
	if at < 0 {
		t.Fatal("no app_links migration")
	}
	if err := migrate(ctx, pool, migrations[:at]); err != nil {
		t.Fatal(err)
	}
	var user, group string
	if err := pool.QueryRow(ctx, "INSERT INTO users (name, password_hash, live_tv) VALUES ('member', 'x', true) RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO user_groups (name) VALUES ('family') RETURNING id").Scan(&group); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var server, member, family bool
	if err := pool.QueryRow(ctx, `SELECT s.iptv_playlists, u.iptv_playlists, g.iptv_playlists FROM settings s, users u, user_groups g
		WHERE u.id = $1 AND g.id = $2`, user, group).Scan(&server, &member, &family); err != nil {
		t.Fatal(err)
	}
	if server || member || family {
		t.Errorf("on after the upgrade: server %v, user %v, group %v", server, member, family)
	}
	for _, bad := range []string{
		"INSERT INTO app_links (user_id, kind, name, secret_hash) VALUES ($1, 'xtream', 'Box', decode(repeat('ab', 32), 'hex'))",
		"INSERT INTO app_links (user_id, kind, name, secret_hash) VALUES ($1, 'iptv', '', decode(repeat('ab', 32), 'hex'))",
		"INSERT INTO app_links (user_id, kind, name, secret_hash) VALUES ($1, 'iptv', 'Box', decode('ab', 'hex'))",
	} {
		if _, err := pool.Exec(ctx, bad, user); err == nil {
			t.Errorf("kept: %s", bad)
		}
	}
	if _, err := pool.Exec(ctx, "INSERT INTO app_links (user_id, kind, name, secret_hash) VALUES ($1, 'iptv', 'Box', decode(repeat('ab', 32), 'hex'))",
		user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM users WHERE id = $1", user); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM app_links").Scan(&left); err != nil || left != 0 {
		t.Errorf("links left after their user: %d %v", left, err)
	}
}
