package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/relayed"
)

// ErrNotCached reports bytes of a source the cache does not hold: Cached
// reads them with no request.
var ErrNotCached = errors.New("not in the source cache")

// Cached reads what the cache holds of a source, and nothing else: never a
// request to its host, never a wait, never a block marked as read lately.
// Thumbnails made during a play read the keyframes the playback brought in
// so.
type Cached struct {
	s *Source
}

// Cached returns what the cache holds of the source of id, false when it
// holds no such source.
func (c *Cache) Cached(id accounts.ID) (Cached, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.sources[id]
	return Cached{s: s}, s != nil
}

// Cached returns what the cache holds of the source.
func (s *Source) Cached() Cached {
	return Cached{s: s}
}

// KnownSize returns the size of the source, once it answered.
func (c Cached) KnownSize() (int64, bool) {
	return c.s.knownSize()
}

// Host is the host name the source is read from now, without its port:
// the one its origin redirected it to once that is pinned, else its
// origin's.
func (c Cached) Host() string {
	c.s.mu.Lock()
	host := c.s.host()
	c.s.mu.Unlock()
	return (&url.URL{Host: host}).Hostname()
}

// ReadAt reads len(p) bytes at off from the blocks cached, failing with
// ErrNotCached at the first that is not.
func (c Cached) ReadAt(_ context.Context, p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fs.ErrInvalid
	}
	s := c.s
	n := 0
	for n < len(p) {
		position := off + int64(n)
		block := position / blockSize
		s.mu.Lock()
		size := s.extentLocked()
		has := s.has(block)
		s.mu.Unlock()
		if position >= maxSize || size >= 0 && position >= size {
			return n, io.EOF
		}
		if !has {
			return n, fmt.Errorf("%w: %d bytes at %d", ErrNotCached, len(p), off)
		}
		end := (block + 1) * blockSize
		if size >= 0 {
			end = min(end, size)
		}
		part := p[n:][:min(int64(len(p)-n), end-position)]
		index := block / s.cache.chunkBlocks
		read, err := readFileAt(s.chunkPath(index), part, position-index*s.cache.chunkBlocks*blockSize)
		// A block evicted meanwhile may have left its chunk's file gone, or
		// holding other blocks alone.
		s.mu.Lock()
		has = s.has(block)
		s.mu.Unlock()
		switch {
		case errors.Is(err, fs.ErrNotExist) || !has:
			return n, fmt.Errorf("%w: %d bytes at %d", ErrNotCached, len(p), off)
		case err != nil && (!errors.Is(err, io.EOF) || read < len(part)):
			return n + read, err
		}
		n += read
	}
	return n, nil
}

// Fetch returns the n bytes at off, or fewer at the end of the source. A
// range starting before the source or of a negative length is refused, as
// Source refuses it.
func (c Cached) Fetch(ctx context.Context, off int64, n int) ([]byte, error) {
	if err := checkRange(off, n); err != nil {
		return nil, err
	}
	if size, known := c.KnownSize(); known {
		n = int(max(0, min(int64(n), size-off)))
	}
	p := make([]byte, n)
	read, err := c.ReadAt(ctx, p, off)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return p[:read], err
}

// Serve answers a request for the source's bytes as ServeHTTP does, byte
// ranges included, with what the cache holds alone: never a request to
// its host, never a wait. An answer stops at the first block the cache
// does not hold, cut short of its length, which FFmpeg reads as an error;
// one for a source whose size is not known yet is Not Found. It reports
// whether the answer was cut short so, or not given.
func (c Cached) Serve(w http.ResponseWriter, r *http.Request) (cut bool) {
	size, known := c.KnownSize()
	if !known {
		http.Error(w, ErrNotCached.Error(), http.StatusNotFound)
		return true
	}
	// Set, the type is not sniffed from the first bytes, which the cache
	// may not hold.
	w.Header().Set("Content-Type", relayed.MediaType(c.s.ContentType()))
	relayed.Sandbox(w.Header())
	served := &cachedReader{cached: c, ctx: r.Context()}
	http.ServeContent(w, r, "", time.Time{}, io.NewSectionReader(served, 0, size))
	return served.cut
}

// cachedReader reads what the cache holds of a source on behalf of one
// request, and tells whether it met a block it does not hold.
type cachedReader struct {
	cached Cached
	ctx    context.Context
	cut    bool
}

func (r *cachedReader) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.cached.ReadAt(r.ctx, p, off)
	if errors.Is(err, ErrNotCached) {
		r.cut = true
	}
	return n, err
}

func readFileAt(path string, p []byte, off int64) (int, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	return file.ReadAt(p, off)
}
