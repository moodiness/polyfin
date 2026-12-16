package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// A share may fail with guest_session once the migration ran, and the
// shares added before take no guest's session until an administrator
// allows it. The failures known before stay.
func TestSMBGuestSessionsMigrationKeepsTheFailures(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "smb_guest_sessions" })
	if at < 0 {
		t.Fatal("no smb_guest_sessions migration")
	}
	pool := testdb.Empty(t)
	ctx := t.Context()
	if err := migrate(ctx, pool, migrations[:at]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH a AS (INSERT INTO addons (manifest_url, manifest, position, kind)
			VALUES ('smb://nas.example/media/movies', '{"id": "polyfin.local.movies", "version": "1", "name": "NAS"}', 1, 'local') RETURNING id)
		INSERT INTO local_folders (addon_id, kind, error, share_user) SELECT id, 'movies', 'refused', 'reader' FROM a`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE local_folders SET error = 'guest_session'"); err == nil {
		t.Fatal("guest_session is kept before the migration")
	}
	if err := migrate(ctx, pool, migrations[:at+1]); err != nil {
		t.Fatal(err)
	}
	var failure string
	var allowed bool
	if err := pool.QueryRow(ctx, "SELECT error, share_allow_guest FROM local_folders").Scan(&failure, &allowed); err != nil ||
		failure != "refused" || allowed {
		t.Fatalf("the folder after the migration: failure %q, guest allowed %v, %v; want refused, not allowed", failure, allowed, err)
	}
	for _, failure := range []string{"guest_session", "", "missing", "unreadable", "not_folder", "unreachable", "refused", "host_key_changed",
		"host_key_dsa", "dsa_private_key", "too_deep", "too_many_folders", "too_many_files", "listing_too_large", "too_slow"} {
		if _, err := pool.Exec(ctx, "UPDATE local_folders SET error = $1", failure); err != nil {
			t.Errorf("%q is not kept after the migration: %v", failure, err)
		}
	}
	if _, err := pool.Exec(ctx, "UPDATE local_folders SET error = 'guest'"); err == nil {
		t.Error("a failure the scans do not know is kept")
	}
}
