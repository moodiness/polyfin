package backup

import (
	"log/slog"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/database"
	"github.com/moodiness/polyfin/internal/testdb"
)

// A backup made before linked channels is migrated once restored: no
// channel is linked, automatic links are off, and the links made since
// are gone.
func TestARestoreOfABackupBeforeLinkedChannelsLinksNone(t *testing.T) {
	t.Parallel()
	testdb.LockRestores(t)
	r := newRestoring(t)
	ctx := t.Context()
	if _, err := r.pool.Exec(ctx, `DROP TABLE live_channel_links;
		ALTER TABLE settings DROP COLUMN live_tv_links;
		DELETE FROM schema_migrations WHERE name = 'channel_links'`); err != nil {
		t.Fatal(err)
	}
	var source string
	if err := r.pool.QueryRow(ctx, `WITH a AS (INSERT INTO addons (kind, manifest_url, manifest, position)
		VALUES ('m3u', 'https://provider.example/list.m3u', '{}', 1) RETURNING id)
		INSERT INTO iptv_sources (addon_id) SELECT id FROM a RETURNING addon_id`).Scan(&source); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `WITH c AS (INSERT INTO iptv_categories (addon_id, key, provider_name, position)
		VALUES ($1, 'g:News', 'News', 1) RETURNING id)
		INSERT INTO iptv_lineup (addon_id, id, item_id, key, category_id, provider_name, sort)
		SELECT $1, ch.id, gen_random_uuid(), ch.id, c.id, ch.name, ch.sort FROM c,
		(VALUES ('one', 'Zeb One', 1), ('two', 'Zeb Two', 2)) AS ch(id, name, sort)`, source); err != nil {
		t.Fatal(err)
	}
	older := r.backUp(t, time.Date(2026, 10, 1, 4, 0, 0, 0, time.Local))
	if err := database.Migrate(ctx, r.pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `INSERT INTO live_channel_links (addon_id, channel_id, link_id, position)
		VALUES ($1, 'one', '00000000-0000-0000-0000-000000000001', 1), ($1, 'two', '00000000-0000-0000-0000-000000000001', 2)`, source); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, "UPDATE settings SET live_tv_links = 'all'"); err != nil {
		t.Fatal(err)
	}
	plan, err := r.service.Prepare(ctx, nil, older)
	if err != nil {
		t.Fatal(err)
	}
	r.service.now = func() time.Time { return time.Date(2026, 10, 2, 4, 0, 0, 0, time.Local) }
	r.restore(t, plan, false)
	if n := r.count(t, "SELECT count(*) FROM live_channel_links"); n != 0 {
		t.Errorf("links after the restore: %d", n)
	}
	if n := r.count(t, "SELECT count(*) FROM settings WHERE live_tv_links = 'off'"); n != 1 {
		t.Error("automatic links are not off after the restore")
	}
	if n := r.count(t, "SELECT count(*) FROM schema_migrations WHERE name = 'channel_links'"); n != 1 {
		t.Error("the restored database was not migrated")
	}
}
