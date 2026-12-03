package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// On a server of 0.103.0, the migration keeps every channel in apps and
// lists the channels of no group, and makes no group; a group's name,
// number, order and rules are checked, and its name is its own whatever
// its case.
func TestChannelGroupsMigrationKeepsChannelsShown(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "channel_groups" })
	if at < 0 {
		t.Fatal("no channel_groups migration")
	}
	pool := testdb.Empty(t)
	ctx := t.Context()
	if err := migrate(ctx, pool, migrations[:at]); err != nil {
		t.Fatal(err)
	}
	var source string
	if err := pool.QueryRow(ctx, `WITH a AS (INSERT INTO addons (kind, manifest_url, manifest, position)
		VALUES ('m3u', 'https://provider.example/list.m3u', '{}', 1) RETURNING id)
		INSERT INTO iptv_sources (addon_id) SELECT id FROM a RETURNING addon_id`).Scan(&source); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH c AS (INSERT INTO iptv_categories (addon_id, key, provider_name, position)
		VALUES ($1, 'g:News', 'News', 1) RETURNING id)
		INSERT INTO iptv_lineup (addon_id, id, item_id, key, category_id, provider_name, sort)
		SELECT $1, 'one', gen_random_uuid(), 'one', id, 'Zeb One', 1 FROM c`, source); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var shown, ungrouped bool
	var groups int
	if err := pool.QueryRow(ctx, `SELECT l.show_in_apps, s.live_tv_ungrouped, (SELECT count(*) FROM live_channel_groups)
		FROM iptv_lineup l, settings s WHERE l.addon_id = $1`, source).Scan(&shown, &ungrouped, &groups); err != nil {
		t.Fatal(err)
	}
	if !shown || !ungrouped || groups != 0 {
		t.Errorf("after the upgrade: shown %v, ungrouped listed %v, %d groups", shown, ungrouped, groups)
	}
	const insert = "INSERT INTO live_channel_groups (name, position, first_number, channel_order, rules) VALUES "
	for _, refused := range []string{
		insert + "('', 1, NULL, 'lineup', '[]')",
		insert + "('" + string(slices.Repeat([]byte("x"), 65)) + "', 1, NULL, 'lineup', '[]')",
		insert + "('Kids', 0, NULL, 'lineup', '[]')",
		insert + "('Kids', 1, 0, 'lineup', '[]')",
		insert + "('Kids', 1, 100000, 'lineup', '[]')",
		insert + "('Kids', 1, NULL, 'random', '[]')",
		insert + "('Kids', 1, NULL, 'lineup', '{}')",
	} {
		if _, err := pool.Exec(ctx, refused); err == nil {
			t.Errorf("kept: %s", refused)
		}
	}
	if _, err := pool.Exec(ctx, insert+"('Kids', 1, 100, 'name', '[]')"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, insert+"('KIDS', 2, NULL, 'lineup', '[]')"); err == nil {
		t.Error("two groups of the same name")
	}
}
