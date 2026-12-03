package localfiles

import (
	"fmt"
	"path/filepath"
	"testing"
)

// Once a scan stored many files, the planner counts them: statistics taken
// before would plan the folder's listings as holding none of its files,
// until autovacuum's next visit. So after a folder's first scan, and after
// that of a second folder beside it, for each kind of folder.
func TestLargeScansRefreshThePlannersStatistics(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		kind, table, name string
	}{
		{KindMovies, "local_files", "%s %03d (2001).mkv"},
		{KindHomeVideos, "local_videos", "%s/Clip %03d.mp4"},
		{KindMusic, "local_tracks", "%s/Album/%03d Track.mp3"},
	} {
		t.Run(c.kind, func(t *testing.T) {
			t.Parallel()
			e := newEnvWith(t)
			// Nothing is probed: the files hold no media.
			missing := filepath.Join(t.TempDir(), "missing")
			e.service.UseTools(missing, missing)
			files := func(name string, count int) map[string]int {
				files := map[string]int{}
				for i := range count {
					files[fmt.Sprintf(c.name, name, i)] = 1
				}
				return files
			}
			counted := func() float64 {
				t.Helper()
				var rows float64
				if err := e.pool.QueryRow(t.Context(), "SELECT reltuples FROM pg_class WHERE oid = $1::regclass", c.table).Scan(&rows); err != nil {
					t.Fatal(err)
				}
				return rows
			}
			e.folder(c.kind, files("Holiday", 120))
			if rows := counted(); rows != 120 {
				t.Errorf("after the first folder's scan, the planner counts %v rows of %s, want 120", rows, c.table)
			}
			e.folder(c.kind, files("Trip", 200))
			if rows := counted(); rows != 320 {
				t.Errorf("after the second folder's scan, the planner counts %v rows of %s, want 320", rows, c.table)
			}
		})
	}
}

// A new folder far smaller than a tenth of the files already stored is
// analyzed too: its 60 files are more than 50 and a tenth of its own
// files before the scan, none.
func TestASmallNewFolderRefreshesThePlannersStatistics(t *testing.T) {
	t.Parallel()
	e := newEnvWith(t)
	missing := filepath.Join(t.TempDir(), "missing")
	e.service.UseTools(missing, missing)
	files := func(name string, count int) map[string]int {
		files := map[string]int{}
		for i := range count {
			files[fmt.Sprintf("%s %04d (2001).mkv", name, i)] = 1
		}
		return files
	}
	e.folder(KindMovies, files("Holiday", 1000))
	e.folder(KindMovies, files("Trip", 60))
	var rows float64
	if err := e.pool.QueryRow(t.Context(), "SELECT reltuples FROM pg_class WHERE oid = 'local_files'::regclass").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1060 {
		t.Errorf("after the small folder's scan, the planner counts %v rows of local_files, want 1060", rows)
	}
}
