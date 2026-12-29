package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// The upgrade to Polyfin's kept Next Up, as from 0.102.0 or after the
// restore of an older backup, runs over the histories recorded before it,
// and leaves the table empty and the fill pending, once, for Polyfin's
// next start (see library.Service.FillNextUp). A row goes with its user,
// and keeps its coming episodes paired.
func TestNextUpSeriesMigration(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "next_up_series" })
	if at < 0 {
		t.Fatal("no next_up_series migration")
	}
	pool := testdb.Empty(t)
	ctx := t.Context()
	if err := migrate(ctx, pool, migrations[:at]); err != nil {
		t.Fatal(err)
	}
	var alice, bob string
	for name, id := range map[string]*string{"alice": &alice, "bob": &bob} {
		if err := pool.QueryRow(ctx, `INSERT INTO users (name, password_hash) VALUES ($1, 'x') RETURNING id`, name).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	const series = "00000000-0000-0000-0000-0000000000a1"
	for _, user := range []string{alice, bob} {
		if _, err := pool.Exec(ctx, `INSERT INTO user_data (user_id, item_id, series_id, played, last_played_at)
			VALUES ($1, '00000000-0000-0000-0000-0000000000c1', $2, true, now())`, user, series); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var count, pending int
	if err := pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM next_up_series), (SELECT count(*) FROM next_up_fill WHERE pending)").
		Scan(&count, &pending); err != nil || count != 0 || pending != 1 {
		t.Fatalf("after the upgrade: %d rows, %d fills pending: %v", count, pending, err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO next_up_fill VALUES (true)"); err == nil {
		t.Error("a second fill was made pending")
	}
	for _, user := range []string{alice, bob} {
		if _, err := pool.Exec(ctx, `INSERT INTO next_up_series (user_id, series_id) VALUES ($1, $2)`, user, series); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE next_up_series SET upcoming_ids = ARRAY[$1::uuid], upcoming_at = '{}' WHERE user_id = $2`,
		series, bob); err == nil {
		t.Error("coming episodes without their dates were kept")
	}
	if _, err := pool.Exec(ctx, "DELETE FROM users WHERE id = $1", alice); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM next_up_series").Scan(&count); err != nil || count != 1 {
		t.Errorf("%d rows left after alice went: %v", count, err)
	}
}

// Upgrading from 0.175.0 leaves the current suggestion available while
// Next Up builds its season keys. An unrelated restart must not ask for
// another refresh or change the viewer's plays.
func TestNextUpSeasonsUpgradeKeepsExistingPicks(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "next_up_seasons" })
	if at < 0 {
		t.Fatal("no next_up_seasons migration")
	}
	pool := testdb.Empty(t)
	ctx := t.Context()
	if err := migrate(ctx, pool, migrations[:at]); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO users (name, password_hash) VALUES ('viewer', 'x');
		INSERT INTO next_up_series (user_id, series_id, stale, listed, next_id, check_at, changes)
		SELECT id, gen_random_uuid(), false, true, gen_random_uuid(), now(), 3 FROM users WHERE name = 'viewer';
		INSERT INTO user_data (user_id, series_id, item_id, played, play_count)
		SELECT user_id, series_id, gen_random_uuid(), true, 2 FROM next_up_series`)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migrate(ctx, pool, migrations); err != nil {
			t.Fatal(err)
		}
	}
	var kept bool
	if err := pool.QueryRow(ctx, `SELECT stale AND changes = 4 AND check_at IS NULL AND next_id IS NOT NULL
		AND season_keys IS NULL AND u.played AND u.play_count = 2
		FROM next_up_series JOIN user_data u USING (user_id, series_id)`).Scan(&kept); err != nil || !kept {
		t.Fatalf("previous pick and plays kept for one refresh: %v, %v", kept, err)
	}
}
