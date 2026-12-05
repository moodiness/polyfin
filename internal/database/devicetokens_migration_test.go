package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// The token of each device signed in before the migration stays its own
// once it runs, and goes with the device.
func TestDeviceTokensKeepTheSignInsMadeBefore(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "device_tokens" })
	if at < 0 {
		t.Fatal("no device_tokens migration")
	}
	pool := testdb.Empty(t)
	ctx := t.Context()
	if err := migrate(ctx, pool, migrations[:at]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH u AS (INSERT INTO users (name, password_hash) VALUES ('alice', 'x') RETURNING id)
		INSERT INTO devices (user_id, token_hash, device_id, device_name, client, client_version, remote_address)
		SELECT u.id, decode(md5(d.device_id), 'hex'), d.device_id, 'TV', 'Jellyfin Web', '12.4', '192.0.2.1'
		FROM u, (VALUES ('tv'), ('phone')) d (device_id)`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	for _, device := range []string{"tv", "phone"} {
		var found string
		if err := pool.QueryRow(ctx, `SELECT d.device_id FROM device_tokens t JOIN devices d ON d.id = t.device
			WHERE t.token_hash = decode(md5($1), 'hex')`, device).Scan(&found); err != nil || found != device {
			t.Errorf("the token of %s: %q %v", device, found, err)
		}
	}
	if _, err := pool.Exec(ctx, "DELETE FROM devices WHERE device_id = 'tv'"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM device_tokens").Scan(&left); err != nil || left != 1 {
		t.Errorf("tokens once a device went: %d %v", left, err)
	}
}
