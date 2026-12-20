package mediatool

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReleaseWhileReadingFilter(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test-media.exe")
	Hold(t, path, "http")
	// A test can see the run and release it while the subprocess still
	// has the filter open. Windows refuses to delete an open file.
	filter, err := os.Open(path + ".hold")
	if err != nil {
		t.Fatal(err)
	}
	defer filter.Close()
	Release(t, path)
}
