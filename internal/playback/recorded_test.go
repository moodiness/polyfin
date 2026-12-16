package playback

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/hls"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
)

// What a recording's file was recorded from stays known while the file
// holds what the stream wrote, and is forgotten once a stream that
// started on it ended having written nothing, which leaves it to the
// next, and once the recording's parts were joined.
func TestWhatARecordingCopiesIsKnownWhileItsFileIs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// No FFmpeg: a closed manager starts no recording, and joins nothing.
	segments, err := hls.NewManager(filepath.Join(dir, "no-ffmpeg"), t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	segments.Close()
	s := &Service{segments: segments}
	tall := media.Analysis{Bitrate: 8_000_000, Streams: []media.Stream{{Type: "video", Width: 1920, Height: 1080}}}
	empty, written, missing := filepath.Join(dir, "a.part0.ts"), filepath.Join(dir, "a.part1.ts"), filepath.Join(dir, "a.part2.ts")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(written, []byte{0x47}, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{empty, written, missing} {
		s.recorded.Store(path, tall)
		_ = s.Record(t.Context(), accounts.ID{9}, library.Version{ID: accounts.ID{1}}, "a", path)
	}
	for _, path := range []string{empty, missing} {
		if _, known := s.Recorded(path); known {
			t.Errorf("%s, left empty, is still known", filepath.Base(path))
		}
	}
	if analysis, known := s.Recorded(written); !known || analysis.Bitrate != tall.Bitrate || len(analysis.Streams) != 1 || analysis.Streams[0].Height != 1080 {
		t.Errorf("the part written: %+v %v", analysis, known)
	}
	_ = s.FinishRecording(t.Context(), []string{written}, filepath.Join(dir, "a.mkv"))
	if _, known := s.Recorded(written); known {
		t.Error("a part joined is still known")
	}
}
