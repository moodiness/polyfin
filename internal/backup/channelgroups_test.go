package backup

import (
	"log/slog"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/database"
	"github.com/moodiness/polyfin/internal/testdb"
)

// A backup made before channel groups is migrated once restored: its
// channels show in apps, the channels of no group are listed, and the
// groups made since, and the channels hidden since, are gone.
func TestARestoreOfABackupBeforeChannelGroupsShowsEveryChannel(t *testing.T) {
	t.Parallel()
	testdb.LockRestores(t)
	r := newRestoring(t)
	ctx := t.Context()
	if _, err := r.pool.Exec(ctx, `DROP TABLE live_channel_groups;
		ALTER TABLE iptv_lineup DROP COLUMN show_in_apps;
		ALTER TABLE settings DROP COLUMN live_tv_ungrouped;
		DELETE FROM schema_migrations WHERE name = 'channel_groups'`); err != nil {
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
		SELECT $1, 'one', gen_random_uuid(), 'one', id, 'Zeb One', 1 FROM c`, source); err != nil {
		t.Fatal(err)
	}
	older := r.backUp(t, time.Date(2026, 10, 1, 4, 0, 0, 0, time.Local))
	if err := database.Migrate(ctx, r.pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `INSERT INTO live_channel_groups (name, position, rules)
		VALUES ('Headlines', 1, '[{"field":"name","match":"contains","value":"Zeb"}]');
		UPDATE iptv_lineup SET show_in_apps = false; UPDATE settings SET live_tv_ungrouped = false`); err != nil {
		t.Fatal(err)
	}
	plan, err := r.service.Prepare(ctx, nil, older)
	if err != nil {
		t.Fatal(err)
	}
	r.service.now = func() time.Time { return time.Date(2026, 10, 2, 4, 0, 0, 0, time.Local) }
	r.restore(t, plan, false)
	if n := r.count(t, "SELECT count(*) FROM live_channel_groups"); n != 0 {
		t.Errorf("groups after the restore: %d", n)
	}
	if n := r.count(t, "SELECT count(*) FROM iptv_lineup WHERE show_in_apps AND addon_id = $1", source); n != 1 {
		t.Errorf("channels shown in apps after the restore: %d", n)
	}
	if n := r.count(t, "SELECT count(*) FROM settings WHERE live_tv_ungrouped"); n != 1 {
		t.Error("the channels of no group are not listed after the restore")
	}
	if n := r.count(t, "SELECT count(*) FROM schema_migrations WHERE name = 'channel_groups'"); n != 1 {
		t.Error("the restored database was not migrated")
	}
}
