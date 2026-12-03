package transcribe

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/subtitles"
)

// Piece is what the endpoint heard in a chunk: its segments, timed within
// the chunk.
type Piece struct {
	Chunk
	Segments []Segment
}

// lineLength is the length lines of a cue are wrapped at, as subtitles
// are usually written.
const lineLength = 42

// Join makes the cues of a version from the pieces of its chunks, in
// order: each segment shifted by its chunk's start, and kept by the chunk
// that holds its middle before the middle of the overlap with the next,
// so that speech the overlap heard twice is kept once. Empty segments go;
// a cue that still overlaps the next ends where it starts, or goes when
// it says the same.
func Join(pieces []Piece) []subtitles.Cue {
	var cues []subtitles.Cue
	for i, piece := range pieces {
		from, to := time.Duration(0), time.Duration(1<<62)
		if i > 0 {
			before := pieces[i-1]
			from = piece.Start + (before.Start+before.Length-piece.Start)/2
		}
		if i+1 < len(pieces) {
			next := pieces[i+1]
			to = next.Start + (piece.Start+piece.Length-next.Start)/2
		}
		for _, segment := range piece.Segments {
			text := strings.Join(strings.Fields(strings.ReplaceAll(segment.Text, "-->", "->")), " ")
			if text == "" {
				continue
			}
			start := piece.Start + max(segment.Start, 0)
			end := piece.Start + min(max(segment.End, segment.Start), piece.Length)
			if end <= start {
				end = start + time.Second
			}
			if middle := start + (end-start)/2; middle < from || middle >= to {
				continue
			}
			cues = append(cues, subtitles.Cue{Start: start, End: end, Lines: wrap(text)})
		}
	}
	slices.SortStableFunc(cues, func(a, b subtitles.Cue) int { return cmp.Compare(a.Start, b.Start) })
	kept := cues[:0]
	for _, cue := range cues {
		if n := len(kept); n > 0 && cue.Start < kept[n-1].End {
			last := &kept[n-1]
			if slices.Equal(last.Lines, cue.Lines) {
				last.End = max(last.End, cue.End)
				continue
			}
			if cue.Start <= last.Start {
				continue
			}
			last.End = cue.Start
		}
		kept = append(kept, cue)
	}
	return kept
}

// wrap cuts text into lines of about lineLength, between words.
func wrap(text string) []string {
	var lines []string
	for len(text) > lineLength {
		cut := strings.LastIndexByte(text[:lineLength+1], ' ')
		if cut <= 0 {
			cut = strings.IndexByte(text, ' ')
			if cut < 0 {
				break
			}
		}
		lines = append(lines, text[:cut])
		text = text[cut+1:]
	}
	return append(lines, text)
}
