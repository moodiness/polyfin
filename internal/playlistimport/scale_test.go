package playlistimport

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sync/errgroup"
)

// A CSV of POLYFIN_TEST_IMPORT_SCALE songs (5,000 for the figures of the
// docs) matched against a music folder of as many short tagged files made
// with the FFmpeg of POLYFIN_TEST_FFMPEG, and a music addon that finds a
// tenth of them: nine tenths match the folder, a fifth of those by their
// ISRC, and a tenth the addon. It logs the time, the statements and the
// memory the matching took, then the save. It runs only when both are
// set: it makes thousands of files.
func TestImportScale(t *testing.T) {
	t.Parallel()
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	n, _ := strconv.Atoi(os.Getenv("POLYFIN_TEST_IMPORT_SCALE"))
	if ffmpeg == "" || n <= 0 {
		t.Skip("POLYFIN_TEST_FFMPEG and POLYFIN_TEST_IMPORT_SCALE are not both set")
	}
	dir := t.TempDir()
	base := filepath.Join(t.TempDir(), "base.flac")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=8000:cl=mono", "-t", "0.5", "-c:a", "flac",
		base).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	local := n * 9 / 10
	made := time.Now()
	group := errgroup.Group{}
	group.SetLimit(runtime.NumCPU())
	for i := range local {
		group.Go(func() error {
			artist, album := fmt.Sprintf("Artist %03d", i/50), fmt.Sprintf("Album %04d", i/10)
			path := filepath.Join(dir, artist, album, fmt.Sprintf("%02d Song %05d.flac", i%10+1, i))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			args := []string{"-v", "error", "-i", base, "-c", "copy", "-metadata", "title=Song " + strconv.Itoa(i), "-metadata", "artist=" + artist,
				"-metadata", "album=" + album, "-metadata", "track=" + strconv.Itoa(i%10+1)}
			if i%5 == 0 {
				args = append(args, "-metadata", fmt.Sprintf("ISRC=QZAAA26%05d", i))
			}
			if out, err := exec.Command(ffmpeg, append(args, path)...).CombinedOutput(); err != nil {
				return fmt.Errorf("%w: %s", err, out)
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d files made in %v", local, time.Since(made))

	scanned := time.Now()
	e := newRealEnv(t, dir, ffmpeg)
	t.Logf("folder added and scanned in %v", time.Since(scanned))
	e.lib.SetPacing(1_000_000, time.Second)
	ctx := t.Context()

	var csv strings.Builder
	csv.WriteString("Title,Artist,Album,Duration,ISRC\n")
	for i := range n {
		switch {
		case i >= local:
			title := fmt.Sprintf("Remote Song %05d", i)
			e.addon.songs["Remote Artist "+title] = []map[string]any{{"id": "r" + strconv.Itoa(i), "title": title, "artist": "Remote Artist",
				"duration": 200}}
			fmt.Fprintf(&csv, "%s,Remote Artist,,3:20,\n", title)
		case i%5 == 0:
			// Named otherwise, found by ISRC alone.
			fmt.Fprintf(&csv, "Renamed %05d,Someone,,,QZAAA26%05d\n", i, i)
		default:
			fmt.Fprintf(&csv, "Song %d,Artist %03d,Album %04d,0.5,\n", i, i/50, i/10)
		}
	}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	var peak atomic.Uint64
	stop := make(chan struct{})
	var sampling sync.WaitGroup
	sampling.Go(func() {
		var m runtime.MemStats
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
			runtime.ReadMemStats(&m)
			if m.HeapInuse > peak.Load() {
				peak.Store(m.HeapInuse)
			}
		}
	})
	statementsBefore := e.counted.n.Load()
	start := time.Now()
	imp, err := e.s.Begin(ctx, e.member, Request{Source: SourceFile, FileName: "big.csv", File: []byte(csv.String())})
	if err != nil {
		t.Fatal(err)
	}
	begun := time.Since(start)
	imp = e.await(imp.ID)
	matched := time.Since(start)
	close(stop)
	sampling.Wait()
	runtime.ReadMemStats(&after)
	polls := e.polls.Load()
	statements := e.counted.n.Load() - statementsBefore - polls
	if imp.State != StateReady || imp.Counts.Matched != n {
		t.Fatalf("import %+v", imp)
	}
	t.Logf("%d entries: the request answered in %v; matched in %v, %d statements (and %d polls of the test), %.0f MiB allocated, "+
		"heap at most %.0f MiB (%.0f MiB before), %d searches of the addon",
		n, begun, matched, statements, polls, float64(after.TotalAlloc-before.TotalAlloc)/(1<<20), float64(peak.Load())/(1<<20),
		float64(before.HeapInuse)/(1<<20), e.addon.searches.Load())

	statementsBefore = e.counted.n.Load()
	start = time.Now()
	saved, err := e.s.Save(ctx, e.member, imp.ID, "", FollowNone)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("saved %d songs in %v, %d statements", saved.SyncAdded, time.Since(start), e.counted.n.Load()-statementsBefore)
}
