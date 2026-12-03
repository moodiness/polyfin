package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localfiles"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/tasks"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// analyzer analyzes nothing: it keeps the files of the versions it is
// asked to analyze, in order, as analyzed, and runs during, when set, at
// each analysis.
type analyzer struct {
	mu       sync.Mutex
	analyzed map[accounts.ID]bool
	files    []string
	during   func()
}

func (a *analyzer) ReadsInput(library.Version) bool { return false }

func (a *analyzer) Analyzed(_ context.Context, version accounts.ID) (media.Analysis, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return media.Analysis{}, a.analyzed[version]
}

func (a *analyzer) Analyze(_ context.Context, version library.Version) (media.Analysis, error) {
	a.mu.Lock()
	a.analyzed[version.ID] = true
	a.files = append(a.files, version.Filename)
	during := a.during
	a.mu.Unlock()
	if during != nil {
		during()
	}
	return media.Analysis{}, nil
}

// take returns the files analyzed since the last take.
func (a *analyzer) take() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	files := a.files
	a.files = nil
	return files
}

// Analyze local movies analyzes, while a quality badge is chosen and
// Badges on posters is on, the local movies' files not analyzed yet, one
// at a time, and stops once the badges are off; it reads nothing while
// they are, and leaves episodes alone, walking into no series.
func TestAnalyzeLocalMoviesTask(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	sent := &statements{}
	config := migrated.New(t).Config()
	config.ConnConfig.Tracer = sent
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store, err := accounts.Open(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	client := stremio.NewClient("test")
	addonStore := addons.New(pool, client)
	lib := library.New(pool, addonStore, client, logger, store.Settings)
	folders := localfiles.New(pool, addonStore, lib, logger, store.Settings, nil)
	t.Cleanup(folders.Close)
	lib.UseLocal(folders)
	folders.UseFiles("http://127.0.0.1:1/files/", "http://127.0.0.1:1/inputs/")
	for kind, files := range map[string][]string{
		localfiles.KindMovies: {"Alpha (2020) {imdb-tt0000101}/Alpha (2020).mkv", "Bravo (2021) {imdb-tt0000102}/Bravo (2021).mkv"},
		localfiles.KindShows:  {"Show (2020) {imdb-tt0000201}/Season 01/Show (2020) - S01E01.mkv"},
	} {
		dir := t.TempDir()
		for _, file := range files {
			path := filepath.Join(dir, file)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		folder, err := folders.Add(ctx, localfiles.NewFolder{Name: kind, Path: dir, Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		if err := folders.Scan(ctx, folder.ID); err != nil {
			t.Fatal(err)
		}
	}
	// The folders hold an episode as well as the movies.
	var held []string
	if err := lib.LocalVersions(ctx, accounts.ID{}, func(_ library.Item, version library.Version) error {
		held = append(held, version.Filename)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(held)
	if want := []string{"Alpha (2020).mkv", "Bravo (2021).mkv", "Show (2020) - S01E01.mkv"}; !slices.Equal(held, want) {
		t.Fatalf("the folders hold %q, want %q", held, want)
	}

	files := &analyzer{analyzed: map[accounts.ID]bool{}}
	task := localAnalysisTask(lib, files, store.Settings)
	if task.Key != "AnalyzeLocalMovies" || task.Category != tasks.CategoryLibrary || !task.Heavy || task.Limits.MinInterval != time.Hour ||
		!slices.Equal(task.Triggers, []tasks.Trigger{tasks.Every(time.Hour)}) {
		t.Errorf("not an hourly heavy Library task: %+v", task)
	}
	for _, language := range []string{"en", "fr", "de", "es", "it", "pt-BR"} {
		if text := task.Text[language]; text.Name == "" || text.Description == "" {
			t.Errorf("no %s text: %+v", language, text)
		}
	}
	if name := task.Text["fr"].Name; name != "Analyser les pistes des films locaux" {
		t.Errorf("French name %q", name)
	}
	set := func(on bool, quality ...string) {
		t.Helper()
		settings := store.Settings()
		settings.PosterBadges, settings.PosterQuality = on, quality
		if _, err := store.UpdateSettings(ctx, settings); err != nil {
			t.Fatal(err)
		}
	}
	run := func(want ...string) {
		t.Helper()
		sent.take()
		if err := task.Run(ctx); err != nil {
			t.Fatal(err)
		}
		got := files.take()
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("analyzed %q, want %q", got, want)
		}
	}

	// Badges off, or on without a quality badge: nothing is read.
	for _, on := range []bool{false, true} {
		set(on)
		run()
		if read := sent.take(); len(read) > 0 {
			t.Errorf("badges on %v without quality: %d statements, as %q", on, len(read), read[0])
		}
	}
	set(false, "4k")
	run()
	if read := sent.take(); len(read) > 0 {
		t.Errorf("badges off with 4K chosen: %d statements, as %q", len(read), read[0])
	}

	// On: the movies, not the episode; then nothing more.
	set(true, "4k")
	run("Alpha (2020).mkv", "Bravo (2021).mkv")
	run()

	// Turned off during the walk: it stops at the next file.
	clear(files.analyzed)
	files.during = func() { set(false, "4k") }
	if err := task.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if got := files.take(); len(got) != 1 {
		t.Errorf("analyzed %q once the badges were turned off, want one file", got)
	}
}
