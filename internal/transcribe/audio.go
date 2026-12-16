package transcribe

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"time"

	"github.com/moodiness/polyfin/internal/localization"
	"github.com/moodiness/polyfin/internal/media"
)

// The audio is sent in chunks of ChunkLength, each but the last lasting
// Overlap more, so that speech cut at a chunk's end is heard whole in the
// next one (see Join). A chunk of 10 minutes and 15 seconds weighs about
// 20 MB as WAV, within what hosted endpoints take.
const (
	ChunkLength = 10 * time.Minute
	Overlap     = 15 * time.Second
)

// Chunk is a stretch of a version's audio sent at once.
type Chunk struct {
	Start, Length time.Duration
}

// Chunks cuts audio of length into chunks ChunkLength apart, lasting
// ChunkLength and Overlap, the last up to its end; none starts where the
// previous one's overlap reaches the end already.
func Chunks(length time.Duration) []Chunk {
	var chunks []Chunk
	for start := time.Duration(0); start < length; start += ChunkLength {
		chunks = append(chunks, Chunk{Start: start, Length: min(ChunkLength+Overlap, length-start)})
		if start+ChunkLength+Overlap >= length {
			break
		}
	}
	return chunks
}

// AudioTrack picks the audio track of a version to transcribe for a
// language: its track in that language, the default one first, else its
// default track, else its first. It returns the track's index in the
// file, and false for a version without audio.
func AudioTrack(analysis media.Analysis, language string) (int, bool) {
	tracks := slices.DeleteFunc(slices.Clone(analysis.Streams), func(s media.Stream) bool { return s.Type != "audio" })
	if len(tracks) == 0 {
		return 0, false
	}
	slices.SortStableFunc(tracks, func(a, b media.Stream) int {
		switch {
		case a.Default == b.Default:
			return 0
		case a.Default:
			return -1
		}
		return 1
	})
	if i := slices.IndexFunc(tracks, func(s media.Stream) bool { return localization.SameLanguage(s.Language, language) }); i >= 0 {
		return tracks[i].Index, true
	}
	return tracks[0].Index, true
}

// Extract has the FFmpeg at ffmpeg decode a chunk of the audio track of
// index of input, read with FFmpeg's input options, as a mono 16-bit WAV
// file at SampleRate: shorter when the audio ends sooner.
func Extract(ctx context.Context, ffmpeg, input string, options []string, index int, chunk Chunk) ([]byte, error) {
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error"}
	if chunk.Start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(chunk.Start.Seconds(), 'f', 3, 64))
	}
	args = append(args, options...)
	args = append(args, "-i", input, "-t", strconv.FormatFloat(chunk.Length.Seconds(), 'f', 3, 64),
		"-map", "0:"+strconv.Itoa(index), "-vn", "-sn", "-dn", "-map_metadata", "-1",
		// The first sample is set at its time, and gaps are filled, so
		// that the chunk keeps the version's timeline.
		"-af", "aresample=async=1:first_pts=0",
		"-ac", "1", "-ar", strconv.Itoa(SampleRate), "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	cmd.Env = media.Environ(input)
	cmd.WaitDelay = 5 * time.Second
	// The samples follow the room left for the WAV header.
	var file, stderr bytes.Buffer
	file.Grow(wavHeader + int(chunk.Length.Seconds()*SampleRate*2) + 4096)
	file.Write(make([]byte, wavHeader))
	cmd.Stdout = &file
	cmd.Stderr = &limited{buffer: &stderr, limit: 4096}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("FFmpeg failed: %w: %s", err, bytes.TrimSpace(stderr.Bytes()))
	}
	putHeader(file.Bytes())
	return file.Bytes(), nil
}

// limited keeps the first limit bytes written to it.
type limited struct {
	buffer *bytes.Buffer
	limit  int
}

func (l *limited) Write(p []byte) (int, error) {
	if room := l.limit - l.buffer.Len(); room > 0 {
		l.buffer.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}
