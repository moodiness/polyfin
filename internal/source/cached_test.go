package source

import (
	"bytes"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/container"
)

// What a playback read is served from the cache with no request, and
// what it did not read fails instead of being fetched.
func TestCachedReadsWithoutRequests(t *testing.T) {
	t.Parallel()
	o, server := newOrigin(t, 8*blockSize)
	cache := newCache(t, 1<<30)
	id := accounts.ID{7}
	if _, ok := cache.Cached(id); ok {
		t.Fatal("a source never opened is cached")
	}
	src := cache.Open(id, Location{URL: server.URL + "/movie.mkv"}, nil)
	defer src.Release()
	ctx := t.Context()
	read := make([]byte, blockSize)
	if _, err := src.ReadAt(ctx, read, blockSize/2); err != nil {
		t.Fatal(err)
	}
	requests := o.requests.Load()

	cached, ok := cache.Cached(id)
	if !ok {
		t.Fatal("the source read is not cached")
	}
	if size, known := cached.KnownSize(); !known || size != 8*blockSize {
		t.Errorf("size %d, %v", size, known)
	}
	got, err := cached.Fetch(ctx, blockSize/2+10, 1000)
	if err != nil || !bytes.Equal(got, o.data[blockSize/2+10:blockSize/2+1010]) {
		t.Fatalf("cached bytes: %v", err)
	}
	// Across the blocks read, then into one that is not.
	if _, err := cached.Fetch(ctx, blockSize, blockSize+1); !errors.Is(err, ErrNotCached) {
		t.Errorf("a span past the blocks read: %v", err)
	}
	if _, err := cached.Fetch(ctx, 7*blockSize, 10); !errors.Is(err, ErrNotCached) {
		t.Errorf("a block not read: %v", err)
	}
	if after := o.requests.Load(); after != requests {
		t.Errorf("%d requests to the host", after-requests)
	}
}

// Served from the cache alone, a request gets the blocks read so far, cut
// short at the first that is not, and says so; one within them is whole.
// The host is never asked, and a source that never answered is Not Found.
func TestCachedServesWhatTheCacheHolds(t *testing.T) {
	t.Parallel()
	o, server := newOrigin(t, 8*blockSize)
	cache := newCache(t, 1<<30)
	id := accounts.ID{9}
	src := cache.Open(id, Location{URL: server.URL + "/episode.mkv"}, nil)
	defer src.Release()
	ctx := t.Context()
	if _, err := src.ReadAt(ctx, make([]byte, 2*blockSize), 0); err != nil {
		t.Fatal(err)
	}
	requests := o.requests.Load()
	cached, ok := cache.Cached(id)
	if !ok {
		t.Fatal("the source read is not cached")
	}
	serve := func(ranges string) ([]byte, int, bool) {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, "/episode", nil)
		if ranges != "" {
			r.Header.Set("Range", ranges)
		}
		w := httptest.NewRecorder()
		cut := cached.Serve(w, r)
		return w.Body.Bytes(), w.Code, cut
	}

	body, status, cut := serve("bytes=0-")
	if status != http.StatusPartialContent || !cut || !bytes.Equal(body, o.data[:2*blockSize]) {
		t.Errorf("from the start: %d, %d bytes, cut %v", status, len(body), cut)
	}
	body, status, cut = serve("bytes=100-1999")
	if status != http.StatusPartialContent || cut || !bytes.Equal(body, o.data[100:2000]) {
		t.Errorf("within the blocks read: %d, %d bytes, cut %v", status, len(body), cut)
	}
	if body, _, cut = serve("bytes=" + strconv.Itoa(5*blockSize) + "-"); len(body) != 0 || !cut {
		t.Errorf("past the blocks read: %d bytes, cut %v", len(body), cut)
	}
	if after := o.requests.Load(); after != requests {
		t.Errorf("%d requests to the host", after-requests)
	}

	unknown := cache.Open(accounts.ID{10}, Location{URL: server.URL + "/other.mkv"}, nil)
	defer unknown.Release()
	r := httptest.NewRequestWithContext(ctx, http.MethodGet, "/other", nil)
	w := httptest.NewRecorder()
	if cut := unknown.Cached().Serve(w, r); w.Code != http.StatusNotFound || !cut {
		t.Errorf("a source that never answered: %d, cut %v", w.Code, cut)
	}
}

// Cached, direct and multi-range reads reject invalid offsets and lengths.
func TestCachedRefusesNegativeRanges(t *testing.T) {
	t.Parallel()
	_, server := newOrigin(t, 2*blockSize)
	cache := newCache(t, 1<<30)
	id := accounts.ID{8}
	src := cache.Open(id, Location{URL: server.URL + "/movie.mkv"}, nil)
	defer src.Release()
	ctx := t.Context()
	if _, err := src.ReadAt(ctx, make([]byte, blockSize), 0); err != nil {
		t.Fatal(err)
	}
	cached, ok := cache.Cached(id)
	if !ok {
		t.Fatal("the source read is not cached")
	}
	for _, r := range []struct {
		off int64
		n   int
	}{{0, -1}, {100, -1 << 20}, {-1, 10}, {math.MaxInt64 - 2, 10}} {
		if got, err := cached.Fetch(ctx, r.off, r.n); err == nil || got != nil {
			t.Errorf("%d bytes at %d from the cache: %d bytes, %v", r.n, r.off, len(got), err)
		}
		if got, err := src.Fetch(ctx, r.off, r.n); err == nil || got != nil {
			t.Errorf("%d bytes at %d from the source: %d bytes, %v", r.n, r.off, len(got), err)
		}
		if got, err := src.FetchRanges(ctx, []container.Range{{Off: r.off, N: r.n}, {N: 5}}); err == nil || got != nil {
			t.Errorf("%d bytes at %d in a batch: %d results, %v", r.n, r.off, len(got), err)
		}
	}
}
