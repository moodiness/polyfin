package source

import (
	"context"
	"errors"
	"io"
	"math"
	"math/bits"
	"time"
)

// preloadPiece is how much Preload reads at a time, between its checks.
const preloadPiece = 8 << 20

// Preloading bounds what Preload reads.
type Preloading struct {
	// Rate is the bytes a second Preload fetches at most, on average.
	Rate int64
	// Reserve is the space Preload leaves free on the disk of the cache's
	// folder.
	Reserve int64
	// Budget is the bytes Preload fetches at most, 0 for no bound.
	Budget int64
	// Idle reports whether Preload may read on: nothing plays. Nil for
	// always.
	Idle func() bool
}

// ErrPreloadHeld reports a preload stopped before its end: something
// played, the disk reached its reserve, or the budget was spent.
var ErrPreloadHeld = errors.New("the preload was held back")

// ErrPreloadUnsupported leaves a source to an actual play if finding
// its length or reaching a span requires reading through unbudgeted bytes.
var ErrPreloadUnsupported = errors.New("the source cannot preload just the requested bytes")

// PreloadBudget leaves most of the cache and of the disk space above
// reserve for actual plays. Preload checks the reserve again at each read.
// A zero budget here means to skip the pass.
func (c *Cache) PreloadBudget(reserve int64) int64 {
	limit := c.policy().Limit
	if free, ok := c.free(); ok {
		limit = min(limit, free-reserve)
	}
	if limit/4 < blockSize {
		return 0
	}
	return limit / 4
}

// Preload reads into the cache the spans of the source that spans gives
// for its size, for a play that may come: in the background, as Warm
// does, in pieces of preloadPiece. Before each piece, nothing may play,
// the disk of the cache's folder must keep the reserve free past it, and
// the budget must hold it; the pieces are spaced so that what is fetched
// averages at most the rate. Pieces already cached cost nothing. It
// returns the bytes fetched, with ErrPreloadHeld when a check stopped it.
func (s *Source) Preload(ctx context.Context, p Preloading, spans func(size int64) []Span) (int64, error) {
	c := s.cache
	started := c.now()
	var fetched int64
	size, sized := s.extent()
	if !sized {
		// Size would keep reading until EOF on a chunked response.
		// A speculative read may only discover the size from the head.
		s.mu.Lock()
		head := !s.has(0)
		s.mu.Unlock()
		if head {
			if p.Budget > 0 && p.Budget < blockSize || !c.mayPreload(p, blockSize) {
				return 0, ErrPreloadHeld
			}
			r := s.reader(false, nil)
			err := s.wait(ctx, r, 0)
			r.Close()
			if err != nil && !errors.Is(err, io.EOF) {
				return 0, err
			}
			fetched = blockSize
		}
		size, sized = s.extent()
		if sized {
			fetched = min(fetched, size)
		}
		if err := c.pacePreload(ctx, started, fetched, p.Rate); err != nil {
			return fetched, err
		}
		if !sized {
			return fetched, ErrPreloadUnsupported
		}
	}
	for _, span := range spans(size) {
		span.Off, span.End = max(span.Off, 0), min(span.End, size)
		for off := span.Off; off < span.End; off += preloadPiece {
			piece := Span{Off: off, End: min(off+preloadPiece, span.End)}
			missing := s.missingBytes(piece)
			if missing == 0 {
				continue
			}
			if p.Budget > 0 && fetched+missing > p.Budget || !c.mayPreload(p, missing) {
				return fetched, ErrPreloadHeld
			}
			if err := s.warm(ctx, true, piece); err != nil {
				// Only complete pieces count. A subtitle fill interrupted by
				// playback checks the cache again before resuming.
				return fetched, err
			}
			fetched += missing
			if err := c.pacePreload(ctx, started, fetched, p.Rate); err != nil {
				return fetched, err
			}
		}
	}
	return fetched, nil
}

// pacePreload counts the first block too, even for short files or a
// source that never supplied its length.
func (c *Cache) pacePreload(ctx context.Context, started time.Time, fetched, rate int64) error {
	if rate <= 0 || fetched == 0 {
		return nil
	}
	due := started.Add(time.Duration(float64(fetched) / float64(rate) * float64(time.Second)))
	if wait := due.Sub(c.now()); wait > 0 {
		return c.sleep(ctx, wait)
	}
	return nil
}

// mayPreload reports whether Preload may fetch n bytes more: nothing
// plays, and the disk keeps its reserve past them.
func (c *Cache) mayPreload(p Preloading, n int64) bool {
	if p.Idle != nil && !p.Idle() {
		return false
	}
	free, ok := c.free()
	return !ok || free-n >= p.Reserve
}

// missingBytes is how many bytes the blocks of span not cached yet hold,
// those Warm fetches for it. The source's size is known.
func (s *Source) missingBytes(span Span) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var missing int64
	for block := span.Off / blockSize; block*blockSize < span.End; block++ {
		if s.missing(block) {
			missing += min(blockSize, s.extentLocked()-block*blockSize)
		}
	}
	return missing
}

// Missing is how many bytes of spans the cache lacks, those Warm fetches
// for them: their blocks not cached, whole, up to where each span ends,
// which is within the file. It counts the blocks of a span at once, less
// those cached: what it walks under the source's lock is the blocks the
// cache holds, not the span, which a host's size and a file's index may
// make as large as an int64 goes. The count stops at math.MaxInt64.
func (s *Source) Missing(spans ...Span) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var missing int64
	for _, span := range spans {
		first := max(span.Off, 0) / blockSize
		// The blocks counted start before the span ends, within the file.
		end := span.End
		if extent := s.extentLocked(); extent >= 0 {
			end = min(end, extent)
		}
		if end <= first*blockSize {
			continue
		}
		last := (end - 1) / blockSize
		// Each block counts whole but the last, up to where the span ends.
		tail := min(blockSize, span.End-last*blockSize)
		n := (last-first)*blockSize + tail
		cached := s.cachedBlocks(first, last)
		if s.has(last) {
			cached, n = cached-1, n-tail
		}
		n -= cached * blockSize
		missing = min(missing, math.MaxInt64-n) + n
	}
	return missing
}

// firstMissing returns the first uncached block in [first, last) before
// EOF, or last if none. Skip whole words of cached blocks under the lock.
func (s *Source) firstMissing(first, last int64) int64 {
	limit := last
	if end := s.extentLocked(); end >= 0 {
		limit = min(limit, blocksThrough(end))
	}
	if first >= limit {
		return last
	}
	mask := ^uint64(0) << (uint(first) % 64)
	for word := first / 64; word*64 < limit; word++ {
		if word >= int64(len(s.present)) {
			return max(first, word*64)
		}
		if gaps := ^s.present[word] & mask; gaps != 0 {
			if gap := word*64 + int64(bits.TrailingZeros64(gaps)); gap < limit {
				return gap
			}
			break
		}
		mask = math.MaxUint64
	}
	return last
}

// cachedBlocks counts the blocks cached from first to last, both
// included. The source's lock is held.
func (s *Source) cachedBlocks(first, last int64) int64 {
	n := 0
	for word := first / 64; word <= last/64 && word < int64(len(s.present)); word++ {
		set := s.present[word]
		if word == first/64 {
			set &^= uint64(1)<<(first%64) - 1
		}
		if word == last/64 {
			set &= ^uint64(0) >> (63 - last%64)
		}
		n += bits.OnesCount64(set)
	}
	return int64(n)
}
