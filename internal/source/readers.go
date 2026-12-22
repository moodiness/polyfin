package source

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"slices"
	"sync"
)

// Reader reads a source on behalf of one request: an FFmpeg or ffprobe
// connection to the loopback address, a player's relayed request, or a
// read of the container's index. The blocks it waits for are tagged with
// it: the fetch serves the newest reader first, and a reader that gave up
// or closed stops wanting them. Only the newest streaming reader moves the
// window read ahead of it, so that a request FFmpeg is leaving, or a job
// replaced, does not pull its connection back to where it was.
type Reader struct {
	s         *Source
	streaming bool
	relay     bool // a player reading a file directly through Polyfin
	// bound holds the reader within the source's first bytes until lifted
	// (see Bound), nil for none.
	bound *Bound
	// guarded by the source's lock: closed, waiting is the block waited
	// for, -1 for none, and from and last the blocks a run of sequential
	// reads started at and last read.
	closed     bool
	done       chan struct{}
	waiting    int64
	from, last int64
}

// window is the read-ahead window of a streaming reader: the blocks from
// cursor to horizon are fetched ahead of it, by requests asking up to
// limit at most, noEnd for open-ended ones (see askedUntil).
type window struct {
	owner                  *Reader
	cursor, horizon, limit int64
}

// Bound holds the readers of a request served within it (see ServeWithin)
// to a source's first bytes, until it is lifted: what they read past it
// is what the cache holds, they wait for the rest until Lift, and nothing
// past it is fetched for them meanwhile, read ahead or not. The window a
// streaming one reads ahead of stops there, and so do the requests made
// for it: the host sends nothing past it.
type Bound struct {
	// blocks is the first block past the bound.
	blocks int64
	lifted chan struct{}
	once   sync.Once
}

// NewBound returns a bound at end, the first byte past it.
func NewBound(end int64) *Bound {
	return &Bound{blocks: blocksThrough(end), lifted: make(chan struct{})}
}

// blocksThrough counts the blocks before end, including a partial one.
func blocksThrough(end int64) int64 {
	return (min(max(end, 0), maxSize) + blockSize - 1) / blockSize
}

// Lift lets the readers within b read on, as any other. It may be called
// more than once.
func (b *Bound) Lift() {
	b.once.Do(func() { close(b.lifted) })
}

// holding reports whether b, unless nil, still holds its readers.
func (b *Bound) holding() bool {
	if b == nil {
		return false
	}
	select {
	case <-b.lifted:
		return false
	default:
		return true
	}
}

// NewReader returns a reader of the source for one request that streams
// it, reading ahead of it as long as it is the newest one: by a few tens
// of MiB as it starts, by up to the cache's budget once it read as much
// in order. The caller closes it once done.
func (s *Source) NewReader() *Reader {
	return s.reader(true, nil)
}

func (s *Source) reader(streaming bool, bound *Bound) *Reader {
	r := &Reader{s: s, streaming: streaming, bound: bound, waiting: -1, last: -1}
	s.mu.Lock()
	s.readers = append(s.readers, r)
	if streaming {
		s.attached++
	}
	s.mu.Unlock()
	return r
}

// Close ends the reader: it no longer wants anything, and its window, if
// it had it, closes.
func (r *Reader) Close() {
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.closed {
		return
	}
	r.closed = true
	if r.done != nil {
		close(r.done)
	}
	s.readers = slices.DeleteFunc(s.readers, func(other *Reader) bool { return other == r })
	if r.streaming {
		s.attached--
	}
	if s.window.owner == r {
		s.window = window{}
		// If a player is still waiting when a newer request leaves,
		// keep its retry open-ended instead of asking for a single
		// block and immediately reconnecting for the rest.
		if other := s.newestStreaming(); other != nil && other.waiting >= 0 && other.relay {
			s.moveWindow(other, other.waiting)
		}
	}
}

// doneLocked is closed when the reader closes. Only a reader that waits
// needs the channel. The source's lock is held and the reader open.
func (r *Reader) doneLocked() <-chan struct{} {
	if r.done == nil {
		r.done = make(chan struct{})
	}
	return r.done
}

// Size returns the size of the source, reaching it if needed: where its
// host's answers stop, when they stop short of the size it tells (see
// cutShort). A source that does not announce it is read to its end.
func (r *Reader) Size(ctx context.Context) (int64, error) {
	for block := int64(0); ; block++ {
		if size, known := r.s.extent(); known {
			return size, nil
		}
		if err := r.s.wait(ctx, r, block); err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
	}
}

// ReadAt reads len(p) bytes at off, waiting for the blocks not cached yet
// at most until ctx is done, and for those past its bound, until it is
// lifted (see Bound).
func (r *Reader) ReadAt(ctx context.Context, p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fs.ErrInvalid
	}
	s := r.s
	n := 0
	for refetched := false; n < len(p); {
		position := off + int64(n)
		if size, known := s.extent(); position >= maxSize || known && position >= size {
			return n, io.EOF
		}
		block := position / blockSize
		if err := r.within(ctx, position); err != nil {
			return n, err
		}
		end := (block + 1) * blockSize
		part := p[n:][:min(int64(len(p)-n), end-position)]
		copied, err := s.waitRead(ctx, r, block, int(position%blockSize), part)
		if err != nil {
			return n, err
		}
		if copied > 0 {
			n += copied
			continue
		}
		if size, known := s.extent(); known {
			// The wait may have discovered the end inside this very block.
			if position >= size {
				return n, io.EOF
			}
			part = part[:min(int64(len(part)), size-position)]
		}
		index := block / s.cache.chunkBlocks
		read, err := s.readChunk(index, part, position-index*s.cache.chunkBlocks*blockSize)
		if errors.Is(err, fs.ErrNotExist) && !refetched {
			// The chunk was evicted between the wait and the read, or its
			// file removed from outside: fetch it again, once.
			s.cache.lose(s, index)
			refetched = true
			continue
		}
		n += read
		first := s.firstRead(block, read)
		s.cache.misses.Add(int64(first))
		s.cache.hits.Add(int64(read - first))
		if err != nil && (!errors.Is(err, io.EOF) || read < len(part)) {
			return n, err
		}
		refetched = false
	}
	return n, nil
}

// within waits for a position past the bound until its block is cached,
// the bound is lifted, the source ends or the read stops.
func (r *Reader) within(ctx context.Context, position int64) error {
	block := position / blockSize
	if !r.bound.holding() || block < r.bound.blocks {
		return nil
	}
	s := r.s
	for {
		s.mu.Lock()
		if r.closed {
			s.mu.Unlock()
			return fs.ErrClosed
		}
		if end := s.extentLocked(); end >= 0 && position >= end {
			s.mu.Unlock()
			return io.EOF
		}
		if s.has(block) {
			s.mu.Unlock()
			return nil
		}
		if err := s.waitErrorLocked(ctx); err != nil {
			s.mu.Unlock()
			return err
		}
		progress, closed := s.progressLocked(), r.doneLocked()
		s.mu.Unlock()
		select {
		case <-progress:
		case <-closed:
			return fs.ErrClosed
		case <-r.bound.lifted:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// moveWindow places the read-ahead window after block, which r reads, when
// r is the newest streaming reader. The window grows with what r read in
// order: twice as much, from the cache's readahead to its budget. A reader
// within a bound has it stop there, and its requests too (see Bound). The
// source's lock is held.
func (s *Source) moveWindow(r *Reader, block int64) {
	if r.last < 0 || block < r.last || block > r.last+skipLimit {
		r.from = block
	}
	r.last = block
	if s.newestStreaming() != r {
		return
	}
	ahead := min(max(2*(block-r.from), s.cache.readahead), max(s.cache.aheadBudget(), s.cache.readahead))
	w := window{owner: r, cursor: block, horizon: block + 1 + ahead, limit: noEnd}
	if r.bound.holding() {
		w.horizon, w.limit = min(w.horizon, r.bound.blocks), r.bound.blocks
	}
	s.window = w
}

// newestStreaming is the newest streaming reader open, or nil. The
// source's lock is held.
func (s *Source) newestStreaming() *Reader {
	for i := len(s.readers) - 1; i >= 0; i-- {
		if s.readers[i].streaming {
			return s.readers[i]
		}
	}
	return nil
}

// newest is the newest reader open, or nil. The source's lock is held.
func (s *Source) newest() *Reader {
	if len(s.readers) == 0 {
		return nil
	}
	return s.readers[len(s.readers)-1]
}

// missingAhead reports whether a block of the read-ahead window is not
// cached yet, while the source is read ahead. The source's lock is held.
func (s *Source) missingAhead() bool {
	if s.window.owner == nil || !s.readsAhead() {
		return false
	}
	return s.firstMissing(s.window.cursor, s.window.horizon) < s.window.horizon
}

// Span is a range of a source's bytes, from Off to End, excluded.
type Span struct {
	Off, End int64
}

// warmSpans are the blocks a Warm keeps read, first block included, last
// excluded, by span.
type warmSpans struct {
	spans [][2]int64
	// A preload must stay in the spans it budgeted (see nextOf).
	preload bool
	err     error
}

// Warm reads spans of the source into the cache ahead of any reader, after
// what readers wait for and read ahead: the bytes a playback about to start
// reads first. It returns once they are all cached, the source failed, or
// ctx is done.
func (s *Source) Warm(ctx context.Context, spans ...Span) error {
	return s.warm(ctx, false, spans...)
}

func (s *Source) warm(ctx context.Context, preload bool, spans ...Span) error {
	warm := &warmSpans{preload: preload}
	for _, span := range spans {
		if span.End > span.Off && span.Off >= 0 && span.Off < maxSize {
			warm.spans = append(warm.spans, [2]int64{span.Off / blockSize, blocksThrough(span.End)})
		}
	}
	if len(warm.spans) == 0 {
		return nil
	}
	s.mu.Lock()
	s.warms = append(s.warms, warm)
	defer func() {
		s.mu.Lock()
		s.warms = slices.DeleteFunc(s.warms, func(other *warmSpans) bool { return other == warm })
		s.mu.Unlock()
	}()
	for {
		if err := s.waitErrorLocked(ctx); err != nil {
			s.mu.Unlock()
			return err
		}
		if !s.warmMissing(warm) {
			err := warm.err
			s.mu.Unlock()
			return err
		}
		s.kick()
		progress := s.progressLocked()
		s.mu.Unlock()
		select {
		case <-progress:
		case <-ctx.Done():
			return ctx.Err()
		}
		s.mu.Lock()
	}
}

// warmMissing reports whether a block a warm keeps read is not cached.
// The source's lock is held.
func (s *Source) warmMissing(warm *warmSpans) bool {
	for _, span := range warm.spans {
		if s.firstMissing(span[0], span[1]) < span[1] {
			return true
		}
	}
	return false
}
