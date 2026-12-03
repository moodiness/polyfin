package playback

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/rtsp/rtsptest"
	"github.com/moodiness/polyfin/internal/stremio"
)

// rtspService is a service reading channels with a real client, over
// RTSP from boxes on the loopback interface.
func rtspService(t *testing.T, ffprobe string) *Service {
	t.Helper()
	s := newService(t, stremio.NewClient("test"), ffprobe, nil)
	s.feeds.times = shortLiveTimes
	s.feeds.times.stall = 2 * time.Second
	return s
}

// boxChannel is the channel n of box, of the source 7.
func boxChannel(box *rtsptest.Box, n byte) library.Version {
	return library.Version{ID: accounts.ID{n}, URL: box.URL("freq=330&msys=dvbc&pids=0,16,17,18,20," + string('0'+rune(n))),
		Origin: library.Origin{Addon: accounts.ID{7}}}
}

// A channel over RTSP is read through one session however many read it:
// the analysis and every viewer take one tuner of the box.
func TestViewersOfAnRTSPChannelShareOneSession(t *testing.T) {
	t.Parallel()
	probe, err := os.ReadFile(filepath.Join(playbackFixtures, "probes", "h264-aac-mp4.json"))
	if err != nil {
		t.Fatal(err)
	}
	path, _ := fakeProbe(t, string(probe), false)
	s := rtspService(t, path)
	box := rtsptest.Start(t, rtsptest.Options{})
	version := boxChannel(box, 1)
	if _, err := s.AnalyzeLive(t.Context(), version); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		r, err := s.openFeed(t.Context(), version)
		if err != nil {
			t.Fatal(err)
		}
		readSome(t, r, 4096)
		defer r.Close()
	}
	if _, most := box.Sessions(); most != 1 {
		t.Errorf("%d sessions at once, want one for all", most)
	}
}

// A box whose one tuner a channel in its grace holds refuses another
// channel: the channel no one watches is torn down, and the other plays.
func TestABusyBoxFreesTheTunerAChannelInGraceHolds(t *testing.T) {
	t.Parallel()
	s := rtspService(t, "ffprobe-not-installed")
	s.feeds.times.grace = time.Minute
	box := rtsptest.Start(t, rtsptest.Options{Tuners: 1})
	ctx := ForUser(t.Context(), accounts.ID{1})
	first, err := s.openFeed(ctx, boxChannel(box, 1))
	if err != nil {
		t.Fatal(err)
	}
	readSome(t, first, 4096)
	_ = first.Close()
	second, err := s.openFeed(ctx, boxChannel(box, 2))
	if err != nil {
		t.Fatalf("refused while a channel no one watches held the tuner: %v", err)
	}
	defer second.Close()
	readSome(t, second, 4096)
	if now, most := box.Sessions(); now != 1 || most != 1 {
		t.Errorf("sessions %d, at most %d", now, most)
	}
	teardowns := 0
	for _, r := range box.Requests() {
		if r.Method == "TEARDOWN" {
			teardowns++
		}
	}
	if teardowns != 1 {
		t.Errorf("%d teardowns", teardowns)
	}
}

// A channel over RTSP is torn down once its grace ended, before Polyfin
// counts its tuner free.
func TestAnRTSPFeedTearsDownWhenItCloses(t *testing.T) {
	t.Parallel()
	s := rtspService(t, "ffprobe-not-installed")
	box := rtsptest.Start(t, rtsptest.Options{})
	version := boxChannel(box, 1)
	r, err := s.openFeed(t.Context(), version)
	if err != nil {
		t.Fatal(err)
	}
	readSome(t, r, 4096)
	_ = r.Close()
	eventually(t, "the feed to close", func() bool {
		s.feeds.mu.Lock()
		defer s.feeds.mu.Unlock()
		_, open := s.feeds.feeds[version.ID]
		return !open && len(s.feeds.closing) == 0
	})
	requests := box.Requests()
	if now, _ := box.Sessions(); now != 0 || len(requests) == 0 || requests[len(requests)-1].Method != "TEARDOWN" {
		t.Errorf("once closed: %d sessions, requests %+v", now, requests)
	}
}

// A player is never sent to a channel over RTSP, even on a public
// address and without headers; an http one there still is.
func TestAnRTSPChannelIsNeverRedirected(t *testing.T) {
	t.Parallel()
	s := liveService(t, &liveSource{}, "ffprobe-not-installed")
	for address, want := range map[string]bool{
		"rtsp://203.0.113.5:554/?freq=330&pids=0,16": false,
		"RTSP://203.0.113.5/stream":                  false,
		"http://203.0.113.5/live/1.ts":               true,
	} {
		if got := s.Redirectable(t.Context(), library.Version{URL: address}); got != want {
			t.Errorf("%s: redirectable %v", strings.ToLower(address), got)
		}
	}
}
