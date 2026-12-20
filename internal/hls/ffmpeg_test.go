package hls

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/moodiness/polyfin/internal/process"
)

// Build one native stand-in for the package. A separate program keeps the
// test runner's flags, output and race detector exit delay out of FFmpeg's
// pipes and the live restart timings.
var fixtureBinary = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "hls-fixture-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "ffmpeg.exe")
	if out, err := exec.Command("go", "build", "-o", path, "./testdata/ffmpeg.go").CombinedOutput(); err != nil {
		return nil, fmt.Errorf("building the FFmpeg fixture: %w: %s", err, out)
	}
	return os.ReadFile(path)
})

// Each test gets a private executable named for the behavior it needs and
// files alongside it for its input and the runs it records.
func fixtureFFmpeg(t *testing.T, mode, input string) string {
	t.Helper()
	binary, err := fixtureBinary()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), mode+".exe")
	if err := process.WriteExecutable(path, bytes.NewReader(binary), 0o700); err != nil {
		t.Fatal(err)
	}
	if input != "" {
		if err := os.WriteFile(path+".input", []byte(input), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}
