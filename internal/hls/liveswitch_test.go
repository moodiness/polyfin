package hls

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/process"
)

// switchingFFmpeg writes a script that runs as FFmpeg's HLS muxer would
// for a moment, as fakeLiveFFmpeg does, its input telling how: one naming
// silent.ts fails before writing a segment, one naming fail.ts fails once
// it wrote one, any other ends cleanly once it wrote one.
func switchingFFmpeg(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake FFmpeg is a shell script")
	}
	script := `#!/bin/sh
case "$*" in *"-f hls"*) ;; *) exit 0 ;; esac
case "$*" in *silent.ts*) exit 1 ;; esac
input="$*"
start=0; flags=""; playlist=""
while [ $# -gt 0 ]; do
  case "$1" in
    -start_number) start=$2; shift ;;
    -hls_flags) flags=$2; shift ;;
  esac
  playlist=$1
  shift
done
dir=$(dirname "$playlist")
printf 'segment' > "$dir/$start.ts"
{ printf '#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:%s\n' "$start"
  case "$flags" in *discont_start*) printf '#EXT-X-DISCONTINUITY\n' ;; esac
  printf '#EXTINF:3,\n%s.ts\n' "$start"
} > "$playlist"
case "$input" in *fail.ts*) exit 1 ;; esac
exit 0
`
	path := filepath.Join(t.TempDir(), "ffmpeg")
	if err := process.WriteExecutable(path, strings.NewReader(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// switchingManager is a Manager running switchingFFmpeg.
func switchingManager(t *testing.T) *Manager {
	t.Helper()
	m, err := NewManager(switchingFFmpeg(t), t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

// switchTo is a Remux.Switch going on from an input named input, which
// switches the same way; switches counts its calls.
func switchTo(input string, switches *atomic.Int32) func(context.Context, int) (Remux, func(), error) {
	var next func(context.Context, int) (Remux, func(), error)
	next = func(context.Context, int) (Remux, func(), error) {
		switches.Add(1)
		return Remux{Input: input, Video: 0, Audio: -1, Format: TS, Switch: next}, func() {}, nil
	}
	return next
}

// A live encoding goes on from another source 3 times at most, however
// often its stream ends: past them, it reads its last source again.
func TestALiveEncodingGoesOnFromAnotherSource3TimesAtMost(t *testing.T) {
	t.Parallel()
	m := switchingManager(t)
	var switches atomic.Int32
	open := func(context.Context) (Remux, func(), error) {
		return Remux{Input: "http://127.0.0.1:1/a.ts", Video: 0, Audio: -1, Format: TS, Switch: switchTo("http://127.0.0.1:1/b.ts", &switches)},
			func() {}, nil
	}
	key := Key{Session: "s", Audio: -1, Format: TS, User: "alice"}
	uri := func(name string) string { return name }
	// Each run ends at once: 3 switches, then the stream is read again,
	// a second apart.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := m.LivePlaylist(t.Context(), key, open, uri, 1); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got := switches.Load(); got != liveSwitches {
		t.Errorf("the encoding went on from another source %d times, want %d", got, liveSwitches)
	}
}

// A run its source refused, as when a recording took the tuner, is
// answered as without another source: the encoding does not go on from
// another.
func TestARefusedLiveRunDoesNotGoOnFromAnotherSource(t *testing.T) {
	t.Parallel()
	m := switchingManager(t)
	var switches atomic.Int32
	refusal := errors.New("the tuner is taken")
	open := func(context.Context) (Remux, func(), error) {
		return Remux{Input: "http://127.0.0.1:1/fail.ts", Video: 0, Audio: -1, Format: TS, Refused: func() error { return refusal },
			Switch: switchTo("http://127.0.0.1:1/b.ts", &switches)}, func() {}, nil
	}
	key := Key{Session: "s", Audio: -1, Format: TS, User: "alice"}
	uri := func(name string) string { return name }
	var err error
	for deadline := time.Now().Add(5 * time.Second); err == nil && time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		_, err = m.LivePlaylist(t.Context(), key, open, uri, 1)
	}
	if !errors.Is(err, refusal) {
		t.Errorf("the refused run answered %v, want its refusal", err)
	}
	// The player asks again, as after any failure.
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		_, _ = m.LivePlaylist(t.Context(), key, open, uri, 1)
	}
	if got := switches.Load(); got != 0 {
		t.Errorf("a refused run went on from another source %d times", got)
	}
}

// A stream that never plays, failing again once its input was opened
// again, goes on from another source rather than failing the play.
func TestALiveStreamThatNeverPlaysGoesOnFromAnotherSource(t *testing.T) {
	t.Parallel()
	m := switchingManager(t)
	var switches, opens atomic.Int32
	open := func(context.Context) (Remux, func(), error) {
		opens.Add(1)
		return Remux{Input: "http://127.0.0.1:1/silent.ts", Video: 0, Audio: -1, Format: TS, Switch: switchTo("http://127.0.0.1:1/b.ts", &switches)},
			func() {}, nil
	}
	key := Key{Session: "s", Audio: -1, Format: TS, User: "alice"}
	uri := func(name string) string { return name }
	playlist, err := m.LivePlaylist(t.Context(), key, open, uri, 1)
	if err != nil || !strings.Contains(string(playlist), ".ts") {
		t.Fatalf("the play failed: %v %s", err, playlist)
	}
	if switches.Load() == 0 || opens.Load() != 2 {
		t.Errorf("the play went on from another source %d times, after %d opens, want after 2", switches.Load(), opens.Load())
	}
}

// A new play of an encoding left lingering by a play that went on from
// other sources 3 times may go on again: the bound is a play's.
func TestANewPlayOfALingeringLiveEncodingMayGoOnAgain(t *testing.T) {
	t.Parallel()
	m := switchingManager(t)
	m.BufferLives(func() LiveBuffer { return LiveBuffer{Length: time.Hour, Bytes: 1 << 30} })
	var switches atomic.Int32
	open := func(context.Context) (Remux, func(), error) {
		return Remux{Input: "http://127.0.0.1:1/a.ts", Video: 0, Audio: -1, Format: TS, Switch: switchTo("http://127.0.0.1:1/b.ts", &switches)},
			func() {}, nil
	}
	uri := func(name string) string { return name }
	play := func(session string) {
		key := Key{Session: session, Audio: -1, Format: TS, User: "alice", PerUser: true}
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if _, err := m.LivePlaylist(t.Context(), key, open, uri, 1); err != nil {
				t.Fatalf("%s: %v", session, err)
			}
		}
	}
	play("first")
	if got := switches.Load(); got != liveSwitches {
		t.Fatalf("the first play went on from another source %d times, want %d", got, liveSwitches)
	}
	m.Stop("first")
	m.mu.Lock()
	lingering := len(m.lives)
	m.mu.Unlock()
	if lingering != 1 {
		t.Fatalf("%d live encodings linger after the first play, want 1", lingering)
	}
	play("second")
	if got := switches.Load() - liveSwitches; got == 0 {
		t.Error("a new play of the lingering encoding never goes on from another source")
	}
}
