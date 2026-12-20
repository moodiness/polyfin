package commercials

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/media"
)

const (
	// A piece between two black and silent moments lasts shortestPiece to
	// longestPiece when it may be a commercial, and a break lasts
	// shortestBreak to longestBreak in all.
	shortestPiece = 5 * time.Second
	longestPiece  = 90 * time.Second
	shortestBreak = 30 * time.Second
	longestBreak  = 8 * time.Minute
	// joined is the gap below which two black and silent moments are one,
	// as a fade flickers.
	joined = time.Second
	// shortestBlack and shortestSilence are the shortest black and silent
	// stretches FFmpeg reports.
	shortestBlack   = "0.1"
	shortestSilence = "0.1"
	// silence is the level below which the audio is silent.
	silence = "-50dB"
	// readWidth is the width the video is scaled down to once decoded:
	// telling black frames needs no more.
	readWidth = 64
)

// span is a stretch of a recording, from its start.
type span struct {
	start, end time.Duration
}

// detect reads the recording at path, lasting length, with FFmpeg at the
// lowest priority, and returns the moments its first video track is black
// and its first audio track silent at once, by start.
func detect(ctx context.Context, ffmpeg, path string, length time.Duration) ([]span, error) {
	cmd := exec.CommandContext(ctx, ffmpeg, slices.Concat([]string{"-nostdin", "-hide_banner", "-nostats", "-loglevel", "info"},
		media.Opens(path, media.File), []string{"-i", path, "-map", "0:v:0", "-map", "0:a:0",
			"-vf", "scale=" + strconv.Itoa(readWidth) + ":-2:flags=neighbor,blackdetect=d=" + shortestBlack,
			"-af", "silencedetect=n=" + silence + ":d=" + shortestSilence,
			"-f", "null", "-"})...)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	media.LowerPriority(cmd.Process.Pid)
	black, silent, last := parse(stderr, length)
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, last)
	}
	return overlaps(black, silent), nil
}

// parse reads what blackdetect and silencedetect report, the black and
// the silent stretches, from FFmpeg's log; a stretch still under way at
// the end ends at length. last is the last line of the log, which tells
// a failure.
func parse(log io.Reader, length time.Duration) (black, silent []span, last string) {
	// Drain even oversized diagnostics, but never interpret their tail as
	// a separate event. FFmpeg must be able to keep writing to the pipe.
	in := bufio.NewReaderSize(log, bufio.MaxScanTokenSize)
	var diagnostic []byte
	silenceStart := time.Duration(-1)
	for {
		line, more, err := in.ReadLine()
		if err != nil {
			break
		}
		if more {
			for more {
				_, more, _ = in.ReadLine()
			}
			continue
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		diagnostic = append(diagnostic[:0], line...)
		switch {
		case bytes.Contains(line, []byte("blackdetect")):
			start, okStart := value(line, "black_start:")
			end, okEnd := value(line, "black_end:")
			start, end = max(start, 0), min(end, length)
			if okStart && okEnd && start < end {
				black = append(black, span{start, end})
			}
		case bytes.Contains(line, []byte("silencedetect")):
			if start, ok := value(line, "silence_start:"); ok {
				silenceStart = max(start, 0)
			} else if end, ok := value(line, "silence_end:"); ok && silenceStart >= 0 {
				if end = min(end, length); silenceStart < end {
					silent = append(silent, span{silenceStart, end})
				}
				silenceStart = -1
			}
		}
	}
	if silenceStart >= 0 && silenceStart < length {
		silent = append(silent, span{silenceStart, length})
	}
	return black, silent, string(diagnostic)
}

// value reads the first field after key without splitting the rest of the line.
func value(line []byte, key string) (time.Duration, bool) {
	_, after, found := bytes.Cut(line, []byte(key))
	if found {
		for field := range bytes.FieldsSeq(after) {
			return seconds(string(field))
		}
	}
	return 0, false
}

// seconds rejects invalid or unrepresentable timestamps before conversion.
func seconds(raw string) (time.Duration, bool) {
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(n) || math.Abs(n) >= float64(math.MaxInt64)/float64(time.Second) {
		return 0, false
	}
	return time.Duration(n * float64(time.Second)), true
}

// overlaps returns the stretches both black and silent, by start.
func overlaps(black, silent []span) []span {
	byStart := func(a, b span) int { return cmp.Compare(a.start, b.start) }
	slices.SortFunc(black, byStart)
	slices.SortFunc(silent, byStart)
	var both []span
	for i, j := 0, 0; i < len(black) && j < len(silent); {
		start, end := max(black[i].start, silent[j].start), min(black[i].end, silent[j].end)
		if start < end {
			both = append(both, span{start, end})
		}
		if black[i].end < silent[j].end {
			i++
		} else {
			j++
		}
	}
	return both
}

// breaks finds the commercial breaks among the black and silent moments
// of a recording, by start. The recording's start counts as one such
// moment, and moments less than joined apart as one. A break is a run of
// pieces between moments, each lasting shortestPiece to longestPiece, of
// shortestBreak to longestBreak in all, from the moment before it to the
// moment after it, those included, so that skipping it lands on the
// programme.
func breaks(moments []span) []span {
	var found []span
	// The zero value of last is the start of the recording. Keep only the
	// two bounds of the current run, merging flickers into its last one.
	var first, last span
	running := false
	closeRun := func() {
		if total := last.start - first.end; running && total >= shortestBreak && total <= longestBreak {
			found = append(found, span{first.start, last.end})
		}
		running = false
	}
	for _, m := range moments {
		gap := m.start - last.end
		switch {
		case gap < joined:
			last.end = max(last.end, m.end)
			continue
		case gap >= shortestPiece && gap <= longestPiece:
			if !running {
				first, running = last, true
			}
		default:
			closeRun()
		}
		last = m
	}
	closeRun()
	return found
}

// duration asks ffprobe how long the file at path lasts.
func duration(ctx context.Context, ffprobe, path string) (time.Duration, error) {
	cmd := exec.CommandContext(ctx, ffprobe, slices.Concat([]string{"-v", "error", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1"}, media.Opens(path, media.File), []string{path})...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	length, ok := seconds(strings.TrimSpace(string(out)))
	if !ok || length <= 0 {
		return 0, errors.New("ffprobe tells no duration")
	}
	return length, nil
}

// exists reports whether a file is at path.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
