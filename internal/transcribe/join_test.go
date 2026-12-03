package transcribe

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/subtitles"
)

func cueTimes(cues []subtitles.Cue) []string {
	described := make([]string, len(cues))
	for i, cue := range cues {
		described[i] = fmt.Sprintf("%s-%s %s", cue.Start, cue.End, strings.Join(cue.Lines, "|"))
	}
	return described
}

// Segments are shifted by their chunk's start; speech the overlap heard
// twice is kept once, by the chunk that holds its middle before the
// middle of the overlap, whole when that chunk heard it whole.
func TestJoinKeepsTheOverlapOnce(t *testing.T) {
	t.Parallel()
	second := func(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }
	pieces := []Piece{
		{Chunk: Chunk{Start: 0, Length: 615 * time.Second}, Segments: []Segment{
			{Start: second(5), End: second(7), Text: " Hello."},
			// Heard whole here, cut at the next chunk's start.
			{Start: second(599), End: second(601), Text: "Across the start."},
			// Its middle is past the overlap's: the next chunk keeps it.
			{Start: second(608), End: second(610), Text: "In the overlap."},
			// Cut at this chunk's end.
			{Start: second(614), End: second(615), Text: "Across"},
		}},
		{Chunk: Chunk{Start: 600 * time.Second, Length: 615 * time.Second}, Segments: []Segment{
			{Start: 0, End: second(1), Text: "the start."},
			{Start: second(8), End: second(10), Text: "In the overlap."},
			{Start: second(14), End: second(16), Text: "Across the end."},
			{Start: second(30), End: second(29), Text: "Ends before it starts."},
			{Start: second(40), End: second(41), Text: "   "},
		}},
		{Chunk: Chunk{Start: 1200 * time.Second, Length: 60 * time.Second}, Segments: []Segment{
			{Start: second(20), End: second(80), Text: "Past the end of the audio, --> and long enough to take two lines or more."},
		}},
	}
	want := []string{
		"5s-7s Hello.",
		"9m59s-10m1s Across the start.",
		"10m8s-10m10s In the overlap.",
		"10m14s-10m16s Across the end.",
		"10m30s-10m31s Ends before it starts.",
		"20m20s-21m0s Past the end of the audio, -> and long|enough to take two lines or more.",
	}
	if got := cueTimes(Join(pieces)); !slices.Equal(got, want) {
		t.Errorf("cues:\n%q\nwant\n%q", got, want)
	}
}

// Cues that still overlap are cut where the next starts, or kept once
// when they say the same.
func TestJoinCutsOverlappingCues(t *testing.T) {
	t.Parallel()
	pieces := []Piece{{Chunk: Chunk{Length: time.Minute}, Segments: []Segment{
		{Start: time.Second, End: 4 * time.Second, Text: "One"},
		{Start: 3 * time.Second, End: 5 * time.Second, Text: "Two"},
		{Start: 4 * time.Second, End: 6 * time.Second, Text: "Two"},
		{Start: 4 * time.Second, End: 7 * time.Second, Text: "Three"},
	}}}
	want := []string{"1s-3s One", "3s-4s Two", "4s-7s Three"}
	if got := cueTimes(Join(pieces)); !slices.Equal(got, want) {
		t.Errorf("cues %q, want %q", got, want)
	}
	if got := Join(nil); len(got) != 0 {
		t.Errorf("nothing heard: %v", got)
	}
}

// The audio is cut in chunks of ten minutes apart, overlapping by 15
// seconds, the last up to the end.
func TestChunks(t *testing.T) {
	t.Parallel()
	for length, want := range map[time.Duration][]Chunk{
		0:                               {},
		30 * time.Second:                {{0, 30 * time.Second}},
		10 * time.Minute:                {{0, 10 * time.Minute}},
		21 * time.Minute:                {{0, 615 * time.Second}, {10 * time.Minute, 615 * time.Second}, {20 * time.Minute, time.Minute}},
		20*time.Minute + 5*time.Second:  {{0, 615 * time.Second}, {10 * time.Minute, 605 * time.Second}},
		10*time.Minute + 10*time.Second: {{0, 610 * time.Second}},
		20*time.Minute + 16*time.Second: {{0, 615 * time.Second}, {10 * time.Minute, 615 * time.Second}, {20 * time.Minute, 16 * time.Second}},
	} {
		if got := Chunks(length); !slices.Equal(got, want) && len(got)+len(want) > 0 {
			t.Errorf("%s: %v, want %v", length, got, want)
		}
	}
}
