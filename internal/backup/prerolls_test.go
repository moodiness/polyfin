package backup

import (
	"log/slog"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/database"
	"github.com/moodiness/polyfin/internal/testdb"
)

// A backup keeps the pre-roll rules, the clips' names and the users'
// choices, which a restore brings back; the clips' files are not in it. A
// backup made before pre-rolls, as Polyfin 0.103.0 made them, is migrated
// once restored: users may turn pre-rolls off, none has, and there is no
// clip nor rule.
func TestRestoresBringPrerollsBack(t *testing.T) {
	t.Parallel()
	testdb.LockRestores(t)
	r := newRestoring(t)
	ctx := t.Context()
	var user string
	if err := r.pool.QueryRow(ctx, "INSERT INTO users (name, password_hash, prerolls_off) VALUES ('member', 'x', true) RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE settings SET prerolls_optional = false;
		INSERT INTO preroll_clips (id, name, file, size, runtime_ms) VALUES ('11111111-1111-4111-8111-111111111111', 'Studio logo', '11111111111141118111111111111111.mp4', 10, 5000);
		INSERT INTO preroll_rules (id, position, name, before, genres, from_day, to_day, per_play, every_hours)
			VALUES ('22222222-2222-4222-8222-222222222222', 0, 'Holidays', 'movies', '{Family}', 1220, 106, 1, 12);
		INSERT INTO preroll_rule_clips (rule_id, clip_id, position) VALUES ('22222222-2222-4222-8222-222222222222', '11111111-1111-4111-8111-111111111111', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, "INSERT INTO preroll_plays (user_id, rule_id, played_at, next_clip) VALUES ($1, '22222222-2222-4222-8222-222222222222', now(), 1)",
		user); err != nil {
		t.Fatal(err)
	}
	current := r.backUp(t, time.Date(2026, 11, 1, 4, 0, 0, 0, time.Local))
	if _, err := r.pool.Exec(ctx, `DELETE FROM preroll_clips; DELETE FROM preroll_rules; UPDATE settings SET prerolls_optional = true;
		UPDATE users SET prerolls_off = false`); err != nil {
		t.Fatal(err)
	}
	plan, err := r.service.Prepare(ctx, nil, current)
	if err != nil {
		t.Fatal(err)
	}
	r.service.now = func() time.Time { return time.Date(2026, 11, 2, 4, 0, 0, 0, time.Local) }
	r.restore(t, plan, false)
	if n := r.count(t, `SELECT count(*) FROM preroll_clips c JOIN preroll_rule_clips rc ON rc.clip_id = c.id JOIN preroll_rules r ON r.id = rc.rule_id
		JOIN preroll_plays p ON p.rule_id = r.id JOIN users u ON u.id = p.user_id, settings s
		WHERE c.name = 'Studio logo' AND c.file = '11111111111141118111111111111111.mp4' AND r.name = 'Holidays' AND r.genres = '{Family}' AND r.from_day = 1220 AND r.to_day = 106
			AND r.every_hours = 12 AND p.next_clip = 1 AND u.prerolls_off AND NOT s.prerolls_optional`); n != 1 {
		t.Errorf("pre-rolls after the restore: %d", n)
	}

	// The schema of Polyfin 0.103.0: the pre-roll migration undone.
	if _, err := r.pool.Exec(ctx, `DROP TABLE preroll_plays, preroll_rule_clips, preroll_rules, preroll_clips;
		ALTER TABLE settings DROP COLUMN prerolls_optional; ALTER TABLE users DROP COLUMN prerolls_off;
		DELETE FROM schema_migrations WHERE name = 'prerolls'`); err != nil {
		t.Fatal(err)
	}
	old := r.backUp(t, time.Date(2026, 11, 3, 4, 0, 0, 0, time.Local))
	if err := database.Migrate(ctx, r.pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `INSERT INTO preroll_clips (id, name, file, size, runtime_ms) VALUES (gen_random_uuid(), 'Since', 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.mp4', 10, 5000);
		UPDATE users SET prerolls_off = true; UPDATE settings SET prerolls_optional = false`); err != nil {
		t.Fatal(err)
	}
	if plan, err = r.service.Prepare(ctx, nil, old); err != nil {
		t.Fatal(err)
	}
	r.service.now = func() time.Time { return time.Date(2026, 11, 4, 4, 0, 0, 0, time.Local) }
	r.restore(t, plan, false)
	if n := r.count(t, "SELECT count(*) FROM schema_migrations WHERE name = 'prerolls'"); n != 1 {
		t.Error("the restored database was not migrated")
	}
	if n := r.count(t, `SELECT (SELECT count(*) FROM preroll_clips) + (SELECT count(*) FROM preroll_rules) + (SELECT count(*) FROM preroll_plays)
		+ (SELECT count(*) FROM users WHERE prerolls_off) + (SELECT count(*) FROM settings WHERE NOT prerolls_optional)`); n != 0 {
		t.Errorf("pre-rolls after the restore of the older backup: %d rows", n)
	}
	if n := r.count(t, "SELECT count(*) FROM users WHERE name = 'member'"); n != 1 {
		t.Errorf("users after the restore of the older backup: %d", n)
	}
}
