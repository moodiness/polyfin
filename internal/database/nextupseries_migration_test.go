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
