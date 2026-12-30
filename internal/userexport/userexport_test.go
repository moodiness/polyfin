package userexport

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// chunks records the size of each write it gets.
type chunks struct {
	sizes []int
	data  []byte
}

func (c *chunks) Write(p []byte) (int, error) {
	c.sizes = append(c.sizes, len(p))
	c.data = append(c.data, p...)
	return len(p), nil
}

// A history of years reaches the destination in writes of a bounded size,
// as it is read, never gathered whole before the first write.
func TestWriteStreamsALongHistory(t *testing.T) {
	t.Parallel()
	pool := migrated.New(t)
	ctx := t.Context()
	var user accounts.ID
	if err := pool.QueryRow(ctx, "INSERT INTO users (name, password_hash) VALUES ('robin', 'x') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	const plays = 20000
	if _, err := pool.Exec(ctx, `INSERT INTO playback_history (user_id, item_id, kind, name, app, device, started_at, ended_at, played_seconds)
		SELECT $1, gen_random_uuid(), 'movie', 'The Quiet Orchard ' || n, 'Polyfin Test App', 'Den TV',
			timestamptz '2020-01-01' + n * interval '1 hour', timestamptz '2020-01-01' + n * interval '1 hour' + interval '50 minutes', 3000
		FROM generate_series(1, $2) n`, user, plays); err != nil {
		t.Fatal(err)
	}
	out := &chunks{}
	if err := New(pool, func(s string) string { return s }).Write(ctx, out, user, Server{Name: "Polyfin", Version: "1.2.3"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(out.data) < 4*bufferBytes {
		t.Fatalf("the export is %d bytes, too short to tell", len(out.data))
	}
	for _, size := range out.sizes {
		if size > bufferBytes {
			t.Fatalf("a write of %d bytes, over %d: the export was gathered before it was written", size, bufferBytes)
		}
	}
	var got struct {
		Format          int               `json:"format"`
		PlaybackHistory []json.RawMessage `json:"playbackHistory"`
	}
	if err := json.Unmarshal(out.data, &got); err != nil {
		t.Fatalf("the export is not JSON: %v", err)
	}
	if got.Format != Format || len(got.PlaybackHistory) != plays {
		t.Errorf("format %d with %d playbacks, want %d", got.Format, len(got.PlaybackHistory), plays)
	}
}

func TestWriteRefusesAnUnknownUserBeforeWriting(t *testing.T) {
	t.Parallel()
	pool := migrated.New(t)
	out := &chunks{}
	err := New(pool, func(s string) string { return s }).Write(t.Context(), out, accounts.ID{1}, Server{}, time.Now())
	if !errors.Is(err, ErrNotFound) || len(out.data) != 0 {
		t.Errorf("Write = %v after %d bytes, want ErrNotFound before any", err, len(out.data))
	}
}

func TestSeriesGroupsExportOnlyTheViewersChoices(t *testing.T) {
	t.Parallel()
	pool := migrated.New(t)
	ctx := t.Context()
	var viewer accounts.ID
	for _, name := range []string{"kim", "alex"} {
		var user accounts.ID
		if err := pool.QueryRow(ctx, `WITH person AS (
			INSERT INTO users (name, password_hash, combine_continue_watching, watching_apps) VALUES ($1, 'x', $1 = 'alex', 'separate') RETURNING id
		), enabled AS (
			INSERT INTO version_choice_users (user_id, series_groups) SELECT id, true FROM person RETURNING user_id
		) INSERT INTO version_choices (user_id, item_id, version_id, series_id, group_id)
			SELECT user_id, gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), user_id FROM enabled RETURNING user_id`, name).Scan(&user); err != nil {
			t.Fatal(err)
		}
		viewer = user
	}
	out := &chunks{}
	if err := New(pool, func(s string) string { return s }).Write(ctx, out, viewer, Server{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Preferences struct {
			RememberVersions, SeriesGroups, CombineContinueWatching bool
			WatchingApps                                            string
			VersionChoices                                          []struct{ VersionID, SeriesID, ReleaseGroupID string }
		}
	}
	if err := json.Unmarshal(out.data, &got); err != nil {
		t.Fatal(err)
	}
	p := got.Preferences
	if !p.RememberVersions || !p.SeriesGroups || !p.CombineContinueWatching || p.WatchingApps != "separate" || len(p.VersionChoices) != 1 {
		t.Fatalf("unexpected preferences %+v", p)
	}
	if c := p.VersionChoices[0]; c.VersionID == "" || c.SeriesID == "" || c.ReleaseGroupID != viewer.String() {
		t.Fatalf("unexpected choice %+v", c)
	}
}
