package source

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// A slow source has sent enough to play but has yet to fill a cache block.
// Hold the rest until the player gets the first bytes of its range.
func TestRelayDoesNotWaitForAWholeBlock(t *testing.T) {
	t.Parallel()
	data := randomData(2*blockSize + 17)
	rest := make(chan struct{})
	resume := sync.OnceFunc(func() { close(rest) })
	const cut = 64 << 10
	var calls atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) > 1 {
			if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-", cut) {
				t.Errorf("unexpected retry at %q", r.Header.Get("Range"))
			}
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", len(data)-1, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[:cut])
		w.(http.Flusher).Flush()
		// After the player has read the prefix, break the connection.
		select {
		case <-rest:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(origin.Close)
	cache := newCache(t, 1<<30)
	cache.connections = 1
	s := cache.Open(accounts.ID{1}, Location{URL: origin.URL}, nil)
	defer s.Release()
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := s.Relay(w, r); err != nil {
			t.Error(err)
		}
	}))
	defer relay.Close()
	defer resume()

	const offset = 13
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, relay.URL, nil)
	req.Header.Set("Range", "bytes="+strconv.Itoa(offset)+"-")
	// A timeout only unblocks a broken implementation.
	timeout := time.AfterFunc(5*time.Second, resume)
	defer timeout.Stop()
	res, err := relay.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got := make([]byte, len(data)-offset)
	if _, err := io.ReadFull(res.Body, got[:16<<10]); err != nil {
		t.Fatal(err)
	}
	if !timeout.Stop() {
		t.Fatal("the relay held the first bytes until the rest arrived")
	}
	if _, err := s.Cached().ReadAt(t.Context(), make([]byte, 1), 0); !errors.Is(err, ErrNotCached) {
		t.Fatalf("unfinished block visible in cache: %v", err)
	}
	// A second player seeking past the available bytes and then leaving
	// must not strand the first player or start a separate fetch.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	seek := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	seek.Header.Set("Range", "bytes=131072-")
	done := make(chan error, 1)
	go func() { done <- s.Relay(httptest.NewRecorder(), seek) }()
	waitFor(t, "both readers", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		w := s.wanted[0]
		return w != nil && w.waiters == 2
	})
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("abandoned seek: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("abandoned seek still waiting for the rest of the block")
	}
	resume()
	if _, err := io.ReadFull(res.Body, got[16<<10:]); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusPartialContent || !bytes.Equal(got, data[offset:]) {
		t.Fatalf("incorrect range, status %d", res.StatusCode)
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("got %d requests, want one retry", n)
	}
	if _, err := s.ReadAt(t.Context(), make([]byte, cut), 0); err != nil {
		t.Fatal(err)
	}
	if u := cache.Usage(); u.Misses != int64(len(data)) || u.Hits != cut-offset {
		t.Fatalf("unexpected accounting: %+v", u)
	}
}
