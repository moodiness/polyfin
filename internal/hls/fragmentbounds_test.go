package hls

import (
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// FFmpeg cuts the fMP4 of copied video whose keyframes are far apart into
// fragments of fragmentDuration at most, so that neither it nor Polyfin
// holds the video from one keyframe to the next whole; every fragment is
// given back to the memory of the encodings once filed.
func TestCopiedVideoFragmentsLastAtMostTheirDuration(t *testing.T) {
	t.Parallel()
	ffmpeg, _ := tools(t)
	path := filepath.Join(t.TempDir(), "source.mkv")
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=160x90:rate=24", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", "30", "-c:v", "libx264", "-preset", "veryfast", "-g", "1000", "-sc_threshold", "0", "-c:a", "aac", "-b:a", "96k",
		path).CombinedOutput(); err != nil {
		t.Fatalf("make the source: %v: %s", err, out)
	}
	args := append([]string{"-hide_banner", "-loglevel", "error", "-i", path, "-map", "0:v", "-map", "0:a", "-c", "copy",
		"-use_editlist", "0", "-output_ts_offset", strconv.Itoa(int(timestampOffset.Seconds()))}, fragmentArgs("+frag_discont")...)
	cmd := exec.Command(ffmpeg, args...)
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	memory := &room{limit: func() int64 { return 64 << 20 }}
	var fragments []piece
	err = splitMP4(output, func(p piece) error {
		if !p.init {
			fragments = append(fragments, p)
		}
		return nil
	}, memory)
	_, _ = io.Copy(io.Discard, output)
	if waitErr := cmd.Wait(); err != nil || waitErr != nil {
		t.Fatalf("split: %v, FFmpeg: %v", err, waitErr)
	}
	if len(fragments) < 4 {
		t.Fatalf("30 seconds of video with one keyframe make %d fragments", len(fragments))
	}
	for i, p := range fragments[:len(fragments)-1] {
		if next := fragments[i+1].at; next-p.at > fragmentDuration+time.Second {
			t.Errorf("fragment %d lasts from %v to %v", i, p.at, next)
		}
	}
	if !fragments[0].keyframe || fragments[1].keyframe {
		t.Errorf("the fragments after the keyframe are told as starting on one: %t, %t", fragments[0].keyframe, fragments[1].keyframe)
	}
	if memory.used != 0 {
		t.Errorf("memory still taken once FFmpeg's output ended: %d", memory.used)
	}
}

// The encodings of files copying their video are bounded on the server
// and for each user: past a user's share, their next is refused while
// another user's starts; past the server's, every user's is.
func TestEncodingsCopyingVideoAreBounded(t *testing.T) {
	t.Parallel()
	m, err := NewManager("ffmpeg-not-installed", t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	server, user := copiesAtOnce()
	m.mu.Lock()
	defer m.mu.Unlock()
	// The encodings stand in for running ones: none is to be stopped.
	defer clear(m.encodings)
	for i := range user {
		m.encodings[Key{User: "alex", Version: strconv.Itoa(i)}] = &encoding{}
	}
	if m.admitsFile(Key{User: "alex", Version: "next"}) {
		t.Error("a copy past the user's share")
	}
	if !m.admitsFile(Key{User: "sam", Version: "next"}) || !m.admitsFile(Key{User: "alex", Version: "next", Converts: true}) {
		t.Error("another user's copy, or the user's conversion, refused")
	}
	for i := range server - user {
		m.encodings[Key{User: "user" + strconv.Itoa(i), Version: "v"}] = &encoding{}
	}
	if m.admitsFile(Key{User: "sam", Version: "next"}) {
		t.Error("a copy past the server's")
	}
}
