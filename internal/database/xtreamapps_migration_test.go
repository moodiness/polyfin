package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// An upgrade from the database before it, Polyfin 0.104.0's with its links
// for IPTV, Stremio and Subsonic apps, keeps those links, without a user
// name; links may be Xtream sign-ins, each with a user name of its own, and
// of no other new kind; the numbers Xtream apps name items by start empty,
// one per item.
func TestXtreamAppsMigrationKeepsThePlaylistLinks(t *testing.T) {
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
	xtream := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "xtream_apps" })
	links := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "app_links" })
	if links < 0 || xtream < links {
		t.Fatalf("migrations app_links %d, xtream_apps %d", links, xtream)
	}
	// The database before it, with a link of each earlier kind.
	if err := migrate(ctx, pool, migrations[:xtream]); err != nil {
		t.Fatal(err)
	}
	var user string
	if err := pool.QueryRow(ctx, "INSERT INTO users (name, password_hash, live_tv, iptv_playlists) VALUES ('member', 'x', true, true) RETURNING id").
		Scan(&user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO app_links (user_id, kind, name, secret_hash) VALUES ($1, 'iptv', 'Box', decode(repeat('ab', 32), 'hex'))",
		user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO app_links (user_id, kind, name, secret_hash, password) VALUES
		($1, 'stremio', 'Box', decode(repeat('ef', 32), 'hex'), NULL),
		($1, 'subsonic', 'Box', decode(repeat('12', 32), 'hex'), 'abcdefghjkmnpqrs')`, user); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var kept int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM app_links WHERE kind IN ('iptv', 'stremio', 'subsonic') AND user_name IS NULL").Scan(&kept); err != nil || kept != 3 {
		t.Errorf("the links after the upgrade: %d %v", kept, err)
	}
	insert := "INSERT INTO app_links (user_id, kind, name, secret_hash, user_name) VALUES ($1, $2, 'Box', decode(repeat('cd', 32), 'hex'), $3)"
	if _, err := pool.Exec(ctx, insert, user, "xtream", "abcdefgh"); err != nil {
		t.Fatalf("an Xtream sign-in: %v", err)
	}
	for _, bad := range []struct {
		what           string
		kind, userName any
	}{
		{"an Xtream sign-in without a user name", "xtream", nil},
		{"an Xtream sign-in with an empty user name", "xtream", ""},
		{"a user name taken", "xtream", "abcdefgh"},
		{"a playlist link with a user name", "iptv", "ijkmnpqr"},
		{"another kind", "other", "stuvwxyz"},
	} {
		if _, err := pool.Exec(ctx, insert, user, bad.kind, bad.userName); err == nil {
			t.Errorf("kept: %s", bad.what)
		}
	}
	item := "8d7c6b5a-4f3e-4d2c-8b1a-0f9e8d7c6b5a"
	var first, again int
	if err := pool.QueryRow(ctx, "INSERT INTO xtream_ids (item_id) VALUES ($1) RETURNING id", item).Scan(&first); err != nil || first != 1 {
		t.Fatalf("the first number: %d %v", first, err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO xtream_ids (item_id) VALUES ($1)", item); err == nil {
		t.Error("an item numbered twice")
	}
	if err := pool.QueryRow(ctx, "SELECT id FROM xtream_ids WHERE item_id = $1", item).Scan(&again); err != nil || again != first {
		t.Errorf("the item's number: %d %v", again, err)
	}
}
