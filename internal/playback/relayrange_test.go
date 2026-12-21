package playback

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

type ignoresPlayerRange struct{}

func (ignoresPlayerRange) Open(_ context.Context, method, _ string, _ http.Header, _ bool) (*http.Response, error) {
	r := httptest.NewRecorder()
	r.Header().Set("Content-Length", "10")
	r.Header().Set("Content-Type", "video/mp4")
	if method != http.MethodHead {
		_, _ = io.WriteString(r, "0123456789")
	}
	return r.Result(), nil
}

func TestIgnoredPlayerRangeBeforeAnalysis(t *testing.T) {
	t.Parallel()
	service := newService(t, ignoresPlayerRange{}, "ffprobe", nil)
	v := library.Version{ID: accounts.ID{1}, URL: "https://media.example/movie.mp4"}
	for _, tt := range []struct {
		method, asked, validator string
		status                   int
		span, body               string
	}{
		{"GET", "bytes=6-", "", 206, "bytes 6-9/10", "6789"},
		{"GET", "bytes=2-5", "", 206, "bytes 2-5/10", "2345"},
		{"GET", "bytes=-3", "", 206, "bytes 7-9/10", "789"},
		{"GET", "bytes=10-", "", 416, "bytes */10", ""},
		{"HEAD", "bytes=1-2", "", 206, "bytes 1-2/10", ""},
		{"GET", "bytes=1-2", `"stale"`, 200, "", "0123456789"},
		{"GET", "bytes=1-2,4-5", "", 200, "", "0123456789"},
		{"GET", "", "", 200, "", "0123456789"},
	} {
		req := httptest.NewRequest(tt.method, "/Videos/id/stream", nil)
		if tt.asked != "" {
			req.Header.Set("Range", tt.asked)
		}
		if tt.validator != "" {
			req.Header.Set("If-Range", tt.validator)
		}
		w := httptest.NewRecorder()
		if err := service.Serve(w, req, v, Delivery{Relay: true}); err != nil {
			t.Fatal(err)
		}
		if w.Code != tt.status || w.Body.String() != tt.body || w.Header().Get("Content-Range") != tt.span || tt.status == 206 && !strings.EqualFold(w.Header().Get("Accept-Ranges"), "bytes") {
			t.Errorf("%s %s: %d %q %q", tt.method, tt.asked, w.Code, w.Header().Get("Content-Range"), w.Body.String())
		}
	}
}
