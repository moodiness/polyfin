// Package subtitles reads text subtitles in the SubRip (SRT), WebVTT and
// (Advanced) SubStation Alpha formats addons serve and files embed, and
// writes them in the formats Jellyfin apps ask for: SubRip, WebVTT,
// Advanced SubStation Alpha and jellyfin-web's JSON.
package subtitles

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrUnsupported reports a file that is neither SubRip, WebVTT nor an
// ASS/SSA script.
var ErrUnsupported = errors.New("unsupported subtitle format")

// MaxCues bounds the cues read from a file: the cues of a SubRip or
// WebVTT file, the Dialogue lines of a script, the blocks of a Matroska
// track. A movie's dialogue is a few thousand cues, and heavy ASS
// typesetting tens of thousands of lines: the bound leaves several times
// that.
const MaxCues = 200_000

// ErrTooManyCues reports a file that holds more than MaxCues cues.
var ErrTooManyCues = errors.New("too many subtitle cues")

// Cue is a text shown between two instants.
type Cue struct {
	Start, End time.Duration
	// Lines hold the text, with the inline tags both formats share (<i>,
	// <b>, <u>) kept as they are.
	Lines []string
}

// Parse reads a SubRip or WebVTT file, or the text an ASS or SSA script
// shows (see Script.Cues). Text that is not valid UTF-8 is read as
// Windows-1252, the usual encoding of subtitles that are not UTF-8. A
// file that holds more than MaxCues cues is refused with ErrTooManyCues.
func Parse(data []byte) ([]Cue, error) {
	text := DecodeText(data)
	if isScript(text) {
		script, _, err := parseScript(text)
		if err != nil {
			return nil, err
		}
		return script.Cues(), nil
	}
	// Estimate a film's cue count without reserving the full limit for a
	// malformed file made up of blank lines.
	cues := make([]Cue, 0, min(4096, strings.Count(text, "\n\n")+1))
	for block := range strings.SplitSeq(text, "\n\n") {
		if cue, ok := parseBlock(strings.Split(strings.Trim(block, "\n"), "\n")); ok {
			if len(cues) == MaxCues {
				return nil, ErrTooManyCues
			}
			cues = append(cues, cue)
		}
	}
	if len(cues) == 0 && !strings.HasPrefix(strings.TrimSpace(text), "WEBVTT") {
		return nil, ErrUnsupported
	}
	if len(cues) == 0 {
		return nil, nil
	}
	return cues, nil
}

// Scan reads the cues of a WebVTT or SubRip stream as they come, such as
// FFmpeg's output while it extracts a track, until the stream ends.
func Scan(r io.Reader, cue func(Cue)) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 4096), 1<<20)
	var block []string
	flush := func() {
		if parsed, ok := parseBlock(block); ok {
			cue(parsed)
			block = nil // The callback owns these lines now.
		}
		block = block[:0]
	}
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			flush()
			continue
		}
		block = append(block, line)
	}
	flush()
	return scanner.Err()
}

// parseBlock reads a cue from the lines of a block. Blocks without timing
// are headers, notes, styles or indexes on their own; a cue identifier may
// precede the timing.
func parseBlock(lines []string) (Cue, bool) {
	timing := -1
	for i, line := range lines {
		if strings.Contains(line, "-->") {
			timing = i
			break
		}
	}
	if timing < 0 || timing > 1 {
		return Cue{}, false
	}
	start, end, ok := parseTiming(lines[timing])
	if !ok {
		return Cue{}, false
	}
	text := lines[:0]
	for _, line := range lines[timing+1:] {
		if line = strings.TrimRight(line, " \t"); line != "" {
			text = append(text, line)
		}
	}
	clear(lines[len(text):])
	return Cue{Start: start, End: end, Lines: text}, len(text) > 0
}

// parseTiming reads "start --> end", with SubRip commas or WebVTT dots
// before milliseconds, optional hours, and WebVTT cue settings after.
func parseTiming(line string) (time.Duration, time.Duration, bool) {
	left, right, _ := strings.Cut(line, "-->")
	start, ok := parseTimestamp(strings.TrimSpace(left))
	if ok {
		for field := range strings.FieldsSeq(right) {
			end, valid := parseTimestamp(field)
			return start, end, valid && end >= start
		}
	}
	return 0, 0, false
}

func parseTimestamp(value string) (time.Duration, bool) {
	clock, fraction := value, ""
	if i := strings.IndexAny(value, ".,"); i >= 0 {
		clock, fraction = value[:i], value[i+1:]
	}
	var total time.Duration
	parts := 0
	const maxDuration = time.Duration(1<<63 - 1)
	for part := range strings.SplitSeq(clock, ":") {
		parts++
		n, err := strconv.Atoi(part)
		if parts > 3 || err != nil || n < 0 || time.Duration(n) > maxDuration/time.Second-total*60 {
			return 0, false
		}
		total = total*60 + time.Duration(n)
	}
	if parts < 2 {
		return 0, false
	}
	total *= time.Second
	if fraction != "" {
		// Milliseconds, whatever the number of digits given.
		fraction = (fraction + "000")[:3]
		ms, err := strconv.Atoi(fraction)
		if err != nil || time.Duration(ms) > (maxDuration-total)/time.Millisecond {
			return 0, false
		}
		total += time.Duration(ms) * time.Millisecond
	}
	return total, true
}

// WebVTT writes cues as a WebVTT file, with header lines after the
// signature.
func WebVTT(cues []Cue, headers ...string) []byte {
	out := make([]byte, 0, cueSize(cues, 31)+len("WEBVTT\n"))
	out = append(out, "WEBVTT\n"...)
	for _, header := range headers {
		out = append(out, header...)
		out = append(out, '\n')
	}
	for _, cue := range cues {
		out = appendCue(append(out, '\n'), cue, '.')
	}
	return out
}

// cueSize estimates the output from the timing and text of each cue.
func cueSize(cues []Cue, overhead int) int {
	size := len(cues) * overhead
	for _, cue := range cues {
		for _, line := range cue.Lines {
			size += len(line) + 1
		}
	}
	return size
}

func appendCue(out []byte, cue Cue, separator byte) []byte {
	out = appendTime(out, cue.Start, separator)
	out = append(out, " --> "...)
	out = appendTime(out, cue.End, separator)
	out = append(out, '\n')
	for _, line := range cue.Lines {
		out = append(out, line...)
		out = append(out, '\n')
	}
	return out
}

// ASS uses centiseconds and an unpadded hour. WebVTT and SubRip use
// milliseconds with a dot or comma and at least two hour digits.
const assClock byte = 0

func appendTime(out []byte, d time.Duration, separator byte) []byte {
	ms := d.Milliseconds()
	if ms < 0 {
		if separator == assClock {
			cs := ms / 10
			return fmt.Appendf(out, "%d:%02d:%02d.%02d", cs/360_000, cs/6000%60, cs/100%60, cs%100)
		}
		return fmt.Appendf(out, "%02d:%02d:%02d%c%03d", ms/3_600_000, ms/60_000%60, ms/1000%60, separator, ms%1000)
	}
	hours, minutes, seconds := ms/3_600_000, ms/60_000%60, ms/1000%60
	if separator != assClock && hours < 10 {
		out = append(out, '0')
	}
	out = strconv.AppendInt(out, hours, 10)
	out = append(out, ':', '0'+byte(minutes/10), '0'+byte(minutes%10), ':', '0'+byte(seconds/10), '0'+byte(seconds%10))
	if separator == assClock {
		return append(out, '.', '0'+byte(ms/100%10), '0'+byte(ms/10%10))
	}
	return append(out, separator, '0'+byte(ms/100%10), '0'+byte(ms/10%10), '0'+byte(ms%10))
}

// From keeps the cues that end after start, shifted so that start becomes
// zero, as players ask when they start playback later in a video.
func From(cues []Cue, start time.Duration) []Cue {
	if start <= 0 {
		return cues
	}
	result := make([]Cue, 0, len(cues))
	for _, cue := range cues {
		if cue.End <= start {
			continue
		}
		cue.Start, cue.End = max(cue.Start-start, 0), cue.End-start
		result = append(result, cue)
	}
	return result
}

// TrackEvents writes cues as the JSON jellyfin-web draws subtitles from:
// times in ticks of 100 ns, text with its inline tags.
func TrackEvents(cues []Cue) []byte {
	type event struct {
		Id                 string
		Text               string
		StartPositionTicks int64
		EndPositionTicks   int64
	}
	events := make([]event, len(cues))
	for i, cue := range cues {
		events[i] = event{Id: strconv.Itoa(i + 1), Text: strings.Join(cue.Lines, "\n"),
			StartPositionTicks: int64(cue.Start / 100), EndPositionTicks: int64(cue.End / 100)}
	}
	data, _ := json.Marshal(struct{ TrackEvents []event }{events})
	return data
}

// assHeader is a minimal Advanced SubStation Alpha script with one default
// style.
const assHeader = `[Script Info]
ScriptType: v4.00+
ScaledBorderAndShadow: Yes

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Default,Arial,20,&H00FFFFFF,&H0000FFFF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,1,1,2,10,10,10,1

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
`

// assTags turns the inline tags SubRip and WebVTT share into override tags.
var assTags = strings.NewReplacer("<i>", `{\i1}`, "</i>", `{\i0}`, "<b>", `{\b1}`, "</b>", `{\b0}`, "<u>", `{\u1}`, "</u>", `{\u0}`)

// ASS writes cues as an Advanced SubStation Alpha script.
func ASS(cues []Cue) []byte {
	var out bytes.Buffer
	out.Grow(len(assHeader) + cueSize(cues, 60))
	out.WriteString(assHeader)
	for _, cue := range cues {
		out.WriteString("Dialogue: 0,")
		out.Write(appendTime(out.AvailableBuffer(), cue.Start, assClock))
		out.WriteByte(',')
		out.Write(appendTime(out.AvailableBuffer(), cue.End, assClock))
		out.WriteString(",Default,,0,0,0,,")
		for i, line := range cue.Lines {
			if i != 0 {
				out.WriteString("\\N")
			}
			if strings.Contains(line, "<") {
				assTags.WriteString(&out, line)
			} else {
				out.WriteString(line)
			}
		}
		out.WriteByte('\n')
	}
	return out.Bytes()
}

// SubRip writes cues as a SubRip file.
func SubRip(cues []Cue) []byte {
	var out []byte
	if len(cues) != 0 {
		out = make([]byte, 0, cueSize(cues, 38))
	}
	for i, cue := range cues {
		if i > 0 {
			out = append(out, '\n')
		}
		out = strconv.AppendInt(out, int64(i+1), 10)
		out = appendCue(append(out, '\n'), cue, ',')
	}
	return out
}

// windows1252 maps the bytes 0x80 to 0x9F, where Windows-1252 differs from
// Latin-1; zero marks bytes it leaves undefined.
var windows1252 = [32]rune{
	'€', 0, '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', 0, 'Ž', 0,
	0, '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', 0, 'ž', 'Ÿ',
}

func fromWindows1252(data []byte) []byte {
	out := make([]byte, 0, len(data)+len(data)/8)
	for _, b := range data {
		r := rune(b)
		if b >= 0x80 && b < 0xa0 {
			if r = windows1252[b-0x80]; r == 0 {
				r = utf8.RuneError
			}
		}
		out = utf8.AppendRune(out, r)
	}
	return out
}
