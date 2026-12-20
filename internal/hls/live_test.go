package hls

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Live encodings read their source until the app leaves: a user starting
// one more than userLives leaves their oldest, which stops, and the server
// refuses one past serverLives.
func TestLiveEncodingsAreCapped(t *testing.T) {
	t.Parallel()
	m, err := NewManager("ffmpeg-not-installed", t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	open := func(context.Context) (Remux, func(), error) {
		return Remux{Input: "http://127.0.0.1:1/live.m3u8", Audio: -1, Format: TS}, func() {}, nil
	}
	uri := func(name string) string { return name }
	start := func(user string, n int) (Key, error) {
		key := Key{Session: user + "-" + strconv.Itoa(n), Audio: -1, Format: TS, User: user, Version: user + "-channel-" + strconv.Itoa(n)}
		_, err := m.LivePlaylist(t.Context(), key, open, uri, 1)
		return key, err
	}
	live := func(key Key) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.lives[key.channel()] != nil
	}
	var keys []Key
	for n := range userLives + 1 {
		key, _ := start("alice", n)
		keys = append(keys, key)
	}
	if live(keys[0]) {
		t.Error("alice's oldest live encoding still runs past the limit")
	}
	for _, key := range keys[1:] {
		if !live(key) {
			t.Errorf("%s was stopped", key.Session)
		}
	}
	for n := range serverLives - userLives {
		if _, err := start("user"+strconv.Itoa(n), 0); errors.Is(err, ErrBusy) {
			t.Fatalf("refused below the server's limit, at %d", n)
		}
	}
	if _, err := start("bob", 0); !errors.Is(err, ErrBusy) {
		t.Errorf("one live encoding past the server's limit: %v, want ErrBusy", err)
	}
}

// fakeLiveFFmpeg writes one numbered segment and records each live run.
func fakeLiveFFmpeg(t *testing.T) (string, func() []string) {
	t.Helper()
	path := fixtureFFmpeg(t, "live", "")
	return path, func() []string {
		data, _ := os.ReadFile(path + ".runs")
		return strings.FieldsFunc(string(data), func(r rune) bool { return r == '\n' })
	}
}

// A live stream has no end: an input that ends is read again after a
// short backoff, numbering segments on with a discontinuity, and the
// playlist never says the stream ended.
func TestInterruptedLiveStreamsAreReadAgain(t *testing.T) {
	t.Parallel()
	ffmpeg, runs := fakeLiveFFmpeg(t)
	m, err := NewManager(ffmpeg, t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	opens := 0
	open := func(context.Context) (Remux, func(), error) {
		opens++
		return Remux{Input: "http://127.0.0.1:1/live.ts", Video: 0, Audio: -1, Format: TS}, func() {}, nil
	}
	key := Key{Session: "s", Audio: -1, Format: TS, User: "alice"}
	uri := func(name string) string { return name }
	first, err := m.LivePlaylist(t.Context(), key, open, uri, 1)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(first), "ENDLIST") {
		t.Errorf("the playlist ends: %s", first)
	}
	deadline := time.Now().Add(5 * time.Second)
	var playlist []byte
	for len(runs()) < 2 || !strings.Contains(string(playlist), "1.ts") {
		if time.Now().After(deadline) {
			t.Fatalf("the stream was not read again: %d runs, %s", len(runs()), playlist)
		}
		time.Sleep(100 * time.Millisecond)
		if playlist, err = m.LivePlaylist(t.Context(), key, open, uri, 1); err != nil {
			t.Fatal(err)
		}
	}
	second := runs()[1]
	if !strings.Contains(second, "-start_number 1") || !strings.Contains(second, "discont_start") || !strings.Contains(second, "-hls_init_time 1") {
		t.Errorf("the second run: %s", second)
	}
	if strings.Contains(string(playlist), "ENDLIST") || !strings.Contains(string(playlist), "DISCONTINUITY") {
		t.Errorf("the playlist after a restart: %s", playlist)
	}
	// A clean end is no failure: the input is kept, not opened again.
	if opens != 1 {
		t.Errorf("the input was opened %d times", opens)
	}
}

// heldLiveFFmpeg writes its first segment immediately, then waits for
// release.N before publishing each subsequent segment.
func heldLiveFFmpeg(t *testing.T) (ffmpeg, release string) {
	t.Helper()
	ffmpeg = fixtureFFmpeg(t, "held", "")
	return ffmpeg, ffmpeg + ".release"
}

// The first playlist of a live encoding waits for the segments the app
// asks for, and for a lead of two segments of four seconds, so that the
// player, which starts at its first segment, stays ahead of FFmpeg; the
// next ones are answered at once.
func TestTheFirstLivePlaylistWaitsForALead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		minSegments int
		// released is how many segments after the first FFmpeg writes;
		// listed, how many the first playlist must list.
		released, listed int
	}{
		{"an app asking for one segment", 1, 1, 2},
		{"an app asking for three", 3, 2, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ffmpeg, release := heldLiveFFmpeg(t)
			m, err := NewManager(ffmpeg, t.TempDir(), slog.New(slog.DiscardHandler))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(m.Close)
			open := func(context.Context) (Remux, func(), error) {
				return Remux{Input: "http://127.0.0.1:1/live.ts", Video: 0, Audio: -1, Format: TS}, func() {}, nil
			}
			key := Key{Session: "s", Audio: -1, Format: TS, User: "alice"}
			uri := func(name string) string { return name }
			answered := make(chan []byte, 1)
			go func() {
				playlist, err := m.LivePlaylist(t.Context(), key, open, uri, tc.minSegments)
				if err != nil {
					t.Error(err)
				}
				answered <- playlist
			}()
			// FFmpeg writes its next segments only once released: a
			// playlist answered before lists too few. Each is released
			// after a while unanswered, which only a playlist that waits
			// needs.
			var first []byte
			for n := 1; first == nil; n++ {
				select {
				case first = <-answered:
				case <-time.After(2 * time.Second):
					if n > tc.released {
						t.Fatalf("no playlist after %d segments", n)
					}
					if err := os.WriteFile(release+"."+strconv.Itoa(n), nil, 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			if got := strings.Count(string(first), "#EXTINF"); got != tc.listed {
				t.Fatalf("the first playlist lists %d segments, want %d: %s", got, tc.listed, first)
			}
			// The next playlist does not wait for another segment.
			next, err := m.LivePlaylist(t.Context(), key, open, uri, tc.minSegments)
			if err != nil || strings.Count(string(next), "#EXTINF") != tc.listed {
				t.Errorf("the next playlist: %v %s", err, next)
			}
		})
	}
}

// The backoff between quick runs grows from a second to four, and a
// stream read again too often gives up.
func TestLiveRestartsBackOffAndGiveUp(t *testing.T) {
	t.Parallel()
	for quick, want := range []time.Duration{time.Second, time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second} {
		if got := liveBackoff(quick); got != want {
			t.Errorf("after %d quick runs: %s, want %s", quick, got, want)
		}
	}
	m, err := NewManager("ffmpeg-not-installed", t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	l := &live{m: m, key: Key{Session: "s"}, dir: t.TempDir(), release: func() {}}
	now := time.Now()
	for range liveRestarts {
		l.restarts = append(l.restarts, now)
	}
	done := make(chan struct{})
	close(done)
	l.run = &liveRun{started: now.Add(-time.Minute), ended: now.Add(-30 * time.Second), done: done, err: ErrInterrupted}
	if _, err := l.ensure(t.Context(), nil); !errors.Is(err, ErrStopped) {
		t.Errorf("past the restarts allowed: %v", err)
	}
}

func TestFailedLiveReopenReleasesTheInputOnce(t *testing.T) {
	t.Parallel()
	m := newFoldersManager(t)
	released := 0
	l := &live{m: m, dir: t.TempDir(), release: func() { released++ }}
	done := make(chan struct{})
	close(done)
	end := time.Now().Add(-time.Minute)
	l.run = &liveRun{started: end.Add(-time.Second), ended: end, done: done, cancel: func() {}, err: errors.New("short probe failed")}
	failed := errors.New("input no longer available")
	open := func(context.Context) (Remux, func(), error) { return Remux{}, nil, failed }
	if _, err := l.ensure(t.Context(), open); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	l.stop()
	if released != 1 {
		t.Errorf("released the input %d times, want once", released)
	}
}

// Leaving a channel someone else watches frees a user's place, but the
// server still has to run it for that other viewer.
func TestLeavingASharedChannelDoesNotFreeAServerSlot(t *testing.T) {
	t.Parallel()
	m := newFoldersManager(t)
	for _, user := range []string{"alice", "bob"} {
		if _, _, err := m.watch(Key{Version: "shared", User: user, Session: user}); err != nil {
			t.Fatal(err)
		}
	}
	m.mu.Lock()
	for i := range serverLives - 1 {
		user := "other" + strconv.Itoa(i)
		if i < userLives-1 {
			user = "alice"
		}
		m.recordings[Key{User: user, Session: strconv.Itoa(i)}] = func() {}
	}
	m.mu.Unlock()
	next := Key{User: "alice", Session: "next", Version: "new"}
	if _, _, err := m.watch(next); !errors.Is(err, ErrBusy) {
		t.Errorf("another channel at the server limit: %v", err)
	}
	if release, err := m.takeLiveSlot(next, func() {}); !errors.Is(err, ErrBusy) {
		if release != nil {
			release()
		}
		t.Errorf("another recording at the server limit: %v", err)
	}
	m.Stop("bob")
	if release, err := m.takeLiveSlot(next, func() {}); err == nil {
		release()
	} else {
		t.Errorf("replacing a channel watched alone: %v", err)
	}
}

// A resume takes a slot at admission, even before ensure opens the
// input. Two concurrent requests cannot both take the last place.
func TestResumingALiveBufferReservesItsSlot(t *testing.T) {
	t.Parallel()
	m := bufferedManager(t, "ffmpeg-not-installed", time.Minute, 0)
	key := Key{User: "alice", Session: "play", Version: "channel"}
	l, _, err := m.watch(key)
	if err != nil {
		t.Fatal(err)
	}
	l.mu.Lock()
	l.buffer.segments = []bufferedSegment{{name: "0.ts"}}
	l.mu.Unlock()
	m.Stop(key.Session)
	if !l.isSuspended() {
		t.Fatal("buffer did not linger")
	}
	m.mu.Lock()
	for i := range serverLives - 1 {
		m.recordings[Key{User: strconv.Itoa(i)}] = func() {}
	}
	m.mu.Unlock()
	if _, _, err := m.watch(key); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.watch(Key{User: "bob", Version: "other", Session: "new"}); !errors.Is(err, ErrBusy) {
		t.Errorf("the last slot was taken twice: %v", err)
	}
}
