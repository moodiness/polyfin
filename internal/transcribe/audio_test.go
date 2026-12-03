package transcribe

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/speech"
	"github.com/moodiness/polyfin/internal/testspeech"
)

// testFFmpeg is the FFmpeg POLYFIN_TEST_FFMPEG names; the tests that
// decode audio skip without it.
func testFFmpeg(t *testing.T) string {
	t.Helper()
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	return ffmpeg
}

// speakingVersion writes a version of length that speaks at the times of
// spans, as testspeech makes them, and returns its path: its audio is
// its second track.
func speakingVersion(t *testing.T, ffmpeg string, spans []speech.Span, length time.Duration) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "version.mkv")
	if err := os.WriteFile(path, testspeech.Version(t, ffmpeg, spans, length, false), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// near reports whether cues are at the times of spans, give or take what
// decoding and windows of 50 ms move them.
func near(t *testing.T, got []Segment, spans []speech.Span) {
	t.Helper()
	if len(got) != len(spans) {
		t.Fatalf("%d cues for %d stretches of speech", len(got), len(spans))
	}
	for i, span := range spans {
		if (got[i].Start-span.Start).Abs() > 150*time.Millisecond || (got[i].End-span.End).Abs() > 150*time.Millisecond {
			t.Errorf("cue %d at %s-%s, speech at %s-%s", i, got[i].Start, got[i].End, span.Start, span.End)
		}
	}
}

// FFmpeg 9.1 decodes a version of 21 minutes in three chunks, each sent
// in turn, as mono 16 kHz WAV files of 10 minutes and 15 seconds, the
// last of one minute; the segments heard in each, joined at their
// chunks' offsets, are the version's speech, each once, those the
// overlaps heard twice included.
func TestChunksOfAVersionJoinAtTheirOffsets(t *testing.T) {
	ffmpeg := testFFmpeg(t)
	t.Parallel()
	const length = 21 * time.Minute
	spans := testspeech.Bursts(5, length)
	// Speech across both ends of the first overlap and in it, and across
	// the start of the second.
	at := func(minutes, seconds float64) time.Duration {
		return time.Duration((minutes*60 + seconds) * float64(time.Second))
	}
	spans = slices.DeleteFunc(spans, func(s speech.Span) bool {
		return s.End > at(9, 54) && s.Start < at(10, 21) || s.End > at(19, 54) && s.Start < at(20, 6)
	})
	spans = append(spans, speech.Span{Start: at(9, 59), End: at(10, 1.5)}, speech.Span{Start: at(10, 6), End: at(10, 8)},
		speech.Span{Start: at(10, 14), End: at(10, 16.5)}, speech.Span{Start: at(19, 59), End: at(20, 2)})
	slices.SortFunc(spans, func(a, b speech.Span) int { return cmp.Compare(a.Start, b.Start) })
	path := speakingVersion(t, ffmpeg, spans, length)
	f := newFakeEndpoint(t, "")
	endpoint := Endpoint{URL: f.URL}
	var pieces []Piece
	for _, chunk := range Chunks(length) {
		audio, err := Extract(t.Context(), ffmpeg, path, nil, 1, chunk)
		if err != nil {
			t.Fatal(err)
		}
		segments, err := endpoint.Transcribe(t.Context(), audio, "en")
		if err != nil {
			t.Fatal(err)
		}
		pieces = append(pieces, Piece{Chunk: chunk, Segments: segments})
	}
	sent := f.sent()
	if len(sent) != 3 {
		t.Fatalf("sent %d chunks", len(sent))
	}
	for i, want := range []time.Duration{615 * time.Second, 615 * time.Second, time.Minute} {
		if (sent[i].Audio - want).Abs() > 50*time.Millisecond {
			t.Errorf("chunk %d lasts %s, want %s", i, sent[i].Audio, want)
		}
	}
	cues := Join(pieces)
	got := make([]Segment, len(cues))
	for i, cue := range cues {
		got[i] = Segment{Start: cue.Start, End: cue.End}
	}
	near(t, got, spans)
	// The overlaps heard some speech twice, which the joined cues hold
	// once.
	twice := 0
	for _, span := range spans {
		for _, start := range []time.Duration{10 * time.Minute, 20 * time.Minute} {
			if span.End > start && span.Start < start+Overlap {
				twice++
			}
		}
	}
	if twice == 0 {
		t.Error("no speech in the overlaps: the test proves nothing")
	}
}

// A version whose audio starts 1.5 s after its video is heard at the
// version's times, not at the audio's.
func TestAChunkKeepsTheVersionsTimeline(t *testing.T) {
	ffmpeg := testFFmpeg(t)
	t.Parallel()
	const length = 16 * time.Second
	spans := []speech.Span{{Start: 2 * time.Second, End: 4 * time.Second}, {Start: 9 * time.Second, End: 12 * time.Second}}
	source := speakingVersion(t, ffmpeg, spans, length)
	path := filepath.Join(t.TempDir(), "late.mkv")
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-nostdin", "-loglevel", "error", "-i", source, "-itsoffset", "1.5", "-i", source,
		"-map", "0:v", "-map", "1:a", "-c", "copy", path).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	audio, err := Extract(t.Context(), ffmpeg, path, nil, 1, Chunk{Length: length + 2*time.Second})
	if err != nil {
		t.Fatal(err)
	}
	segments, err := Endpoint{URL: newFakeEndpoint(t, "").URL}.Transcribe(t.Context(), audio, "en")
	if err != nil {
		t.Fatal(err)
	}
	late := make([]speech.Span, len(spans))
	for i, span := range spans {
		late[i] = speech.Span{Start: span.Start + 1500*time.Millisecond, End: span.End + 1500*time.Millisecond}
	}
	near(t, segments, late)
}

// The track transcribed is the language's, the default first, else the
// default track, else the first.
func TestAudioTrack(t *testing.T) {
	t.Parallel()
	analysis := media.Analysis{Streams: []media.Stream{
		{Index: 0, Type: "video"},
		{Index: 1, Type: "audio", Language: "eng"},
		{Index: 2, Type: "audio", Language: "fre"},
		{Index: 3, Type: "audio", Language: "fre", Default: true},
		{Index: 4, Type: "audio", Language: "ger"},
		{Index: 5, Type: "subtitle", Language: "spa"},
	}}
	for language, want := range map[string]int{"fre": 3, "fr": 3, "fra": 3, "ger": 4, "eng": 1, "spa": 3, "jpn": 3} {
		if got, ok := AudioTrack(analysis, language); !ok || got != want {
			t.Errorf("%s: %d, want %d", language, got, want)
		}
	}
	analysis.Streams[3].Default = false
	if got, _ := AudioTrack(analysis, "jpn"); got != 1 {
		t.Errorf("no default: %d", got)
	}
	if _, ok := AudioTrack(media.Analysis{Streams: analysis.Streams[:1]}, "eng"); ok {
		t.Error("a track for a version without audio")
	}
}
