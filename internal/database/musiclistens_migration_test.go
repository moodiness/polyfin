package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// Upgraded, the user data is left as it was, none of it marked a song:
// the users who had user data are listed, so that their songs are marked
// after the start (see library.Service.MarkSongs), and the others are
// not. The music history starts empty.
func TestMusicListensMigrationLeavesTheSongsToMarkAfterTheStart(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "music_listens" })
	if at < 0 {
		t.Fatal("no music_listens migration")
	}
	pool := testdb.Empty(t)
	ctx := t.Context()
	if err := migrate(ctx, pool, migrations[:at]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users (name, password_hash) VALUES ('listener', 'x'), ('newcomer', 'x');
		INSERT INTO items (id, key, kind, data) VALUES
			('00000000-0000-0000-0000-00000000000a', 'track|addon|a', 'track', '{}'),
			('00000000-0000-0000-0000-00000000000c', 'movie|addon|c', 'movie', '{}');
		INSERT INTO user_data (user_id, item_id, played, play_count, last_played_at)
		SELECT u.id, d.item, true, 1, now() FROM users u, (VALUES
			('00000000-0000-0000-0000-00000000000a'::uuid), ('00000000-0000-0000-0000-00000000000c'::uuid)) AS d (item)
		WHERE u.name = 'listener'`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var marked int
	var listed []string
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM user_data WHERE song),
		(SELECT array_agg(u.name) FROM user_data_songs_unmarked m JOIN users u ON u.id = m.user_id)`).Scan(&marked, &listed); err != nil {
		t.Fatal(err)
	}
	if marked != 0 || !slices.Equal(listed, []string{"listener"}) {
		t.Errorf("after the upgrade: %d songs marked, users left to mark %v; want none marked, the listener left", marked, listed)
	}
	var kept int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM music_listens) + (SELECT count(*) FROM music_listen_hours) +
		(SELECT count(*) FROM music_listen_months) + (SELECT count(*) FROM music_listen_totals)`).Scan(&kept); err != nil || kept != 0 {
		t.Errorf("music history after the upgrade: %d rows (%v), want none", kept, err)
	}
}
