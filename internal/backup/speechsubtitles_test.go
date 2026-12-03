package backup

import (
	"log/slog"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/database"
	"github.com/moodiness/polyfin/internal/testdb"
)

// A backup made before subtitles by speech recognition is migrated once
// restored: the subtitles made since are gone, the administrators it held
// may have them made, its other users may not.
func TestARestoreOfABackupBeforeSpeechSubtitles(t *testing.T) {
	t.Parallel()
	testdb.LockRestores(t)
	r := newRestoring(t)
	ctx := t.Context()
	if _, err := r.pool.Exec(ctx, `DROP TABLE speech_subtitles;
		ALTER TABLE settings DROP COLUMN speech_url, DROP COLUMN speech_key, DROP COLUMN speech_model, DROP COLUMN speech_jobs;
		ALTER TABLE users DROP COLUMN speech_subtitles;
		ALTER TABLE user_groups DROP COLUMN speech_subtitles;
		DELETE FROM schema_migrations WHERE name = 'speech_subtitles';
		INSERT INTO users (name, password_hash, is_administrator) VALUES ('root', 'x', true), ('alex', 'x', false)`); err != nil {
		t.Fatal(err)
	}
	old := r.backUp(t, time.Date(2026, 10, 1, 4, 0, 0, 0, time.Local))
	if err := database.Migrate(ctx, r.pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE users SET speech_subtitles = NOT speech_subtitles;
		INSERT INTO speech_subtitles (version_id, item_id, language, state, data)
		VALUES (gen_random_uuid(), gen_random_uuid(), 'eng', 'done', 'WEBVTT')`); err != nil {
		t.Fatal(err)
	}
	plan, err := r.service.Prepare(ctx, nil, old)
	if err != nil {
		t.Fatal(err)
	}
	r.service.now = func() time.Time { return time.Date(2026, 10, 2, 4, 0, 0, 0, time.Local) }
	r.restore(t, plan, false)
	if n := r.count(t, "SELECT count(*) FROM schema_migrations WHERE name = 'speech_subtitles'"); n != 1 {
		t.Fatal("the restored database was not migrated")
	}
	if n := r.count(t, "SELECT count(*) FROM speech_subtitles"); n != 0 {
		t.Errorf("%d subtitles after the restore", n)
	}
	if n := r.count(t, "SELECT count(*) FROM users WHERE speech_subtitles = is_administrator AND name IN ('root', 'alex')"); n != 2 {
		t.Error("the permission is not the administrators' alone")
	}
}
