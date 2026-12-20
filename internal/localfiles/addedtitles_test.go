package localfiles

import (
	"log/slog"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// toldAdded collects what a service tells of the titles its scans add.
func toldAdded(s *Service) func() [][]accounts.ID {
	var mu sync.Mutex
	var told [][]accounts.ID
	s.UseAdded(func(items []accounts.ID) {
		mu.Lock()
		defer mu.Unlock()
		told = append(told, slices.Clone(items))
	})
	return func() [][]accounts.ID {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(told)
	}
}

// Overlapping files for consecutive pairs of episodes contribute each
// episode once. The limit applies after their identifiers are expanded.
func TestAddedEpisodesAreUniqueBeforeTheLimit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	addon, _ := e.folder(KindShows, nil)
	told := toldAdded(e.service)
	at := time.Now().Add(-time.Minute)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO local_files (addon_id, path, size, modified, unit, title,
			season, episode, last_episode, stremio_id, name, matched_by, added_at)
		SELECT $1, i || '.mkv', 1, now(), 'Show', 'Show', 1, i, i+1, 'tt0050000', 'Show', 'name', now()
		FROM generate_series(1, $2) i`, addon.ID, maxAddedTold+1); err != nil {
		t.Fatal(err)
	}
	e.service.tellAdded(t.Context(), addon.ID, KindShows, at)
	got := told()
	if len(got) != 1 || len(got[0]) != maxAddedTold {
		t.Fatalf("got %v", got)
	}
	for i, id := range got[0] {
		if id != library.EpisodeItemID(episodeVideoID("tt0050000", 1, i+1)) {
			t.Errorf("episode %d out of order", i+1)
		}
	}
}

func BenchmarkTellAdded(b *testing.B) {
	pool := migrated.New(b)
	ctx := b.Context()
	var id accounts.ID
	if err := pool.QueryRow(ctx, `WITH folder AS (INSERT INTO addons (kind, manifest_url, manifest, position)
			VALUES ('local', '/media/movies', '{}', 1) RETURNING id)
		INSERT INTO local_folders (addon_id, kind) SELECT id, 'movies' FROM folder RETURNING addon_id`).Scan(&id); err != nil {
		b.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO local_files (addon_id, path, size, modified, unit, title, stremio_id, name, matched_by, added_at)
		SELECT $1, i || '.mkv', 1, now(), i || '.mkv', 'Movie', 'tt' || (1000000+i), 'Movie', 'name', now()
		FROM generate_series(1, 10000) i`, id); err != nil {
		b.Fatal(err)
	}
	service := &Service{db: pool, logger: slog.New(slog.DiscardHandler)}
	count := 0
	service.UseAdded(func(ids []accounts.ID) { count = len(ids) })
	at := time.Now().Add(-time.Minute)
	for b.Loop() {
		count = 0
		service.tellAdded(ctx, id, KindMovies, at)
		if count != maxAddedTold {
			b.Fatalf("told %d movies", count)
		}
	}
}

// A folder's first scan tells nothing, however much it holds. A later scan
// tells each movie it found new once, a .strm file's included, and not
// another version of a movie the folder had; a scan finding nothing new
// tells nothing.
func TestNewMoviesAreToldAfterTheFirstScan(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	told := toldAdded(e.service)
	ctx := t.Context()
	addon, dir := e.folder(KindMovies, map[string]int{"The General (1926).mkv": 10})
	if got := told(); len(got) != 0 {
		t.Fatalf("the first scan told %v", got)
	}

	write(t, filepath.Join(dir, "The Gold Rush (1925).mkv"), 10)
	write(t, filepath.Join(dir, "The General (1926)", "The General (1926) - 1080p.mkv"), 20)
	writeStrm(t, dir, "Nosferatu (1922).strm", "https://cdn.example/v/nosferatu.mp4", time.Now())
	if err := e.service.Scan(ctx, addon.ID); err != nil {
		t.Fatal(err)
	}
	want := [][]accounts.ID{{library.TitleItemID(library.KindMovie, "tt0013442"), library.TitleItemID(library.KindMovie, "tt0015864")}}
	if got := told(); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("the second scan told %v, want Nosferatu and The Gold Rush %v", got, want)
	}

	if err := e.service.Scan(ctx, addon.ID); err != nil {
		t.Fatal(err)
	}
	if got := told(); len(got) != 1 {
		t.Errorf("a scan finding nothing new told %v", got[1:])
	}
}

// A show's episode found after the folder's first scan is told as the
// episode's item.
func TestNewEpisodesOfLocalShowsAreTold(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	told := toldAdded(e.service)
	addon, dir := e.folder(KindShows, map[string]int{"The Canyon Kid/Season 1/The Canyon Kid S01E01.mkv": 10})
	write(t, filepath.Join(dir, "The Canyon Kid/Season 1/The Canyon Kid S01E02.mkv"), 10)
	if err := e.service.Scan(t.Context(), addon.ID); err != nil {
		t.Fatal(err)
	}
	want := [][]accounts.ID{{library.EpisodeItemID("tt0050000:1:2")}}
	if got := told(); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("told %v, want the second episode %v", got, want)
	}
}
