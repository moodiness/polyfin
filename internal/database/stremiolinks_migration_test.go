package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// An upgrade from Polyfin 0.102.0, whose last migration came before the app
// links, leaves the Stremio addon off for the server, each user and each
// group; a link for IPTV apps made before it stays, and links may be of
// the stremio kind, of no other new kind.
func TestStremioLinksMigrationLeavesTheAddonOff(t *testing.T) {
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
	links := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "app_links" })
	stremio := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "stremio_addon_links" })
	if links < 0 || stremio < links {
		t.Fatalf("migrations app_links %d, stremio_addon_links %d", links, stremio)
	}
	// Polyfin 0.102.0's database, with a user and a group.
	if err := migrate(ctx, pool, migrations[:links]); err != nil {
		t.Fatal(err)
	}
	var user, group string
	if err := pool.QueryRow(ctx, "INSERT INTO users (name, password_hash, live_tv) VALUES ('member', 'x', true) RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO user_groups (name) VALUES ('family') RETURNING id").Scan(&group); err != nil {
		t.Fatal(err)
	}
	// Then the link of an IPTV app, as the next version makes them.
	if err := migrate(ctx, pool, migrations[:stremio]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO app_links (user_id, kind, name, secret_hash) VALUES ($1, 'iptv', 'Box', decode(repeat('ab', 32), 'hex'))",
		user); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var server, member, family bool
	if err := pool.QueryRow(ctx, `SELECT s.stremio_addon, u.stremio_addon, g.stremio_addon FROM settings s, users u, user_groups g
		WHERE u.id = $1 AND g.id = $2`, user, group).Scan(&server, &member, &family); err != nil {
		t.Fatal(err)
	}
	if server || member || family {
		t.Errorf("on after the upgrade: server %v, user %v, group %v", server, member, family)
	}
	var kept int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM app_links WHERE kind = 'iptv'").Scan(&kept); err != nil || kept != 1 {
		t.Errorf("the IPTV app's link after the upgrade: %d %v", kept, err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO app_links (user_id, kind, name, secret_hash) VALUES ($1, 'stremio', 'Phone', decode(repeat('ab', 32), 'hex'))",
		user); err != nil {
		t.Errorf("a link of the stremio kind: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO app_links (user_id, kind, name, secret_hash) VALUES ($1, 'xtream', 'Box', decode(repeat('ab', 32), 'hex'))",
		user); err == nil {
		t.Error("a link of an unknown kind was kept")
	}
}
