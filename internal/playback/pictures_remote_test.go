package playback

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
)

func remotePictures(t *testing.T, handler http.Handler) (pictureSetup, library.Version, media.Analysis) {
	t.Helper()
	s, _, v, a := servedBy(t, filepath.Join("..", "container", "testdata"), "pgs", handler)
	settings := accounts.DefaultSettings()
	settings.SubtitleOCR, settings.SubtitleOCRTracks = "played", 4
	s.settings = func() accounts.Settings { return settings }
	reader := &fakeReader{languages: []string{"eng"}}
	s.UseTesseract("ffmpeg", t.TempDir(), reader)
	return pictureSetup{Service: s, reader: reader}, v, a
}

// A busy host is asked once across all the tracks and simultaneous
// plays. A later play can read the original PGS track and keep the text.
func TestPictureTracksShareTheWaitForOneFile(t *testing.T) {
	t.Parallel()
	files := http.FileServer(http.Dir(filepath.Join("..", "container", "testdata")))
	var calls atomic.Int32
	until := time.Now().UTC().Truncate(time.Second).Add(time.Minute)
	p, v, a := remotePictures(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", until.Format(http.TimeFormat))
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		files.ServeHTTP(w, r)
	}))
	v.URL += "?token=private"
	var log bytes.Buffer
	p.logger = slog.New(slog.NewTextHandler(&log, nil))
	now := until.Add(-time.Minute)
	p.pictures.now = func() time.Time { return now }
	many := a
	many.Streams = slices.Clone(a.Streams)
	for _, index := range []int{2, 3} {
		track := a.Streams[1]
		track.Index = index
		many.Streams = append(many.Streams, track)
	}
	ctx := t.Context()
	var players sync.WaitGroup
	for range 8 {
		players.Go(func() { p.queueTracks(ctx, v, many, nil, 1) })
	}
	players.Wait()
	p.waitReads(t)
	if calls.Load() != 1 || p.reader.count() != 0 || len(p.pictures.queued) != 0 {
		t.Fatalf("%d requests, %d reads, %d still queued", calls.Load(), p.reader.count(), len(p.pictures.queued))
	}
	if strings.Contains(log.String(), "private") || strings.Count(log.String(), "status=429") != 1 {
		t.Fatalf("unexpected log: %s", log.String())
	}
	tracks, err := p.pictureTracks(ctx, v, many, nil)
	if err != nil || len(tracks) != 3 {
		t.Fatalf("tracks: %v, %v", tracks, err)
	}
	for _, track := range tracks {
		if err, ok := p.pictures.failed.Get(track.key); ok {
			t.Fatalf("track %d held for six hours: %v", track.index, err)
		}
	}
	now = until.Add(-time.Nanosecond)
	p.queueTracks(ctx, v, many, nil, 1)
	p.waitReads(t)
	if calls.Load() != 1 {
		t.Fatal("asked before Retry-After")
	}
	// The fixture has one real track. Request just that one on replay.
	now = until
	p.queueTracks(ctx, v, a, nil, 1)
	p.waitReads(t)
	copies := p.textCopiesOf(t, v, a, nil)
	cues, kept := p.TextCopyCues(ctx, v, a, nil, 0)
	if len(copies) != 1 || !kept || len(cues) != 3 || cues[0].Start != time.Second {
		t.Fatalf("after the wait: copies %v, cues %v, log %s", copies, cues, log.String())
	}
	p.queueTracks(ctx, v, a, nil, 1)
	p.waitReads(t)
	if calls.Load() != 2 || p.reader.count() != 1 {
		t.Fatalf("replayed: %d requests, %d reads", calls.Load(), p.reader.count())
	}
}

// A different version on the same host can make progress even while
// the first request is pending. A new URL for the same version bypasses
// the old wait too. An unknown size takes the same path through the cache.
func TestPictureWaitIsLimitedToTheRefusedLink(t *testing.T) {
	t.Parallel()
	started, answer := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(answer) })
	defer resume()
	var refused atomic.Int32
	files := http.FileServer(http.Dir(filepath.Join("..", "container", "testdata")))
	p, v, a := remotePictures(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery == "old" {
			if refused.Add(1) == 1 {
				close(started)
				<-answer
			}
			w.Header().Set("Retry-After", "90")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		files.ServeHTTP(w, r)
	}))
	ctx := t.Context()
	a.Size = 0
	p.reader.hold, p.reader.started = make(chan struct{}), make(chan struct{}, 2)
	close(p.reader.hold)
	old, other := v, v
	old.URL += "?old"
	other.ID = accounts.ID{8}
	p.queueTracks(ctx, old, a, nil, 1)
	await(t, started, "reading the old link")
	p.queueTracks(ctx, other, a, nil, 1)
	await(t, p.reader.started, "reading another version")
	resume()
	p.waitReads(t)
	p.queueTracks(ctx, old, a, nil, 1)
	p.waitReads(t)
	if refused.Load() != 1 {
		t.Fatalf("%d requests to the old link", refused.Load())
	}
	p.queueTracks(ctx, v, a, nil, 1)
	p.waitReads(t)
	if len(p.textCopiesOf(t, v, a, nil)) != 1 || len(p.textCopiesOf(t, other, a, nil)) != 1 {
		t.Fatal("the wait blocked another file or a fresh link")
	}
}

// No valid delay gets a short wait. An explicit zero or a past date
// allows the next play. Even the longest delay expires in 15 minutes.
func TestPictureWaitBoundsAndUnreadableTracks(t *testing.T) {
	t.Parallel()
	const badSize = 4096
	tests := []struct {
		name   string
		status int
		after  string
		wait   time.Duration
	}{
		{"missing", 429, "", 5 * time.Second},
		{"invalid", 429, "unknown", 5 * time.Second},
		{"gateway", 502, "", 5 * time.Second},
		{"timeout", 504, "", 5 * time.Second},
		{"long", 503, "9223372036854775807", 15 * time.Minute},
		{"zero", 429, "0", 0},
		{"past", 429, "Sat, 01 Jan 2000 00:00:00 GMT", 0},
	}
	var calls atomic.Int32
	p, v, a := remotePictures(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		for _, tc := range tests {
			if r.URL.RawQuery == tc.name {
				if tc.after != "" {
					w.Header().Set("Retry-After", tc.after)
				}
				w.WriteHeader(tc.status)
				return
			}
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(make([]byte, badSize)))
	}))
	ctx := t.Context()
	for i, tc := range tests {
		file := v
		file.ID, file.URL = accounts.ID{byte(i + 1)}, v.URL+"?"+tc.name
		before, start := calls.Load(), time.Now()
		p.queueTracks(ctx, file, a, nil, 1)
		p.waitReads(t)
		until, ok := p.pictures.waits.Get(pictureLink(file))
		wrongDelay := ok && (until.Before(start.Add(tc.wait)) || until.After(time.Now().Add(tc.wait)))
		if ok != (tc.wait > 0) || wrongDelay || calls.Load() != before+1 {
			t.Errorf("%s: wait until %v, set %v, want %v, requests %d", tc.name, until, ok, tc.wait, calls.Load()-before)
		}
	}
	// The bytes are available but the file is not Matroska.
	v.ID = accounts.ID{99}
	a.Size = badSize
	before := calls.Load()
	for range 2 {
		p.queueTracks(ctx, v, a, nil, 1)
		p.waitReads(t)
	}
	tracks, _ := p.pictureTracks(ctx, v, a, nil)
	if _, failed := p.pictures.failed.Get(tracks[0].key); !failed || calls.Load() != before+1 {
		t.Errorf("bad track: failed %v, requests %d", failed, calls.Load()-before)
	}
}

// A second track can reuse an index check without spending a request.
// Neither an overlapping span nor a separate play can use those bytes.
func TestPictureRangesStayWithinOneBatch(t *testing.T) {
	t.Parallel()
	file := &fileSource{data: []byte("the cluster and its header")}
	p := newService(t, file, "ffprobe", nil)
	p.UseTesseract("ffmpeg", t.TempDir(), &fakeReader{})
	v := library.Version{ID: accounts.ID{7}, URL: "https://cdn.example/video.mkv"}
	src := p.open(v)
	defer src.Release()
	batch := &pictureBatch{link: pictureLink(v), tracks: 2}
	first := pictureFetcher{newBoundedFetcher(src, 1), batch, p.pictures.ranges}
	second := pictureFetcher{newBoundedFetcher(src, 0), batch, p.pictures.ranges}
	ctx := t.Context()
	for _, track := range []pictureFetcher{first, second} {
		if got, err := track.Fetch(ctx, 4, 7); err != nil || string(got) != "cluster" {
			t.Fatalf("shared range: %q, %v", got, err)
		}
	}
	if _, err := second.Fetch(ctx, 5, 7); !errors.Is(err, errTrackRequests) {
		t.Errorf("another offset: %v", err)
	}
	next := *batch
	second.batch = &next
	if _, err := second.Fetch(ctx, 4, 7); !errors.Is(err, errTrackRequests) {
		t.Errorf("another play: %v", err)
	}
	if file.count.Load() != 1 {
		t.Fatalf("%d requests", file.count.Load())
	}
}
