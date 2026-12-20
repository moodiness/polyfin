package subtitles

import (
	"testing"
	"time"
)

func BenchmarkFilmSubtitles(b *testing.B) {
	cues := make([]Cue, 2000)
	for i := range cues {
		start := time.Duration(i)*3200*time.Millisecond + 125*time.Millisecond
		cues[i] = Cue{Start: start, End: start + 2100*time.Millisecond, Lines: []string{"Une autre scène, plus tard."}}
		if i%4 == 0 {
			cues[i].Lines = append(cues[i].Lines, "<i>On y va ?</i>")
		}
	}
	srt := SubRip(cues)
	script, err := ParseScript(ASS(cues))
	if err != nil {
		b.Fatal(err)
	}
	b.Run("ParseSubRip", func(b *testing.B) {
		for b.Loop() {
			if got, err := Parse(srt); err != nil || len(got) != len(cues) {
				b.Fatal(len(got), err)
			}
		}
	})
	for name, encode := range map[string]func() []byte{
		"WebVTT": func() []byte { return WebVTT(cues) },
		"SubRip": func() []byte { return SubRip(cues) },
		"ASS":    func() []byte { return ASS(cues) },
		"Script": script.Bytes,
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				encode()
			}
		})
	}
}
