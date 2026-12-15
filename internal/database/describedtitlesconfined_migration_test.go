package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// The items kept unconfined while they name a member's own addon, or one
// on a public address, are confined; those of an addon on the local
// network, of an administrator's own there, and those that name no addon
// stay as they are, and nothing confined is cleared.
func TestDescribedTitlesConfinedMigrationSetsTheRuleOnly(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "described_titles_confined" })
	if at < 0 {
		t.Fatal("no described_titles_confined migration")
	}
	pool := testdb.Empty(t)
	ctx := t.Context()
	if err := migrate(ctx, pool, migrations[:at]); err != nil {
		t.Fatal(err)
	}
	const manifest = `'{"id": "meta", "name": "Meta", "version": "1", "resources": ["meta"]}'`
	// The addons' identifiers end with 1 to 4: the server's on the local
	// network, the server's on a public address, a member's own and an
	// administrator's own, both on the local network.
	addon := func(n int) string {
		return `(SELECT jsonb_agg(CASE WHEN i = 15 THEN ` + string(rune('0'+n)) + ` ELSE 0 END ORDER BY i) FROM generate_series(0, 15) AS i)`
	}
	for _, statement := range []string{
		`INSERT INTO users (id, name, password_hash, is_administrator) VALUES
			('00000000-0000-0000-0000-0000000000b0', 'bob', 'x', false), ('00000000-0000-0000-0000-0000000000b1', 'root', 'x', true)`,
		`INSERT INTO addons (id, manifest_url, manifest, position, network, owner_id) VALUES
			('00000000-0000-0000-0000-000000000001', 'http://192.168.1.2/manifest.json', ` + manifest + `, 1, 'local', NULL),
			('00000000-0000-0000-0000-000000000002', 'https://meta.example/manifest.json', ` + manifest + `, 2, 'public', NULL),
			('00000000-0000-0000-0000-000000000003', 'http://192.168.1.3/manifest.json', ` + manifest + `, 1, 'local', '00000000-0000-0000-0000-0000000000b0'),
			('00000000-0000-0000-0000-000000000004', 'http://192.168.1.4/manifest.json', ` + manifest + `, 1, 'local', '00000000-0000-0000-0000-0000000000b1')`,
		`INSERT INTO items (id, key, kind, data) VALUES
			(gen_random_uuid(), 'movie|local', 'movie', jsonb_build_object('addon', ` + addon(1) + `)),
			(gen_random_uuid(), 'movie|public', 'movie', jsonb_build_object('addon', ` + addon(2) + `)),
			(gen_random_uuid(), 'movie|member', 'movie', jsonb_build_object('addon', ` + addon(3) + `)),
			(gen_random_uuid(), 'movie|administrator', 'movie', jsonb_build_object('addon', ` + addon(4) + `)),
			(gen_random_uuid(), 'movie|none', 'movie', '{}'),
			(gen_random_uuid(), 'movie|confined', 'movie', jsonb_build_object('addon', ` + addon(1) + `, 'confined', true))`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, "SELECT key, coalesce((data->>'confined')::boolean, false) FROM items")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	want := map[string]bool{"movie|local": false, "movie|public": true, "movie|member": true, "movie|administrator": false, "movie|none": false,
		"movie|confined": true}
	for rows.Next() {
		var key string
		var confined bool
		if err := rows.Scan(&key, &confined); err != nil {
			t.Fatal(err)
		}
		if confined != want[key] {
			t.Errorf("%s: confined %v", key, confined)
		}
		delete(want, key)
	}
	if err := rows.Err(); err != nil || len(want) != 0 {
		t.Errorf("missing %v %v", want, err)
	}
}
