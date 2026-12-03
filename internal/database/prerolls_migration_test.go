package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// A server upgraded from Polyfin 0.102.0, whose last migration was
// iptv_rtsp_tuners, lets its users turn pre-rolls off, none of whom has,
// and has no clip nor rule. The new tables keep what the store checks,
// and forget a clip's rules, a rule's plays and a user's plays with them.
func TestPrerollsMigrationUpgradesA0102Server(t *testing.T) {
	t.Parallel()
	pool := testdb.Empty(t)
	ctx := t.Context()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "iptv_rtsp_tuners" })
	if at < 0 || !slices.ContainsFunc(migrations[at+1:], func(m migration) bool { return m.name == "prerolls" }) {
		t.Fatal("no iptv_rtsp_tuners migration before prerolls")
	}
	if err := migrate(ctx, pool, migrations[:at+1]); err != nil {
		t.Fatal(err)
	}
	var user, group string
	if err := pool.QueryRow(ctx, "INSERT INTO users (name, password_hash) VALUES ('member', 'x') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO user_groups (name) VALUES ('family') RETURNING id").Scan(&group); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var optional, off bool
	var clips, rules int
	if err := pool.QueryRow(ctx, `SELECT s.prerolls_optional, u.prerolls_off, (SELECT count(*) FROM preroll_clips), (SELECT count(*) FROM preroll_rules)
		FROM settings s, users u WHERE u.id = $1`, user).Scan(&optional, &off, &clips, &rules); err != nil {
		t.Fatal(err)
	}
	if !optional || off || clips != 0 || rules != 0 {
		t.Errorf("after the upgrade: optional %v, user off %v, %d clips, %d rules", optional, off, clips, rules)
	}

	var clip, rule string
	if err := pool.QueryRow(ctx, `INSERT INTO preroll_clips (id, name, file, size, runtime_ms) VALUES (gen_random_uuid(), 'Logo', '0123456789abcdef0123456789abcdef.mp4', 10, 5000)
		RETURNING id`).Scan(&clip); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO preroll_rules (position, name, before, from_day, to_day, user_ids, group_ids, per_play)
		VALUES (0, 'Holidays', 'both', 1220, 106, ARRAY[$1::uuid], ARRAY[$2::uuid], 1) RETURNING id`, user, group).Scan(&rule); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO preroll_rule_clips (rule_id, clip_id, position) VALUES ($1, $2, 1)", rule, clip); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO preroll_plays (user_id, rule_id, played_at) VALUES ($1, $2, now())", user, rule); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"INSERT INTO preroll_clips (id, name, file, size, runtime_ms) VALUES (gen_random_uuid(), '', 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.mp4', 10, 5000)",
		"INSERT INTO preroll_clips (id, name, file, size, runtime_ms) VALUES (gen_random_uuid(), 'Again', '0123456789abcdef0123456789abcdef.mp4', 10, 5000)",
		"INSERT INTO preroll_clips (id, name, file, size, runtime_ms) VALUES (gen_random_uuid(), 'Empty', 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.mp4', 0, 5000)",
		// A file outside the folder, as a backup written by hand may name.
		"INSERT INTO preroll_clips (id, name, file, size, runtime_ms) VALUES (gen_random_uuid(), 'Outside', '../secret.mp4', 10, 5000)",
		"INSERT INTO preroll_clips (id, name, file, size, runtime_ms) VALUES (gen_random_uuid(), 'Named', 'logo.mp4', 10, 5000)",
		"INSERT INTO preroll_rules (position, name, before, per_play) VALUES (1, 'Trailers', 'trailers', 1)",
		"INSERT INTO preroll_rules (position, name, before, per_play) VALUES (1, 'Four', 'both', 4)",
		"INSERT INTO preroll_rules (position, name, before, per_play, from_day) VALUES (1, 'One end', 'both', 1, 1201)",
		"INSERT INTO preroll_rules (position, name, before, per_play, from_day, to_day) VALUES (1, 'Month 13', 'both', 1, 1301, 1302)",
		"INSERT INTO preroll_rules (position, name, before, per_play, every_hours) VALUES (1, 'Two years', 'both', 1, 17520)",
	} {
		if _, err := pool.Exec(ctx, bad); err == nil {
			t.Errorf("kept: %s", bad)
		}
	}

	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if _, err := pool.Exec(ctx, "DELETE FROM users WHERE id = $1", user); err != nil {
		t.Fatal(err)
	}
	if n := count("SELECT count(*) FROM preroll_plays"); n != 0 {
		t.Errorf("plays left after their user: %d", n)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM preroll_clips WHERE id = $1", clip); err != nil {
		t.Fatal(err)
	}
	if n := count("SELECT count(*) FROM preroll_rule_clips"); n != 0 || count("SELECT count(*) FROM preroll_rules") != 1 {
		t.Errorf("after the clip's deletion: %d clips of rules, %d rules", n, count("SELECT count(*) FROM preroll_rules"))
	}
}
