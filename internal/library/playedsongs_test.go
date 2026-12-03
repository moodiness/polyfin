package library

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// After the upgrade that marks songs in the user data, those kept before
// are marked in the background, a batch at a time: a stop resumes where
// it was, and the end is logged once. Until a user's are all marked, their
// played songs are not listed from the user data, so that the library
// lists them as before.
func TestTheSongsOfTheUserDataKeptBeforeAreMarked(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	db := e.service.db
	// The user data as the upgrade leaves it: five tracks and a movie of
	// the administrator's, a track of the member's, none marked.
	if _, err := db.Exec(ctx, `INSERT INTO items (id, key, kind, data) VALUES
			('00000000-0000-0000-0000-0000000000a1', 'track|addon|1', 'track', '{}'),
			('00000000-0000-0000-0000-0000000000a2', 'track|addon|2', 'track', '{}'),
			('00000000-0000-0000-0000-0000000000a3', 'movie|addon|3', 'movie', '{}'),
			('00000000-0000-0000-0000-0000000000a4', 'track|addon|4', 'track', '{}'),
			('00000000-0000-0000-0000-0000000000a5', 'track|addon|5', 'track', '{}'),
			('00000000-0000-0000-0000-0000000000a6', 'track|addon|6', 'track', '{}')
		ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{`INSERT INTO user_data (user_id, item_id, played, play_count)
		SELECT $1::uuid, id, true, 1 FROM items WHERE key LIKE '%|addon|%'
		UNION ALL SELECT $2::uuid, '00000000-0000-0000-0000-0000000000a2', true, 1`,
		"INSERT INTO user_data_songs_unmarked (user_id) VALUES ($1), ($2)"} {
		if _, err := db.Exec(ctx, statement, e.admin.ID, e.member.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, err := e.service.PlayedSongs(ctx, e.admin, accounts.ID{}, false, 0, 10); ok || err != nil {
		t.Errorf("the played songs of a user whose songs are not marked: listed (%v), want them left to the library", err)
	}

	// Polyfin stops after a first batch of the administrator's.
	read, marked, last, err := e.service.markSongBatch(ctx, e.admin.ID, accounts.ID{}, 3)
	if err != nil || read != 3 || marked != 2 || last != (accounts.ID{15: 0xa3}) {
		t.Fatalf("the first batch: %d read, %d marked, up to %v (%v)", read, marked, last, err)
	}
	var after accounts.ID
	if err := db.QueryRow(ctx, "SELECT after FROM user_data_songs_unmarked WHERE user_id = $1", e.admin.ID).Scan(&after); err != nil || after != last {
		t.Errorf("where the administrator's marking is: %v (%v), want %v", after, err, last)
	}

	// Started again, it goes on from there, then says once that it is done.
	var logs bytes.Buffer
	e.service.logger = slog.New(slog.NewTextHandler(&logs, nil))
	for range 2 {
		e.service.MarkSongs(ctx)
	}
	if done := strings.Count(logs.String(), "The songs of the user data kept before are marked"); done != 1 ||
		!strings.Contains(logs.String(), "users=2 songs=4") {
		t.Errorf("logged %d times that the songs are marked: %s", done, logs.String())
	}
	// Every track of the user data is a song, and nothing else is.
	var songs, wrong, left int
	if err := db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE d.song), count(*) FILTER (WHERE d.song <> (i.kind = 'track')),
			(SELECT count(*) FROM user_data_songs_unmarked)
		FROM user_data d JOIN items i ON i.id = d.item_id`).Scan(&songs, &wrong, &left); err != nil || songs != 6 || wrong != 0 || left != 0 {
		t.Errorf("%d songs marked, %d rows wrong, %d users left (%v); want the 6 songs, none left", songs, wrong, left, err)
	}
	if _, ok, err := e.service.PlayedSongs(ctx, e.admin, accounts.ID{}, false, 0, 10); !ok || err != nil {
		t.Errorf("the played songs once marked: not listed from the user data (%v)", err)
	}
}

// lockedLog is a log that the marking writes while the test reads it.
type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// A marking that fails is tried again, later and later, until it goes
// through: the failures say so once, and the end once.
func TestAFailedMarkingOfSongsIsTriedAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	db := e.service.db
	if _, err := db.Exec(ctx, `INSERT INTO items (id, key, kind, data) VALUES
			('00000000-0000-0000-0000-0000000000b1', 'track|addon|b1', 'track', '{}'),
			('00000000-0000-0000-0000-0000000000b2', 'track|addon|b2', 'track', '{}'),
			('00000000-0000-0000-0000-0000000000b3', 'track|addon|b3', 'track', '{}')
		ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"INSERT INTO user_data (user_id, item_id, played) SELECT $1::uuid, id, true FROM items WHERE key LIKE 'track|addon|b%'",
		"INSERT INTO user_data_songs_unmarked (user_id) VALUES ($1)",
	} {
		if _, err := db.Exec(ctx, statement, e.admin.ID); err != nil {
			t.Fatal(err)
		}
	}
	// The marking cannot read what is left to mark.
	if _, err := db.Exec(ctx, "ALTER TABLE user_data_songs_unmarked RENAME TO user_data_songs_away"); err != nil {
		t.Fatal(err)
	}
	logs := &lockedLog{}
	e.service.logger = slog.New(slog.NewTextHandler(logs, nil))
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.service.markSongsUntilDone(ctx, 2, 5*time.Millisecond, 20*time.Millisecond)
	}()
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(logs.String(), "tried again"); {
		if time.Now().After(deadline) {
			t.Fatalf("no failure logged: %s", logs.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Several attempts fail, then the marking can go on.
	time.Sleep(100 * time.Millisecond)
	if _, err := db.Exec(ctx, "ALTER TABLE user_data_songs_away RENAME TO user_data_songs_unmarked"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("the marking did not end: %s", logs.String())
	}
	if failed, ended := strings.Count(logs.String(), "tried again"), strings.Count(logs.String(), "are marked"); failed != 1 || ended != 1 {
		t.Errorf("logged %d failures and %d ends, want one each: %s", failed, ended, logs.String())
	}
	var songs, left int
	if err := db.QueryRow(ctx, "SELECT (SELECT count(*) FROM user_data WHERE song), (SELECT count(*) FROM user_data_songs_unmarked)").
		Scan(&songs, &left); err != nil || songs != 3 || left != 0 {
		t.Errorf("%d songs marked, %d users left (%v); want 3, none", songs, left, err)
	}
}
