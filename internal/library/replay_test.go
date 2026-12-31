package library

import (
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/stremio"
)

// A new listing wins even on a partial overlap. The old guide can still
// fill a gap whose edges touch both new listings, or a whole missing channel.
func TestReplayKeepsOnlyGapsInEachChannelsArchive(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	key := e.tvCatalog(addons.Shared(), stremio.Meta{ID: "tv:one", Type: "tv", Name: "One"})
	if _, err := e.addons.SetGuide(ctx, addons.Shared(), key, "https://guide.example/list.xml"); err != nil {
		t.Fatal(err)
	}
	g := e.guideOf(addons.Shared(), key).Guide
	g.Generation = 1
	tx, err := e.service.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO live_guide_programmes (guide_id, generation, xmltv_id, starts_at, ends_at, title, search)
		SELECT $1, gen, channel, $2::timestamptz + a * interval '1 minute', $2::timestamptz + b * interval '1 minute', title, lower(title)
		FROM (VALUES
			(1, 'one', -130, -120, 'Expired'),
			(1, 'one', -120, -90, 'Overlap'),
			(1, 'one', -60, -30, 'Gap'),
			(1, 'one', -30, 0, 'Replaced'),
			(1, 'one', -10, 5, 'Live'),
			(1, 'two', -90, -60, 'Too old'),
			(1, 'two', -30, 0, 'Missing'),
			(1, 'three', -30, 0, 'No archive'),
			(2, 'one', -91, -60, 'Left'),
			(2, 'one', -30, -10, 'Right'),
			(2, 'one', -20, 1, 'Extended'),
			(2, 'two', 0, 30, 'Next'),
			(3, 'one', -60, -30, 'Other generation')
		) programmes(gen, channel, a, b, title)`, g.ID, at)
	if err != nil {
		t.Fatal(err)
	}
	n, err := keepArchived(ctx, tx, g, 2, at, map[string]time.Duration{"one": 2 * time.Hour, "two": time.Hour})
	if err != nil || n != 2 {
		t.Fatalf("copied %d programmes, want 2: %v", n, err)
	}
	var titles string
	var searchable bool
	if err := tx.QueryRow(ctx, `SELECT string_agg(title, ',' ORDER BY title), bool_and(search IS NOT DISTINCT FROM lower(title))
		FROM live_guide_programmes WHERE guide_id = $1 AND generation = 2`, g.ID).Scan(&titles, &searchable); err != nil {
		t.Fatal(err)
	}
	if titles != "Extended,Gap,Left,Missing,Next,Right" || !searchable {
		t.Fatalf("after refresh: %q, all search keys preserved: %t", titles, searchable)
	}
}

func TestOldGuideTitlesUseTheSameSearchLimitAsDownloads(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	key := e.tvCatalog(addons.Shared(), stremio.Meta{ID: "tv:one", Type: "tv", Name: "One"})
	if _, err := e.addons.SetGuide(ctx, addons.Shared(), key, "https://guide.example/list.xml"); err != nil {
		t.Fatal(err)
	}
	g := e.guideOf(addons.Shared(), key).Guide
	title := strings.Repeat("Été ", maxFoldedTitle)
	if _, err := e.service.db.Exec(ctx, `INSERT INTO live_guide_programmes (guide_id, generation, xmltv_id, starts_at, ends_at, title)
		VALUES ($1, 0, 'one', now(), now() + interval '1 hour', $2)`, g.ID, title); err != nil {
		t.Fatal(err)
	}
	if err := e.service.foldGuideTitles(ctx); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := e.service.db.QueryRow(ctx, "SELECT search FROM live_guide_programmes WHERE guide_id = $1", g.ID).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := iptv.Fold(clipBytes(title, maxFoldedTitle)); got != want {
		t.Errorf("search key is %d bytes, want the same %d bytes as a download", len(got), len(want))
	}
}
