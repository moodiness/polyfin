package stremio

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/rtsp"
	"github.com/moodiness/polyfin/internal/rtsp/rtsptest"
)

// lockedLog is a log written from several goroutines.
type lockedLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A box that streamed over neither UDP nor TCP fails at once for a few
// minutes, then is asked again, UDP first; the warning still comes once
// an hour at most.
func TestABoxThatFailedIsAskedAgainAfterAFewMinutes(t *testing.T) {
	t.Parallel()
	var log lockedLog
	now := time.Now()
	var mu sync.Mutex
	c := NewClient("test")
	c.SetRTSP(rtsp.Ports{}, slog.New(slog.NewTextHandler(&log, nil)))
	c.rtsp.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}
	box := rtsptest.Start(t, rtsptest.Options{NoUDP: true})
	address := box.URL("freq=330&pids=0,16")
	open := func() error {
		_, err := c.Open(t.Context(), http.MethodGet, address, nil, false)
		return err
	}
	if err := open(); !errors.Is(err, rtsp.ErrNoUDP) {
		t.Fatalf("first: %v", err)
	}
	asked := len(box.Requests())
	if err := open(); !errors.Is(err, rtsp.ErrNoUDP) || len(box.Requests()) != asked {
		t.Fatalf("at once after: %v, %d requests more", err, len(box.Requests())-asked)
	}
	advance(rtspRetry)
	if err := open(); !errors.Is(err, rtsp.ErrNoUDP) || len(box.Requests()) == asked ||
		!strings.HasPrefix(box.Requests()[asked].Transport, "RTP/AVP;") {
		t.Fatalf("after %s: %v, requests %+v", rtspRetry, err, box.Requests()[asked:])
	}
	if got := strings.Count(log.String(), "level=WARN"); got != 1 || !strings.Contains(log.String(), "firewall") {
		t.Errorf("%d warnings: %s", got, log.String())
	}
}
