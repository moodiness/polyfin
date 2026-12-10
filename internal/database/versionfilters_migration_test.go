package database

import (
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// Users and groups start with no version filters. A member who kept every
// section as their own keeps the Versions section too; one who followed the
// group in some section follows it in Versions. The Versions section is
// then accepted among a member's own sections.
func TestVersionFiltersMigrationKeepsWhatMembersOwned(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "version_filters" })
	if at < 0 {
		t.Fatal("no version_filters migration")
	}
	pool := testdb.Empty(t)
	ctx := t.Context()
	if err := migrate(ctx, pool, migrations[:at]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH g AS (INSERT INTO user_groups (name) VALUES ('Kids') RETURNING id)
		INSERT INTO users (name, password_hash, group_id, own_sections) VALUES
			('follows', '', (SELECT id FROM g), '{}'),
			('some', '', (SELECT id FROM g), '{playback,hours}'),
			('own', '', (SELECT id FROM g), '{access,playback,parental,libraries,genres,hours,channels}'),
			('alone', '', NULL, '{}')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, "SELECT name, own_sections, version_filters::text FROM users ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name, filters string
		var own []string
		if err := rows.Scan(&name, &own, &filters); err != nil {
			t.Fatal(err)
		}
		got = append(got, name+" "+strings.Join(own, ",")+" "+filters)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"alone  {}", "follows  {}", "own access,playback,parental,libraries,genres,hours,channels,versions {}", "some playback,hours {}"}
	if !slices.Equal(got, want) {
		t.Errorf("users %q, want %q", got, want)
	}
	var group string
	if err := pool.QueryRow(ctx, "SELECT version_filters::text FROM user_groups").Scan(&group); err != nil || group != "{}" {
		t.Errorf("the group's filters: %q %v", group, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET own_sections = '{versions}' WHERE name = 'some'"); err != nil {
		t.Errorf("the Versions section was refused: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET own_sections = '{name}' WHERE name = 'some'"); err == nil {
		t.Error("an unknown section was accepted")
	}
	if _, err := pool.Exec(ctx, "UPDATE user_groups SET version_filters = '[]'"); err == nil {
		t.Error("filters that are not an object were accepted")
	}
}
