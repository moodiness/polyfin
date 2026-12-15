package hls

import (
	"errors"
	"io"
	"log/slog"
	"testing"
)

// A track converted for a player takes one of the places of the audio
// conversions: past the user's share, their next is refused with ErrBusy
// before FFmpeg starts, while another user's, and the server's own, go
// on; past the server's, every user's is refused. A place given back is
// free again.
func TestTrackConversionsAreBoundedForEachUserAndTheServer(t *testing.T) {
	t.Parallel()
	m, err := NewManager("ffmpeg-not-installed", t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	convert := func(user string) error {
		return m.Convert(t.Context(), user, Audio{Input: "http://127.0.0.1:1/a.flac", Encoder: "aac"}, "adts", 0, io.Discard)
	}
	server, each := audioConversionsAtOnce()
	for range each {
		if !m.audioPool.take("alex") {
			t.Fatal("a place of the user's share refused")
		}
	}
	if err := convert("alex"); !errors.Is(err, ErrBusy) {
		t.Errorf("a conversion past the user's share: %v", err)
	}
	for _, user := range []string{"sam", ""} {
		if err := convert(user); err == nil || errors.Is(err, ErrBusy) {
			t.Errorf("a conversion of %q while the user's share is taken: %v", user, err)
		}
	}
	for i := range server - each {
		if !m.audioPool.take(string(rune('a' + i%26))) {
			t.Fatalf("place %d of the server's refused", each+i+1)
		}
	}
	if err := convert("sam"); !errors.Is(err, ErrBusy) {
		t.Errorf("a conversion past the server's: %v", err)
	}
	m.audioPool.give("alex")
	if !m.audioPool.take("sam") {
		t.Error("a place given back is not free")
	}
}
