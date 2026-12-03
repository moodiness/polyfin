package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// A database of Polyfin 0.102.0, whose last migration is iptv_rtsp_tuners,
// upgrades with the Subsonic apps off for the server, each user and each
// group; app links may then be app passwords, which alone keep a
// password, and a user's play queue goes with them.
func TestSubsonicAppsMigrationUpgradesFrom0102(t *testing.T) {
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
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "iptv_rtsp_tuners" })
	if at < 0 {
		t.Fatal("no iptv_rtsp_tuners migration")
	}
	if err := migrate(ctx, pool, migrations[:at+1]); err != nil {
		t.Fatal(err)
	}
	var user, group string
	if err := pool.QueryRow(ctx, "INSERT INTO users (name, password_hash, is_administrator) VALUES ('root', 'x', true) RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO user_groups (name) VALUES ('family') RETURNING id").Scan(&group); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var server, root, family bool
	if err := pool.QueryRow(ctx, `SELECT s.subsonic_apps, u.subsonic_apps, g.subsonic_apps FROM settings s, users u, user_groups g
		WHERE u.id = $1 AND g.id = $2`, user, group).Scan(&server, &root, &family); err != nil {
		t.Fatal(err)
	}
	if server || root || family {
		t.Errorf("on after the upgrade: server %v, administrator %v, group %v", server, root, family)
	}
	const link = "INSERT INTO app_links (user_id, kind, name, secret_hash, password) VALUES ($1, $2, 'Car', decode(repeat('ab', 32), 'hex'), $3)"
	for _, bad := range [][2]any{{"subsonic", nil}, {"subsonic", ""}, {"iptv", "sealed"}, {"stremio", "sealed"}, {"other", nil}} {
		if _, err := pool.Exec(ctx, link, user, bad[0], bad[1]); err == nil {
			t.Errorf("kept a %v link with password %v", bad[0], bad[1])
		}
	}
	for _, good := range [][2]any{{"subsonic", "sealed"}, {"iptv", nil}, {"stremio", nil}} {
		if _, err := pool.Exec(ctx, link, user, good[0], good[1]); err != nil {
			t.Errorf("a %v link: %v", good[0], err)
		}
	}
	if _, err := pool.Exec(ctx, "INSERT INTO subsonic_play_queues (user_id, songs, position_ms) VALUES ($1, $2, -1)", user, []string{}); err == nil {
		t.Error("kept a play queue before its start")
	}
	if _, err := pool.Exec(ctx, "INSERT INTO subsonic_play_queues (user_id, songs, changed_by) VALUES ($1, ARRAY[gen_random_uuid()], 'Car')",
		user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM users WHERE id = $1", user); err != nil {
		t.Fatal(err)
	}
	var links, queues int
	if err := pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM app_links), (SELECT count(*) FROM subsonic_play_queues)").Scan(&links, &queues); err != nil ||
		links != 0 || queues != 0 {
		t.Errorf("left after their user: %d links, %d play queues, %v", links, queues, err)
	}
}
