package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// A folder may fail for a DSA host key or private key once the migration
// ran: before it, the folder keeps no such failure. The failures known
// before stay.
func TestShareDSAFailuresMigrationKeepsTheDSAFailures(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "share_dsa_failures" })
	if at < 0 {
		t.Fatal("no share_dsa_failures migration")
	}
	pool := testdb.Empty(t)
	ctx := t.Context()
	if err := migrate(ctx, pool, migrations[:at]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH a AS (INSERT INTO addons (manifest_url, manifest, position, kind)
			VALUES ('sftp://nas.example/media/movies', '{"id": "polyfin.local.movies", "version": "1", "name": "NAS"}', 1, 'local') RETURNING id)
		INSERT INTO local_folders (addon_id, kind, error) SELECT id, 'movies', 'host_key_changed' FROM a`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE local_folders SET error = 'host_key_dsa'"); err == nil {
		t.Fatal("host_key_dsa is kept before the migration")
	}
	if err := migrate(ctx, pool, migrations[:at+1]); err != nil {
		t.Fatal(err)
	}
	var failure string
	if err := pool.QueryRow(ctx, "SELECT error FROM local_folders").Scan(&failure); err != nil || failure != "host_key_changed" {
		t.Fatalf("the folder's failure is %q after the migration, %v; want host_key_changed", failure, err)
	}
	for _, failure := range []string{"host_key_dsa", "dsa_private_key", "", "missing", "unreadable", "not_folder", "unreachable", "refused",
		"host_key_changed", "too_deep", "too_many_folders", "too_many_files", "listing_too_large", "too_slow"} {
		if _, err := pool.Exec(ctx, "UPDATE local_folders SET error = $1", failure); err != nil {
			t.Errorf("%q is not kept after the migration: %v", failure, err)
		}
	}
	if _, err := pool.Exec(ctx, "UPDATE local_folders SET error = 'dsa'"); err == nil {
		t.Error("a failure the scans do not know is kept")
	}
}
