package playback

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/source"
)

func replayVersion(n byte, source accounts.ID) library.Version {
	start := time.Date(2026, 3, 1, 20, 0, 0, 0, time.UTC)
	id, _ := iptv.ReplayID(iptv.IDPrefix+source.String()+":zeb", start, start.Add(time.Hour))
	return library.Version{ID: accounts.ID{n}, URL: "http://10.0.0.1/timeshift/" + strconv.Itoa(int(n)) + ".ts", HoldsConnection: true,
		Origin: library.Origin{Addon: source, ID: id}}
}

// A replay's MPEG-TS file, whose archive tells not its length, lasts as
// long as its programme; another title's such file keeps no length, which
// is not the title's to guess.
func TestReplaysLastAsLongAsTheirProgramme(t *testing.T) {
	t.Parallel()
	s := newService(t, &fileSource{data: bytes.Repeat(tsChunk, 4)}, "ffprobe-not-installed", nil)
	probe := func(media.Prober, context.Context, string) (media.Analysis, error) {
		return media.Analysis{Format: "mpegts"}, nil
	}
	replay := replayVersion(30, accounts.ID{})
	replay.Runtime = 45 * time.Minute
	movie := library.Version{ID: accounts.ID{31}, URL: "https://93.184.216.34/movie.ts", Runtime: 45 * time.Minute}
	for _, tc := range []struct {
		version library.Version
		want    time.Duration
	}{{replay, 45 * time.Minute}, {movie, 0}} {
		analysis, err := s.analyze(t.Context(), tc.version, probe)
		if err != nil || analysis.Duration != tc.want {
			t.Errorf("replay %v: %s %v, want %s", tc.version.HoldsConnection, analysis.Duration, err, tc.want)
		}
	}
}

// A replay whose archive answers an HLS playlist is refused, though
// ffprobe would read it: neither the title path nor the live one plays a
// finite playlist, and the refusal says why.
func TestReplaysAnsweredByAPlaylistAreRefused(t *testing.T) {
	t.Parallel()
	s := newService(t, &fileSource{data: []byte("#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\nseg0.ts\n#EXT-X-ENDLIST\n")}, "ffprobe-not-installed", nil)
	probe := func(media.Prober, context.Context, string) (media.Analysis, error) {
		return media.Analysis{Format: "hls", Duration: 4 * time.Second}, nil
	}
	replay := replayVersion(30, accounts.ID{})
	if _, err := s.analyze(t.Context(), replay, probe); !errors.Is(err, ErrPlaylistReplay) {
		t.Errorf("a replay answered by a playlist: %v, want refused", err)
	}
}

// A replay takes one of its source's connections as a channel does: on a
// source that plays one stream at a time, it is refused while another
// user watches a channel, takes the place of a channel no one watches
// any more, is shared by the requests of its play, and keeps its place
// from channels until its play ends.
func TestReplaysHoldTheirSourceConnections(t *testing.T) {
	t.Parallel()
	source := accounts.ID{7}
	src := &liveSource{interval: 5 * time.Millisecond}
	s := liveService(t, src, "ffprobe-not-installed")
	s.LiveSources(func(context.Context, accounts.ID) (iptv.Limit, error) { return iptv.Limit{Connections: 1}, nil }, nil)
	alice, bob := ForUser(t.Context(), accounts.ID{1}), ForUser(t.Context(), accounts.ID{2})
	channel, err := s.openFeed(alice, channelVersion(1, "1.ts", source))
	if err != nil {
		t.Fatal(err)
	}
	replay := replayVersion(20, source)
	if _, err := s.Hold(bob, replay); !errors.Is(err, ErrSlotsInUse) {
		t.Fatalf("a replay while another user watches a channel: %v, want refused", err)
	}
	// Once alice left, her channel waiting out its grace makes room.
	_ = channel.Close()
	first, err := s.Hold(bob, replay)
	if err != nil {
		t.Fatalf("a replay once the channel was left: %v", err)
	}
	second, err := s.Hold(bob, replay)
	if err != nil {
		t.Fatalf("another request of the same replay: %v", err)
	}
	if _, err := s.openFeed(alice, channelVersion(2, "2.ts", source)); !errors.Is(err, ErrSlotsInUse) {
		t.Errorf("a channel while a replay plays: %v, want refused", err)
	}
	if _, err := s.Hold(alice, replayVersion(21, source)); !errors.Is(err, ErrSlotsInUse) {
		t.Errorf("another replay while one plays: %v, want refused", err)
	}
	first()
	second()
	// The replay left waits out its grace, then makes room.
	next, err := s.openFeed(alice, channelVersion(2, "2.ts", source))
	if err != nil {
		t.Fatalf("a channel once the replay was left: %v", err)
	}
	_ = next.Close()
	if _, _, most := src.counts(); most != 1 {
		t.Errorf("%d channel connections at once, want 1", most)
	}
}

// Two requests of a replay that come together, while no room can be
// made, both fail: the second waits for the first to know.
func TestRequestsOfAReplayThatComeTogetherShareItsRefusal(t *testing.T) {
	t.Parallel()
	source := accounts.ID{7}
	src := &liveSource{interval: 5 * time.Millisecond}
	s := liveService(t, src, "ffprobe-not-installed")
	entered, gate := make(chan struct{}), make(chan struct{})
	var held atomic.Bool
	s.LiveSources(func(context.Context, accounts.ID) (iptv.Limit, error) {
		if held.Load() {
			entered <- struct{}{}
			<-gate
		}
		return iptv.Limit{Connections: 1}, nil
	}, nil)
	channel, err := s.openFeed(ForUser(t.Context(), accounts.ID{1}), channelVersion(1, "1.ts", source))
	if err != nil {
		t.Fatal(err)
	}
	defer channel.Close()
	held.Store(true)
	bob := ForUser(t.Context(), accounts.ID{2})
	replay := replayVersion(20, source)
	results := make(chan error, 2)
	go func() {
		_, err := s.Hold(bob, replay)
		results <- err
	}()
	<-entered
	held.Store(false)
	go func() {
		_, err := s.Hold(bob, replay)
		results <- err
	}()
	eventually(t, "the second request to join the first", func() bool {
		s.feeds.mu.Lock()
		defer s.feeds.mu.Unlock()
		h := s.feeds.holds[replay.ID]
		return h != nil && h.users == 2
	})
	close(gate)
	for range 2 {
		if err := <-results; !errors.Is(err, ErrSlotsInUse) {
			t.Errorf("a request of a replay with no room: %v, want refused", err)
		}
	}
}

// routedSource serves the addresses of channels as live streams, and the
// others as file serves them.
type routedSource struct {
	live *liveSource
	file *fileSource
}

func (r routedSource) Open(ctx context.Context, method, target string, header http.Header, confined bool) (*http.Response, error) {
	if strings.Contains(target, "/live/") {
		return r.live.Open(ctx, method, target, header, confined)
	}
	return r.file.Open(ctx, method, target, header, confined)
}

// movieVersion is a movie's file of an IPTV account counted against its
// connections, the title n.
func movieVersion(n byte, source accounts.ID) library.Version {
	return library.Version{ID: accounts.ID{n}, Item: accounts.ID{0xF0, n}, URL: "http://10.0.0.1/movie/user/secret/" + strconv.Itoa(int(n)) + ".mkv",
		HoldsConnection: true, Origin: library.Origin{Addon: source}}
}

// On an account of one connection, a movie played counts with its
// channels: a channel is refused while a user plays it, even to that
// user. Once that user paused it on every device, their channel start
// closes it: what it reads from the provider fails, until it takes the
// connection again. Another user's paused movie is never closed.
func TestCountedMoviesShareTheAccountWithChannels(t *testing.T) {
	t.Parallel()
	source := accounts.ID{7}
	file := &fileSource{data: bytes.Repeat([]byte{7}, 24<<20)}
	s := newService(t, routedSource{live: &liveSource{interval: 5 * time.Millisecond}, file: file}, "ffprobe-not-installed", nil)
	s.feeds.times = shortLiveTimes
	s.LiveSources(func(context.Context, accounts.ID) (iptv.Limit, error) { return iptv.Limit{Connections: 1}, nil }, nil)
	aliceID, bobID := accounts.ID{1}, accounts.ID{2}
	alice, bob := ForUser(t.Context(), aliceID), ForUser(t.Context(), bobID)
	var mu sync.Mutex
	paused := map[accounts.ID]accounts.ID{}
	pause := func(user, item accounts.ID) {
		mu.Lock()
		defer mu.Unlock()
		paused[user] = item
	}
	s.PausedWhen(func(user, item accounts.ID) bool {
		mu.Lock()
		defer mu.Unlock()
		return paused[user] == item
	})

	// A channel watched: alice's movie is refused.
	channel, err := s.openFeed(bob, channelVersion(1, "1.ts", source))
	if err != nil {
		t.Fatal(err)
	}
	movie := movieVersion(20, source)
	if _, err := s.Hold(alice, movie); !errors.Is(err, ErrSlotsInUse) {
		t.Fatalf("a movie while another user watches a channel: %v, want refused", err)
	}
	_ = channel.Close()

	// Alice plays the movie: no channel opens, hers included.
	release, err := s.Hold(alice, movie)
	if err != nil {
		t.Fatalf("a movie once the channel was left: %v", err)
	}
	defer release()
	src := s.open(movie)
	defer src.Release()
	read := func(off int64) error {
		_, err := src.ReadAt(t.Context(), make([]byte, 16), off)
		return err
	}
	if err := read(0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.openFeed(alice, channelVersion(2, "2.ts", source)); !errors.Is(err, ErrSlotsInUse) {
		t.Errorf("her channel while she plays the movie: %v, want refused", err)
	}

	// Paused: another user's channel is refused, hers closes the movie.
	pause(aliceID, movie.Item)
	if _, err := s.openFeed(bob, channelVersion(2, "2.ts", source)); !errors.Is(err, ErrSlotsInUse) {
		t.Errorf("a channel while another user's movie is paused: %v, want refused", err)
	}
	mine, err := s.openFeed(alice, channelVersion(3, "3.ts", source))
	if err != nil {
		t.Fatalf("her channel while her movie is paused: %v", err)
	}
	if err := read(20 << 20); !errors.Is(err, ErrSlotsInUse) {
		t.Errorf("the movie closed read on: %v, want refused", err)
	}

	// Her channel left, the movie plays again.
	_ = mine.Close()
	pause(aliceID, accounts.ID{})
	again, err := s.Hold(alice, movie)
	if err != nil {
		t.Fatalf("the movie again once the channel was left: %v", err)
	}
	defer again()
	if err := read(20 << 20); err != nil {
		t.Errorf("the movie read again: %v", err)
	}
}

// A file counted against its provider's connections is read by its play
// alone: neither preloaded, nor warmed ahead of a play, nor its subtitle
// tracks filled in the background.
func TestCountedFilesAreReadOnlyByTheirPlays(t *testing.T) {
	t.Parallel()
	file := &fileSource{data: bytes.Repeat([]byte{7}, 4<<20)}
	s := newService(t, file, "ffprobe-not-installed", nil)
	movie := movieVersion(20, accounts.ID{7})
	if fetched, err := s.Preload(t.Context(), movie, true, source.Preloading{Budget: 1 << 30}); err != nil || fetched != 0 {
		t.Errorf("preloaded: %d bytes, %v", fetched, err)
	}
	if err := s.WarmAhead(t.Context(), movie, 0, func(int64) bool { return true }); err != nil {
		t.Errorf("warmed ahead: %v", err)
	}
	s.queueFill(movie, media.Analysis{})
	s.fills.mu.Lock()
	queued := len(s.fills.jobs)
	s.fills.mu.Unlock()
	if n := file.count.Load(); n != 0 || queued != 0 {
		t.Errorf("%d requests to the provider, %d fills queued", n, queued)
	}
}
