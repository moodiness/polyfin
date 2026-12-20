package audiosegments

import (
	"bytes"
	"math/rand/v2"
	"testing"
	"time"
)

// Each pair is only just close enough to count, and each gap is as
// wide as allowed. Slide the whole stretch across the frame windows
// with no extra frames to spare at its right edge.
func TestSharedKeepsSparseMatchesAtEveryOffset(t *testing.T) {
	t.Parallel()
	const distance = 13*(closeBy+maxGap+1) + closeBy
	for start := range distance {
		a := Fingerprint{Frames: make([]uint32, start+distance+1)}
		b := Fingerprint{Frames: make([]uint32, len(a.Frames)+5), Start: time.Minute}
		for i := start; i < len(a.Frames); i += closeBy + maxGap + 1 {
			a.Frames[i], a.Frames[i+closeBy] = 1, 1
		}
		copy(b.Frames[5:], a.Frames)
		want := match{span{a.at(start), a.at(start + distance)}, span{b.at(start + 5), b.at(start + distance + 5)}}
		duration := want.a.length()
		if got, ok := shared(a, b, duration, duration); !ok || got != want {
			t.Fatalf("offset %d: %v, %v, want %v", start, got, ok, want)
		}
	}
}

func BenchmarkShared(b *testing.B) {
	// Four minutes of the opening of each episode, with and without
	// a 45-second theme at different offsets.
	const frames = 240 * sampleRate / hop
	r := rand.New(rand.NewPCG(1234, 5678))
	a := Fingerprint{Frames: make([]uint32, frames)}
	other := Fingerprint{Frames: make([]uint32, frames)}
	for i := range a.Frames {
		a.Frames[i], other.Frames[i] = r.Uint32(), r.Uint32()
	}
	b.Run("unrelated", func(b *testing.B) {
		for b.Loop() {
			if _, found := shared(a, other, shortestIntro, longestIntro); found {
				b.Fatal("unrelated episodes share an intro")
			}
		}
	})
	copy(other.Frames[700:], a.Frames[100:803])
	b.Run("intro", func(b *testing.B) {
		for b.Loop() {
			if _, found := shared(a, other, shortestIntro, longestIntro); !found {
				b.Fatal("missed the intro")
			}
		}
	})
}

func BenchmarkFingerprint(b *testing.B) {
	raw := make([]byte, 30*sampleRate*2)
	r := rand.New(rand.NewPCG(1234, 5678))
	for i := range raw {
		raw[i] = byte(r.Uint32())
	}
	for b.Loop() {
		if got, err := fingerprint(bytes.NewReader(raw), 0); err != nil || len(got.Frames) == 0 {
			b.Fatalf("frames: %d, %v", len(got.Frames), err)
		}
	}
}
