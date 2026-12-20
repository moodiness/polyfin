package audiosegments

import (
	"math/bits"
	"time"
)

const (
	// maxBitErrors is how many of their 32 bits two frames may differ by
	// and still sound the same: the same sound decoded from two files
	// differs by a few, unrelated sounds by about 16.
	maxBitErrors = 8
	// closeBy is how far apart, in frames, two frames that sound the same
	// must be for either to count: unrelated sounds give a few frames that
	// sound the same, alone, which would otherwise stretch a stretch shared
	// past its end.
	closeBy = 3
	// maxGap is how many frames in a row that do not count a stretch two
	// fingerprints share may hold, about a second: a few frames of the
	// same sound differ more, where a codec dropped more of it.
	maxGap = 15
)

// sameFrame reports whether two frames sound the same: neither is silent
// and they differ by maxBitErrors bits at most.
func sameFrame(a, b uint32) bool {
	return a != 0 && b != 0 && bits.OnesCount32(a^b) <= maxBitErrors
}

// span is a part of a file, from Start to End.
type span struct {
	Start, End time.Duration
}

func (s span) length() time.Duration { return s.End - s.Start }

// match is a stretch of audio two fingerprints share: where it is in the
// file of the first, a, and in that of the second, b.
type match struct {
	a, b span
}

// shared finds the longest stretch of audio two fingerprints share
// lasting from shortest to longest, at any place in each. A stretch
// longer than longest is no such stretch, not even in part: two files of
// the same episode, or two that share a long recap, share minutes. Each
// shift of one fingerprint against the other is tried: a stretch is
// frames that sound the same (see sameFrame) at that shift, closeBy frames
// apart at most, but for gaps of maxGap frames at most.
func shared(a, b Fingerprint, shortest, longest time.Duration) (match, bool) {
	// A stretch includes both endpoints. Count whole frame intervals,
	// rounding up, and never compare shifts with too little overlap.
	n := min(len(a.Frames), len(b.Frames))
	if n < 2 || shortest > time.Duration(n-1)*frameTime || longest < shortest {
		return match{}, false
	}
	needed := 2
	if shortest > 0 {
		needed += int((shortest - 1) / frameTime)
	}
	var best match
	found := false
	consider := func(shift, first, last int) {
		found, best = longer(a, b, shift, first, last, shortest, longest, found, best)
	}
	for shift := needed - len(a.Frames); shift <= len(b.Frames)-needed; shift++ {
		from, to := max(0, -shift), min(len(a.Frames), len(b.Frames)-shift)
		if !mayShare(a.Frames[from:to], b.Frames[from+shift:to+shift], needed) {
			continue
		}
		first, last, previous := -1, -1, -1
		for i := from; i < to; i++ {
			if !sameFrame(a.Frames[i], b.Frames[i+shift]) {
				continue
			}
			if previous >= 0 && i-previous <= closeBy {
				if first >= 0 && previous-last > maxGap+1 {
					consider(shift, first, last)
					first = -1
				}
				if first < 0 {
					first = previous
				}
				last = i
			}
			previous = i
		}
		if first >= 0 {
			consider(shift, first, last)
		}
	}
	return best, found
}

// mayShare rules out shifts that cannot contain a stretch of needed
// frames. Every maxGap+1 consecutive frames inside one must contain a
// counted frame, with its partner at most closeBy frames to either side.
// Space the windows so that any such stretch contains a whole window.
// A hit still needs the full comparison, including the length limit.
func mayShare(a, b []uint32, needed int) bool {
	const width = maxGap + 1 + 2*closeBy
	if needed < 2*width {
		return true
	}
	for end := needed; end <= len(a); end += needed - width + 1 {
		previous := -closeBy - 1
		for i := end - width; i < end; i++ {
			if sameFrame(a[i], b[i]) {
				if i-previous <= closeBy {
					return true
				}
				previous = i
			}
		}
	}
	return false
}

// longer keeps the stretch of frames first to last of a, at shift in b,
// over best when it lasts from shortest to longest and longer than best.
func longer(a, b Fingerprint, shift, first, last int, shortest, longest time.Duration, found bool, best match) (bool, match) {
	stretch := match{
		a: span{a.at(first), a.at(last)},
		b: span{b.at(first + shift), b.at(last + shift)},
	}
	length := stretch.a.length()
	if length < shortest || length > longest || found && length <= best.a.length() {
		return found, best
	}
	return true, stretch
}
