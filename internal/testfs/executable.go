package testfs

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/moodiness/polyfin/internal/process"
)

// MediaTools finds the test FFmpeg and its sibling ffprobe, including
// the executable suffix on Windows.
func MediaTools(t testing.TB) (ffmpeg, ffprobe string) {
	t.Helper()
	ffmpeg = os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	ffprobe, err := exec.LookPath(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"))
	if err != nil {
		t.Skip("no ffprobe next to POLYFIN_TEST_FFMPEG", err)
	}
	return ffmpeg, ffprobe
}

// Executable gives the running test program a new name. TestMain
// dispatches on that name when a test runs it as a subprocess.
func Executable(t testing.TB, path string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Link(self, path); err != nil {
		// The executable and temporary folder can be on different volumes.
		file, err := os.Open(self)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := process.WriteExecutable(path, file, 0o700); err != nil {
			t.Fatal(err)
		}
	}
}
