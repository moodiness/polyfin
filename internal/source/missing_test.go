package source

import (
	"math"
	"math/rand/v2"
	"testing"
)

// missingByBlock counts what Missing does, block by block: for spans
// small enough to walk.
func missingByBlock(s *Source, spans ...Span) int64 {
	var missing int64
	for _, span := range spans {
		for block := max(span.Off, 0) / blockSize; block*blockSize < span.End; block++ {
			if s.missing(block) {
				missing += min((block+1)*blockSize, span.End) - block*blockSize
			}
		}
	}
	return missing
}

// Missing counts the blocks of spans not cached, whole but the last of
// each span, within the file, as walking them block by block does.
func TestMissingCountsBlocks(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 2))
	at := func(blocks int64) int64 { return r.Int64N((blocks+2)*blockSize) - blockSize }
	for range 5000 {
		blocks := 1 + r.Int64N(300)
		s := &Source{size: r.Int64N(blocks * blockSize)}
		switch r.IntN(4) {
		case 0:
			s.size = -1
		case 1:
			s.cut = r.Int64N(s.size + 1)
		}
		s.present = make([]uint64, r.IntN(7))
		for i := range s.present {
			s.present[i] = r.Uint64() & r.Uint64()
		}
		spans := make([]Span, r.IntN(3))
		for i := range spans {
			spans[i] = Span{Off: at(blocks), End: at(blocks)}
			if r.IntN(2) == 0 {
				spans[i].Off, spans[i].End = min(spans[i].Off, spans[i].End), max(spans[i].Off, spans[i].End)
			}
		}
		if got, want := s.Missing(spans...), missingByBlock(s, spans...); got != want {
			t.Fatalf("size %d, cut %d, cached %x: %d bytes of %v missing, want %d", s.size, s.cut, s.present, got, spans, want)
		}
	}
}

func TestFirstMissingMatchesBlockScan(t *testing.T) {
	t.Parallel()
	for _, present := range [][]uint64{nil, {0, 0}, {math.MaxUint64, math.MaxUint64, 0x7f}, {1<<63 - 1, 0xf0f0}} {
		for _, size := range []int64{-1, 0, 64 * blockSize, 64*blockSize + 1, 200 * blockSize} {
			for _, cut := range []int64{0, 63*blockSize + 1} {
				s := &Source{present: present, size: size, cut: cut}
				for first := range int64(140) {
					for last := first; last <= 140; last++ {
						want := first
						for want < last && !s.missing(want) {
							want++
						}
						if got := s.firstMissing(first, last); got != want {
							t.Fatalf("cached %x, size %d, cut %d, [%d,%d): got %d, want %d", present, size, cut, first, last, got, want)
						}
					}
				}
			}
		}
	}
}

// Missing counts spans as large as an int64 goes, of a source whose host
// tells such a size, without walking their blocks: the count stops at
// math.MaxInt64.
func TestMissingHugeSpans(t *testing.T) {
	t.Parallel()
	s := &Source{size: math.MaxInt64, present: []uint64{0b1011}}
	whole := Span{Off: math.MinInt64 + 50, End: math.MaxInt64}
	if got, want := s.Missing(whole), int64(math.MaxInt64-3*blockSize); got != want {
		t.Errorf("%d bytes of the whole file missing, want %d", got, want)
	}
	if got := s.Missing(whole, whole); got != math.MaxInt64 {
		t.Errorf("%d bytes of the whole file twice missing, want %d", got, int64(math.MaxInt64))
	}
	if got, want := s.Missing(Span{Off: math.MaxInt64 - 1, End: math.MaxInt64}), int64(blockSize-1); got != want {
		t.Errorf("%d bytes of the last block missing, want %d", got, want)
	}
	large := &Source{size: 1 << 62}
	if got := large.Missing(Span{Off: math.MinInt64 + 50, End: 1 << 62}); got != 1<<62 {
		t.Errorf("%d bytes of a file of %d missing, want them all", got, int64(1<<62))
	}
}
