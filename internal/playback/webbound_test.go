package playback

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// A stream not ready for the web is kept from a browser only where the
// browser cannot play it from its source: an http address, or a read by a
// page's script. A <video> element plays an https file from its source,
// and a player is never kept from it.
func TestWebBoundOnlyWhereABrowserCannotPlayTheSource(t *testing.T) {
	t.Parallel()
	plain := library.Version{URL: "http://203.0.113.10/a.mkv", NotWebReady: true}
	secure := library.Version{URL: "https://203.0.113.10/a.mkv", NotWebReady: true}
	ready := library.Version{URL: "http://203.0.113.10/a.mp4"}
	video := http.Header{"Sec-Fetch-Mode": {"no-cors"}, "Sec-Fetch-Dest": {"video"}}
	script := http.Header{"Sec-Fetch-Mode": {"cors"}, "Sec-Fetch-Dest": {"empty"}}
	for _, c := range []struct {
		name    string
		header  http.Header
		version library.Version
		want    bool
	}{
		{"a video element, an http stream", video, plain, true},
		{"a video element, an https stream", video, secure, false},
		{"a script, an https stream", script, secure, true},
		{"a player, an http stream", nil, plain, false},
		{"a script, a stream ready for the web", script, ready, false},
	} {
		request := httptest.NewRequest(http.MethodGet, "https://polyfin.test/Videos/x/stream", nil)
		for name, values := range c.header {
			request.Header[name] = values
		}
		if got := webBound(request, c.version); got != c.want {
			t.Errorf("%s: kept from the source %v, want %v", c.name, got, c.want)
		}
	}
}

// A channel's MPEG-TS stream not ready for the web, which browsers are
// not sent to, is relayed to them from the channel's feed: two readers
// share one connection to the source, rather than each opening its own.
func TestBrowsersRelayedAChannelShareItsFeed(t *testing.T) {
	t.Parallel()
	src := &liveSource{interval: time.Millisecond}
	s := liveService(t, src, "ffprobe-not-installed")
	s.feeds.times.stall = time.Minute
	version := library.Version{ID: accounts.ID{1}, URL: "http://203.0.113.5/live/1.ts", NotWebReady: true}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = s.ServeChannel(w, r, version, false)
	}))
	t.Cleanup(server.Close)
	for range 2 {
		request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
		request.Header.Set("Sec-Fetch-Mode", "no-cors")
		request.Header.Set("Sec-Fetch-Dest", "video")
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = response.Body.Close() })
		buf := make([]byte, 4096)
		if n, err := io.ReadFull(response.Body, buf); err != nil || response.StatusCode != http.StatusOK || buf[0] != 0x47 {
			t.Fatalf("a reader: %d, %d bytes, %v", response.StatusCode, n, err)
		}
	}
	if _, opened, _ := src.counts(); opened != 1 {
		t.Errorf("connections opened to the source for two readers: %d, want 1", opened)
	}
}
