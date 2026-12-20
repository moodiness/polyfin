package tmdb

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

// Hold the worker while a pass fills the queue and requests promote lookups.
func heldQueue(t testing.TB) (*Queue, chan struct{}) {
	t.Helper()
	q := NewQueue(&Client{key: func() string { return "fixture" }}, QueueOptions{Interval: time.Nanosecond})
	t.Cleanup(q.Close)
	started, release := make(chan struct{}), make(chan struct{})
	q.Add([]Lookup{{Key: "running", Run: func(ctx context.Context) error {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}}}, false)
	<-started
	return q, release
}

func TestLookupOrder(t *testing.T) {
	t.Parallel()
	q, release := heldQueue(t)
	var ran []string
	var pass []Lookup
	for _, key := range []string{"a", "b", "c", "d"} {
		pass = append(pass, Lookup{Key: key, Run: func(context.Context) error {
			ran = append(ran, key)
			if len(ran) == 1 {
				return &RateLimited{RetryAfter: time.Nanosecond}
			}
			return nil
		}})
	}
	q.Add(pass, false)
	// Promotion keeps the original work. Already running or promoted
	// lookups must not move again or run twice.
	q.Add([]Lookup{{Key: "c"}, {Key: "running"}, {Key: "a"}, {Key: "c"}}, true)
	close(release)
	if err := q.Settled(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ran, []string{"c", "c", "a", "b", "d"}) {
		t.Errorf("lookups in order, including retry: %v", ran)
	}
}

func TestClosedQueueDropsPendingLookups(t *testing.T) {
	t.Parallel()
	q, _ := heldQueue(t)
	never := []Lookup{{Key: "pending", Run: func(context.Context) error {
		t.Error("ran a pending lookup after shutdown")
		return nil
	}}}
	q.Add(never, true)
	q.Close()
	q.Add(never, false)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := q.Settled(ctx); err != nil {
		t.Error("closed queue still has work", err)
	}
}

// A page asks again about 50 titles while a pass has many more waiting.
func BenchmarkRepeatedLookups(b *testing.B) {
	for _, size := range []int{1000, maxPending} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			q, _ := heldQueue(b)
			pass := make([]Lookup, size)
			for i := range pass {
				pass[i] = Lookup{Key: fmt.Sprintf("title/%d", i), Run: func(context.Context) error { return nil }}
			}
			q.Add(pass, false)
			page := pass[:50]
			q.Add(page, true)
			for b.Loop() {
				q.Add(page, true)
			}
		})
	}
}
