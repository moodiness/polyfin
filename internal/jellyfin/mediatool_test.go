package jellyfin

import (
	"testing"

	"github.com/moodiness/polyfin/internal/testfs/mediatool"
)

func mediaTool(t *testing.T, real string) fakeProbe {
	t.Helper()
	return fakeProbe{path: mediatool.New(t, real)}
}

func (f fakeProbe) hold(t *testing.T, containing string) {
	t.Helper()
	mediatool.Hold(t, f.path, containing)
}

func (f fakeProbe) release(t *testing.T) {
	t.Helper()
	mediatool.Release(t, f.path)
}

func (f fakeProbe) mark(t *testing.T, what string, run int) {
	t.Helper()
	mediatool.Mark(t, f.path, what, run)
}

func (f fakeProbe) runs() int { return mediatool.Runs(f.path) }
