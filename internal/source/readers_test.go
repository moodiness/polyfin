package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

func TestBoundRoundsUpWithoutOverflow(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ end, blocks int64 }{
		{-1, 0}, {0, 0}, {1, 1}, {blockSize, 1}, {blockSize + 1, 2}, {math.MaxInt64, maxSize / blockSize},
	} {
		if got := NewBound(tt.end).blocks; got != tt.blocks {
			t.Errorf("bound at %d holds %d blocks, want %d", tt.end, got, tt.blocks)
		}
	}
}

// Hold the only connection open so that no block arrives during the wait.
func waitingSource(t *testing.T) *Source {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	return &Source{ctx: ctx, cancel: cancel, size: -1, conns: []*conn{newConn()}, wanted: map[int64]*want{}, failed: make(chan struct{})}
}

func TestInterruptedSourceWaitsForResume(t *testing.T) {
	t.Parallel()
	cache := newCache(t, 1<<30)
	id := accounts.ID{1}
	s := cache.Open(id, Location{URL: "torrent:1", Playing: func() func() { return func() {} }}, nil)
	defer s.Release()
	cause := errors.New("provider in use")
	cache.Interrupt(id, cause)
	done := s.Urge()
	defer done()
	if err := s.Failure(); !errors.Is(err, cause) {
		t.Errorf("a new playback cleared the interruption: %v", err)
	}
	s.Retry()
	if err := s.Failure(); !errors.Is(err, cause) {
		t.Errorf("a retry cleared the interruption: %v", err)
	}
	cache.Resume(id)
	if err := s.Failure(); err != nil {
		t.Errorf("resume left an interruption: %v", err)
	}
}

func TestClosingOneReaderLeavesTheOtherWaiting(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := waitingSource(t)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		read := func(r *Reader) <-chan error {
			result := make(chan error, 1)
			go func() { result <- s.wait(ctx, r, 0) }()
			return result
		}
		first, second := s.reader(false, nil), s.reader(false, nil)
		defer second.Close()
		a, b := read(first), read(second)
		synctest.Wait()
		if w := s.wanted[0]; w == nil || w.waiters != 2 {
			t.Fatal("the readers did not share the block")
		}
		first.Close()
		if err := <-a; !errors.Is(err, fs.ErrClosed) {
			t.Fatalf("the closed reader got %v", err)
		}
		if w := s.wanted[0]; w == nil || w.waiters != 1 {
			t.Fatal("lost the remaining reader")
		}
		cancel()
		if err := <-b; !errors.Is(err, context.Canceled) || len(s.wanted) != 0 {
			t.Fatalf("a canceled read got %v and left %d requests", err, len(s.wanted))
		}
	})
}

func TestCanceledReadAndWarmDoNotWakeAConnection(t *testing.T) {
	t.Parallel()
	s := waitingSource(t)
	s.wake = make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.ReadAt(ctx, make([]byte, 1), 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := s.Warm(ctx, Span{End: 1}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(s.wake) != 0 || len(s.wanted) != 0 || len(s.warms) != 0 {
		t.Fatal("the canceled requests asked for a block")
	}
}

func TestBlockedReadersAndWarmStop(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"close", "discard", "failure"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := waitingSource(t)
				r := s.reader(false, NewBound(0))
				defer r.Close()
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				reads := make(chan error, 2)
				count := 1
				go func() { reads <- r.within(ctx, 0) }()
				if reason != "close" {
					count++
					go func() { reads <- s.Warm(ctx, Span{End: 1}) }()
				}
				synctest.Wait()
				var want error
				switch reason {
				case "close":
					r.Close()
					want = fs.ErrClosed
				case "discard":
					s.halt()
					s.writing.Unlock()
					want = errDiscarded
				case "failure":
					want = errors.New("source failed")
					s.mu.Lock()
					s.failLocked(want)
					s.mu.Unlock()
				}
				for range count {
					if err := <-reads; !errors.Is(err, want) {
						t.Fatalf("blocked request got %v, want %v", err, want)
					}
				}
			})
		})
	}
}

func TestLearningSizeReleasesReaderBoundPastEnd(t *testing.T) {
	t.Parallel()
	_, server := newOrigin(t, 1024)
	s := newCache(t, 1<<30).Open(accounts.ID{1}, Location{URL: server.URL}, nil)
	defer s.Release()
	r := s.reader(false, NewBound(0))
	defer r.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		// Still in the same block as the file's last byte.
		_, err := r.ReadAt(ctx, make([]byte, 1), 1025)
		result <- err
	}()
	waitFor(t, "a read beyond the bound", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.progress != nil
	})
	if _, err := s.Fetch(ctx, 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, io.EOF) {
		t.Fatalf("the read past the newly learned end got %v", err)
	}
}

func BenchmarkWarmMissing(b *testing.B) {
	for _, blocks := range []int64{1024, 65536} {
		s := &Source{size: blocks * blockSize, present: make([]uint64, blocks/64)}
		for i := range s.present {
			s.present[i] = math.MaxUint64
		}
		warm := &warmSpans{spans: [][2]int64{{0, blocks}}}
		b.Run(fmt.Sprintf("%dGiB", blocks/1024), func(b *testing.B) {
			for b.Loop() {
				if s.warmMissing(warm) {
					b.Fatal("cached range marked missing")
				}
			}
		})
	}
}
