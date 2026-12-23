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

//nolint:paralleltest // sets GORACE for the whole process
func TestHelperExitPreservesRaceOptions(t *testing.T) {
	for _, tt := range []struct{ flags, want string }{
		{"", "atexit_sleep_ms=0"},
		{"halt_on_error=1", "atexit_sleep_ms=0 halt_on_error=1"},
		{"atexit_sleep_ms=50 exitcode=13", "atexit_sleep_ms=50 exitcode=13"},
	} {
		t.Setenv("GORACE", tt.flags)
		Run()
		if got := os.Getenv("GORACE"); got != tt.want {
			t.Errorf("GORACE %q: helpers inherited %q, want %q", tt.flags, got, tt.want)
		}
	}
}
