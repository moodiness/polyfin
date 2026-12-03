package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// Upgrading a server of Polyfin 0.102.0, whose last migration was
// iptv_rtsp_tuners, gives its administrators subtitles made by speech
// recognition, as their other permissions, and no other user or group;
// the endpoint is unset, and each subtitle is held once per version and
// language, its text with it once done.
func TestSpeechSubtitlesMigrationUpgradesAServerOf0102(t *testing.T) {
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
	released := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "iptv_rtsp_tuners" })
	if released < 0 || !slices.ContainsFunc(migrations[released:], func(m migration) bool { return m.name == "speech_subtitles" }) {
		t.Fatal("no iptv_rtsp_tuners migration before speech_subtitles")
	}
	if err := migrate(ctx, pool, migrations[:released+1]); err != nil {
		t.Fatal(err)
	}
	var administrator, user, member, group string
	if err := pool.QueryRow(ctx, "INSERT INTO users (name, password_hash, is_administrator) VALUES ('root', 'x', true) RETURNING id").
		Scan(&administrator); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO users (name, password_hash, subtitle_management) VALUES ('alex', 'x', true) RETURNING id").
		Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO user_groups (name, subtitle_management) VALUES ('family', true) RETURNING id").
		Scan(&group); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO users (name, password_hash, group_id) VALUES ('sam', 'x', $1) RETURNING id", group).
		Scan(&member); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{administrator: true, user: false, member: false} {
		var got bool
		if err := pool.QueryRow(ctx, "SELECT speech_subtitles FROM users WHERE id = $1", id).Scan(&got); err != nil || got != want {
			t.Errorf("user %s: %v %v, want %v", id, got, err, want)
		}
	}
	var family bool
	var address, key, model string
	var jobs int
	if err := pool.QueryRow(ctx, `SELECT g.speech_subtitles, s.speech_url, s.speech_key, s.speech_model, s.speech_jobs
		FROM user_groups g, settings s WHERE g.id = $1`, group).Scan(&family, &address, &key, &model, &jobs); err != nil {
		t.Fatal(err)
	}
	if family || address != "" || key != "" || model != "" || jobs != 1 {
		t.Errorf("after the upgrade: group %v, endpoint %q %q %q %d", family, address, key, model, jobs)
	}

	insert := "INSERT INTO speech_subtitles (version_id, item_id, language, requested_by, state, data, failure) " +
		"VALUES ('00000000-0000-4000-8000-000000000001', '00000000-0000-4000-8000-000000000002', $1, $2, $3, $4, $5)"
	for _, bad := range []struct {
		language, state, failure string
		data                     []byte
	}{
		{"en", "waiting", "", nil},
		{"eng", "done", "", nil},
		{"eng", "running", "", []byte("WEBVTT")},
		{"eng", "failed", "", nil},
		{"eng", "failed", "unknown", nil},
		{"eng", "paused", "", nil},
	} {
		if _, err := pool.Exec(ctx, insert, bad.language, user, bad.state, bad.data, bad.failure); err == nil {
			t.Errorf("kept %+v", bad)
		}
	}
	if _, err := pool.Exec(ctx, insert, "eng", user, "done", []byte("WEBVTT\n\n"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, insert, "eng", administrator, "waiting", nil, ""); err == nil {
		t.Error("a second subtitle of the version in the language")
	}
	if _, err := pool.Exec(ctx, "DELETE FROM users WHERE id = $1", user); err != nil {
		t.Fatal(err)
	}
	var asker *string
	if err := pool.QueryRow(ctx, "SELECT requested_by::text FROM speech_subtitles").Scan(&asker); err != nil || asker != nil {
		t.Errorf("who asked, once gone: %v %v", asker, err)
	}
}
