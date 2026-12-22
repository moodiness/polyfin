package playback

import (
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
)

func TestLearnReferencesKeepsTheOriginalAnalysis(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	path, runs := fakeProbe(t, `{"streams":[{"codec_name":"h264","extradata":"\n00000000: 0142 c01f ffe1 0018 6742 c01f db01 4011  .B......gB....@.\n00000010: 6c04 4000 0003 0040 0000 0300 83c6 0cb8  l.@....@........\n00000020: 0100 0468 ca83 f2                        ...h...\n"}]}`, false)
	s := newService(t, &fileSource{data: make([]byte, 1000)}, path, nil)
	v := library.Version{ID: accounts.ID{1}, URL: "https://93.184.216.34/movie.mp4"}
	a := media.Analysis{Remote: true, Format: "mp4", Duration: time.Hour, Streams: []media.Stream{
		{Index: 0, Type: "audio", Codec: "aac"}, {Index: 1, Type: "video", Codec: "h264"},
	}}
	s.keepAnalysis(ctx, v, a, time.Now())
	limited := v
	limited.HoldsConnection = true
	if _, ok := s.LearnReferences(ctx, limited, a); ok || runs() != 0 {
		t.Fatal("opened a limited source")
	}
	for range 2 {
		learned, ok := s.LearnReferences(ctx, v, a)
		if !ok || learned.Streams[1].RefFrames != 2 || a.Streams[1].RefFrames != 0 || runs() != 1 {
			t.Fatalf("learned %v, original %v, %d runs", learned, a, runs())
		}
	}
	s.analyses.Delete(v.ID)
	if got, ok := s.Analyzed(ctx, v.ID); !ok || got.Streams[1].RefFrames != 2 || got.Streams[0].RefFrames != 0 || got.Duration != a.Duration {
		t.Fatalf("stored: %v", got)
	}
}

func TestUnreadableReferenceHeaderIsNotProbedRepeatedly(t *testing.T) {
	t.Parallel()
	path, runs := fakeProbe(t, `{"streams":[]}`, false)
	s := newService(t, &fileSource{data: make([]byte, 1000)}, path, nil)
	v := library.Version{ID: accounts.ID{1}, URL: "https://93.184.216.34/movie.mp4"}
	a := media.Analysis{Remote: true, Format: "mp4", Streams: []media.Stream{{Type: "video", Codec: "h264"}}}
	for range 2 {
		if _, ok := s.LearnReferences(t.Context(), v, a); ok || s.Failed(v.ID) || runs() != 1 {
			t.Fatalf("unreadable header, %d runs", runs())
		}
	}
}
