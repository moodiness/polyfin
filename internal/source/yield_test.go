package source

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/container"
)

func TestLongRetryAfterCannotOverflowThePlaybackDelay(t *testing.T) {
	t.Parallel()
	if got := backoff(1, "9223372036854775807"); got != maxWait {
		t.Errorf("playback delay %v, want %v", got, maxWait)
	}
}

// Reading a file's length or index goes through the block cache.
// Its subtitle blocks use both kinds of range request instead.
func TestBackgroundReadsYieldToABusyHost(t *testing.T) {
	t.Parallel()
	for name, read := range map[string]func(context.Context, *Source) error{
		"size": func(ctx context.Context, s *Source) error {
			_, err := s.Size(ctx)
			return err
		},
		"index": func(ctx context.Context, s *Source) error {
			_, err := s.ReadAt(ctx, make([]byte, 12), 0)
			return err
		},
		"range": func(ctx context.Context, s *Source) error {
			_, err := s.Fetch(ctx, 10, 4)
			return err
		},
		"ranges": func(ctx context.Context, s *Source) error {
			_, err := s.FetchRanges(ctx, []container.Range{{Off: 10, N: 4}, {Off: 20, N: 6}})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, server := newOrigin(t, 4096)
			o.busy, o.retryAfter = 1, "30"
			s := newCache(t, 1<<30).Open(accounts.ID{1}, Location{URL: server.URL}, nil)
			defer s.Release()
			before := time.Now()
			err := read(YieldOnBusy(t.Context()), s)
			var status *StatusError
			if !errors.Is(err, ErrSlowDown) || !errors.As(err, &status) || status.Status != 429 ||
				status.RetryAt.Before(before.Add(30*time.Second)) || status.RetryAt.After(time.Now().Add(30*time.Second)) {
				t.Fatalf("busy answer lost: %+v", err)
			}
			if err := s.Failure(); err != nil {
				t.Fatalf("background read failed the source: %v", err)
			}
			if !bytes.Equal(readAll(t, s), o.data) || o.requests.Load() != 2 {
				t.Fatalf("playback after yielding: %d requests", o.requests.Load())
			}
		})
	}
}

// A playback joins the background read before the host answers.
// Both should receive the block from the playback's retry.
func TestBackgroundReadKeepsThePlayersRetry(t *testing.T) {
	t.Parallel()
	requested, answer := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(answer) })
	var calls atomic.Int32
	data := []byte("a shared block")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(requested)
			<-answer
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(server.Close)
	s := newCache(t, 1<<30).Open(accounts.ID{1}, Location{URL: server.URL}, nil)
	defer s.Release()
	defer resume()
	reads := make(chan error, 2)
	read := func(ctx context.Context) {
		got := make([]byte, len(data))
		_, err := s.ReadAt(ctx, got, 0)
		if err == nil && !bytes.Equal(got, data) {
			err = errors.New("wrong content")
		}
		reads <- err
	}
	go read(YieldOnBusy(t.Context()))
	select {
	case <-requested:
	case <-time.After(5 * time.Second):
		t.Fatal("the background read did not start")
	}
	go read(t.Context())
	waitFor(t, "both readers", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		w := s.wanted[0]
		return w != nil && w.waiters == 2 && w.yielding == 1
	})
	resume()
	for range 2 {
		if err := <-reads; err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("%d requests, want the first and one retry", calls.Load())
	}
}
