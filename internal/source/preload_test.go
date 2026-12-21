package source

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

func TestPreloadDoesNotReadThroughAnUnknownLength(t *testing.T) {
	t.Parallel()
	o, server := newOrigin(t, 12*blockSize+17)
	o.rangeless = true
	c := newCache(t, 1<<30)
	s := c.Open(accounts.ID{1}, Location{URL: server.URL + "/chunked"}, nil)
	defer s.Release()
	n, err := s.Preload(t.Context(), Preloading{Budget: blockSize}, func(size int64) []Span { return []Span{{0, size}} })
	if used := c.Usage().Used; !errors.Is(err, ErrPreloadUnsupported) || n != blockSize || used > blockSize {
		t.Fatalf("reported %d bytes, cached %d with budget %d, error %v", n, used, blockSize, err)
	}
	if size, err := s.Size(t.Context()); err != nil || size != int64(len(o.data)) {
		t.Fatalf("size on demand: %d, %v", size, err)
	}
}

func TestPreloadChecksTheFirstBlockAgainstTheBudget(t *testing.T) {
	t.Parallel()
	o, server := newOrigin(t, 3*blockSize)
	c := newCache(t, 1<<30)
	s := c.Open(accounts.ID{1}, Location{URL: server.URL + "/movie"}, nil)
	defer s.Release()
	n, err := s.Preload(t.Context(), Preloading{Budget: blockSize - 1}, func(size int64) []Span { return []Span{{0, size}} })
	if !errors.Is(err, ErrPreloadHeld) || n != 0 || o.requests.Load() != 0 {
		t.Fatalf("reported %d bytes, requests %d with less than one block left, error %v", n, o.requests.Load(), err)
	}
}

func TestPreloadBudgetFollowsFreeSpaceAboveTheReserve(t *testing.T) {
	t.Parallel()
	c := newCache(t, 1<<30)
	for _, tc := range []struct {
		free     int64
		measured bool
		want     int64
	}{
		{0, false, 256 << 20},
		{2 << 30, true, 256 << 20},
		{128 << 20, true, 16 << 20},
		{65 << 20, true, 0},
		{64 << 20, true, 0},
		{60 << 20, true, 0},
	} {
		c.free = func() (int64, bool) { return tc.free, tc.measured }
		if got := c.PreloadBudget(64 << 20); got != tc.want {
			t.Errorf("free %d, measured %t: budget %d, want %d", tc.free, tc.measured, got, tc.want)
		}
	}
}

// A host announces a length but sends the file from byte zero for a
// range at its end. Only a play may pay for the intervening blocks.
func TestPreloadLeavesReadThroughToAPlay(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		whole int
		want  int64
		err   error
	}{
		{"ranges", 0, 2 * blockSize, nil},
		{"whole", 10, blockSize, ErrPreloadUnsupported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const size = 18 * blockSize
			o, server := newOrigin(t, size)
			o.whole = tc.whole
			c := newCache(t, 1<<30)
			s := c.Open(accounts.ID{1}, Location{URL: server.URL + "/headtail"}, nil)
			defer s.Release()
			n, err := s.Preload(t.Context(), Preloading{Budget: 2 * blockSize}, func(size int64) []Span { return []Span{{0, blockSize}, {size - blockSize, size}} })
			if used := c.Usage().Used; !errors.Is(err, tc.err) || n != tc.want || used != n {
				t.Fatalf("reported %d vs cached %d, error %v, want %d and %v", n, used, err, tc.want, tc.err)
			}
			var last [1]byte
			if _, err := s.ReadAt(t.Context(), last[:], size-1); err != nil || last[0] != o.data[size-1] {
				t.Fatalf("reading the end on demand: %x %v", last, err)
			}
		})
	}
}

// A first block can be the entire preload. It counts toward the rate
// once, with no delay at all when served from cache.
func TestPreloadPacesEvenAShortFile(t *testing.T) {
	t.Parallel()
	_, server := newOrigin(t, blockSize/2)
	c := newCache(t, 1<<30)
	var waited time.Duration
	c.sleep = func(_ context.Context, d time.Duration) error { waited += d; return nil }
	now := time.Now()
	c.now = func() time.Time { return now }
	s := c.Open(accounts.ID{1}, Location{URL: server.URL + "/short"}, nil)
	defer s.Release()
	for range 2 {
		if _, err := s.Preload(t.Context(), Preloading{Rate: blockSize}, func(size int64) []Span { return []Span{{0, size}} }); err != nil {
			t.Fatal(err)
		}
		if waited != time.Second/2 {
			t.Fatalf("waited %v, want half a second in all", waited)
		}
	}
}
