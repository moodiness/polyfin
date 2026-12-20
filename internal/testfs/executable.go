package testfs

import (
	"os"
	"testing"

	"github.com/moodiness/polyfin/internal/process"
)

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
