package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

func TestDevicePlaybackUpgradePreservesSignedInDevices(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "device_playback" })
	if at < 0 {
		t.Fatal("missing device_playback migration")
	}
	ctx, pool := t.Context(), testdb.Empty(t)
	if err := migrate(ctx, pool, migrations[:at]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH u AS (
     INSERT INTO users(name,password_hash) VALUES ('alex','x'),('sam','x') RETURNING id
   ), d AS (
     INSERT INTO devices(user_id,device_id,device_name,client,client_version,remote_address)
     SELECT id,'tv','TV','Media player','1','192.0.2.1' FROM u RETURNING id
   )
   INSERT INTO device_tokens(device, token_hash) SELECT id,uuid_send(id) FROM d`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM devices d
   JOIN device_tokens t ON t.device=d.id AND t.token_hash=uuid_send(d.id)
   WHERE d.device_id='tv' AND home_mbps=0 AND remote_mbps=0 AND NOT home_adaptive AND NOT remote_adaptive`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("unmodified devices with working tokens %d: %v", count, err)
	}
	for _, bad := range []string{"home_mbps=-1", "remote_mbps=1001"} {
		if _, err := pool.Exec(ctx, "UPDATE devices SET "+bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
