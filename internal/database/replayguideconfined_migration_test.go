package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// The programmes of Replay kept before their guide's confinement was have
// it when a guide of a member's own catalog gives their thumbnail; those
// of the server's guides on the local network, and the other items, stay
// as they were.
func TestReplayGuideConfinedMigrationConfinesMembersThumbnails(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "replay_guide_confined" })
	if at < 0 {
		t.Fatal("no replay_guide_confined migration")
	}
	pool := testdb.Empty(t)
	ctx := t.Context()
	if err := migrate(ctx, pool, migrations[:at]); err != nil {
		t.Fatal(err)
	}
	const manifest = `'{"id": "tv", "name": "TV", "version": "1", "resources": ["catalog"], "catalogs": [{"type": "tv", "id": "channels", "name": "Channels"}]}'`
	for _, statement := range []string{
		`INSERT INTO users (id, name, password_hash, is_administrator) VALUES ('00000000-0000-0000-0000-0000000000b0', 'bob', 'x', false)`,
		`INSERT INTO addons (id, manifest_url, manifest, position, network) VALUES
			('00000000-0000-0000-0000-0000000000a1', 'http://192.168.1.2/manifest.json', ` + manifest + `, 1, 'local')`,
		`INSERT INTO addons (id, manifest_url, manifest, position, network, owner_id) VALUES
			('00000000-0000-0000-0000-0000000000a2', 'http://192.168.1.3/manifest.json', ` + manifest + `, 1, 'local',
			'00000000-0000-0000-0000-0000000000b0')`,
		`INSERT INTO libraries (addon_id, catalog_type, catalog_id, position) VALUES
			('00000000-0000-0000-0000-0000000000a1', 'tv', 'channels', 1), ('00000000-0000-0000-0000-0000000000a2', 'tv', 'channels', 1)`,
		`INSERT INTO live_guides (id, addon_id, catalog_type, catalog_id, position, url) VALUES
			('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000a1', 'tv', 'channels', 1, 'http://192.168.1.2/guide.xml'),
			('00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000a2', 'tv', 'channels', 1, 'https://guide.example/bob.xml')`,
		`INSERT INTO live_guide_programmes (guide_id, generation, xmltv_id, starts_at, ends_at, title, icon) VALUES
			('00000000-0000-0000-0000-0000000000c1', 0, 'one', now(), now() + interval '1 hour', 'Server', 'http://10.0.0.1/server.png'),
			('00000000-0000-0000-0000-0000000000c2', 0, 'one', now(), now() + interval '1 hour', 'Bob', 'http://10.0.0.1/bob.png')`,
		`INSERT INTO items (id, key, kind, data) VALUES
			(gen_random_uuid(), 'replay|server', 'replay', '{"video": {"thumbnail": "http://10.0.0.1/server.png"}}'),
			(gen_random_uuid(), 'replay|bob', 'replay', '{"video": {"thumbnail": "http://10.0.0.1/bob.png"}}'),
			(gen_random_uuid(), 'replay|none', 'replay', '{"video": {}}'),
			(gen_random_uuid(), 'program|bob', 'program', '{"video": {"thumbnail": "http://10.0.0.1/bob.png"}}')`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, "SELECT key, coalesce((data->>'guideConfined')::boolean, false) FROM items")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	want := map[string]bool{"replay|server": false, "replay|bob": true, "replay|none": false, "program|bob": false}
	for rows.Next() {
		var key string
		var confined bool
		if err := rows.Scan(&key, &confined); err != nil {
			t.Fatal(err)
		}
		if confined != want[key] {
			t.Errorf("%s: guideConfined %v", key, confined)
		}
		delete(want, key)
	}
	if err := rows.Err(); err != nil || len(want) != 0 {
		t.Errorf("missing %v %v", want, err)
	}
}
