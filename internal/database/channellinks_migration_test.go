package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// On a server of 0.104.0, the migration links no channel and leaves
// automatic links off; a link holds 10 channels at most, one position
// each, a channel is in one link at most, and a channel gone from its
// line-up takes its place in a link with it.
func TestChannelLinksMigrationLinksNone(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "channel_links" })
	if at < 0 {
		t.Fatal("no channel_links migration")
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
		SELECT $1, ch.id, gen_random_uuid(), ch.id, c.id, ch.id, ch.sort FROM c,
		(VALUES ('one', 1), ('two', 2), ('three', 3)) AS ch(id, sort)`, source); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var links int
	var mode string
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM live_channel_links), live_tv_links FROM settings`).Scan(&links, &mode); err != nil {
		t.Fatal(err)
	}
	if links != 0 || mode != "off" {
		t.Errorf("after the upgrade: %d links, automatic links %q", links, mode)
	}
	const insert = "INSERT INTO live_channel_links (addon_id, channel_id, link_id, position) VALUES ($1, "
	const link = "'00000000-0000-0000-0000-000000000001'"
	if _, err := pool.Exec(ctx, insert+"'one', "+link+", 1)", source); err != nil {
		t.Fatal(err)
	}
	for _, refused := range []string{
		insert + "'two', " + link + ", 0)",
		insert + "'two', " + link + ", 11)",
		insert + "'two', " + link + ", 1)",
		insert + "'one', '00000000-0000-0000-0000-000000000002', 1)",
		insert + "'gone', " + link + ", 2)",
	} {
		if _, err := pool.Exec(ctx, refused, source); err == nil {
			t.Errorf("kept: %s", refused)
		}
	}
	if _, err := pool.Exec(ctx, "UPDATE settings SET live_tv_links = 'some'"); err == nil {
		t.Error("an unknown mode of automatic links is kept")
	}
	if _, err := pool.Exec(ctx, "DELETE FROM iptv_lineup WHERE addon_id = $1 AND id = 'one'", source); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM live_channel_links").Scan(&links); err != nil || links != 0 {
		t.Errorf("links of a channel gone: %d %v", links, err)
	}
}
