package lyrics

import (
	"cmp"
	"iter"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// maxLines bounds the lines lyrics are read into, synced or plain. A
	// long song has a few hundred: at a line every two seconds, maxLines
	// are sung for nearly three hours.
	maxLines = 5000
	// maxLineTags bounds the time tags read of one line, the times it is
	// sung. A chorus has a few, and a line repeated all along a track
	// many: one sung every three seconds for ten minutes has 200.
	maxLineTags = 200
	// maxText bounds the text the lines hold in all, in bytes: that of
	// the largest lyrics file taken. A line holds its text once for each
	// of its time tags, so that without it the lines of a file could
	// hold many times the file.
	maxText = MaxUpload
)

var (
	// wordTag matches the time tags of words in enhanced LRC, which line
	// by line lyrics leave out.
	wordTag    = regexp.MustCompile(`<\d{1,4}:\d{1,2}(?:[.:]\d{1,3})?>`)
	lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")
)

// Parse reads a track's own lyrics, those of a lyrics file or tag beside
// it: synced when they hold a timed line (LRC), else plain. Lyrics without
// a line of text are none. They are read within maxLines and maxText,
// as all lyrics are: what a text holds past them is left out.
func Parse(text string) (Lyrics, bool) {
	if lines := parseLRC(text); len(lines) > 0 {
		return Lyrics{Synced: true, Lines: lines}, true
	}
	lines := plainLines(text)
	return Lyrics{Lines: lines}, len(lines) > 0
}

// A lookup only needs the first time tag to prefer synced lyrics. The
// text in one LRCLIB answer is already bounded by maxText.
func hasTimedLine(text string) bool {
	for raw := range splitLines(text) {
		if _, n := timeTag(strings.TrimSpace(raw)); n != 0 {
			return true
		}
	}
	return false
}

// parseLRC reads LRC lyrics into lines, sorted by their start, as Jellyfin
// reads a track's LRC file: each time tag of a line starts a line of its
// text, trimmed, empty ones included (they mark pauses). Lines without a
// time tag, such as the [ar:] or [ti:] tags of the file's description, are
// left out. A line starts maxLineTags lines at most, at the first of its
// time tags, and reading stops at the line that would pass maxLines or
// maxText: the lyrics read until then stay synced.
func parseLRC(text string) []Line {
	if !strings.Contains(text, "[") {
		return nil
	}
	var lines []Line
	var starts [maxLineTags]time.Duration
	held := 0
read:
	for raw := range splitLines(text) {
		rest := strings.TrimSpace(raw)
		count := 0
		for {
			start, n := timeTag(rest)
			if n == 0 {
				break
			}
			// Consume even the excess tags so they never become words.
			if count < len(starts) {
				starts[count] = start
				count++
			}
			rest = rest[n:]
		}
		if count == 0 {
			continue
		}
		if strings.Contains(rest, "<") {
			rest = wordTag.ReplaceAllString(rest, "")
		}
		words := strings.TrimSpace(rest)
		for _, start := range starts[:count] {
			if !fits(lines, held, words) {
				break read
			}
			held += len(words)
			lines = append(lines, Line{Text: words, Start: start})
		}
	}
	slices.SortStableFunc(lines, func(a, b Line) int { return cmp.Compare(a.Start, b.Start) })
	return lines
}

// timeTag reads one leading [mm:ss], [mm:ss.xx] or [mm:ss.xxx] tag.
// The second separator may also be a colon. A zero width leaves the
// input untouched, including a malformed tag after a valid one.
func timeTag(s string) (time.Duration, int) {
	if len(s) < len("[0:0]") || s[0] != '[' {
		return 0, 0
	}
	i := 1
	number := func(width int) (time.Duration, int) {
		start := i
		var value time.Duration
		for i < len(s) && i-start < width && s[i] >= '0' && s[i] <= '9' {
			value = value*10 + time.Duration(s[i]-'0')
			i++
		}
		return value, i - start
	}
	minutes, n := number(4)
	if n == 0 || i == len(s) || s[i] != ':' {
		return 0, 0
	}
	i++
	seconds, n := number(2)
	if n == 0 || i == len(s) {
		return 0, 0
	}
	at := minutes*time.Minute + seconds*time.Second
	if s[i] == '.' || s[i] == ':' {
		i++
		fraction, digits := number(3)
		if digits == 0 {
			return 0, 0
		}
		for range 3 - digits {
			fraction *= 10
		}
		at += fraction * time.Millisecond
	}
	if i == len(s) || s[i] != ']' {
		return 0, 0
	}
	return at, i + 1
}

// plainLines reads plain lyrics into lines, as Jellyfin reads a text
// file of lyrics: each line trimmed, empty ones between verses kept.
// Reading stops at the line that would pass maxLines or maxText.
func plainLines(text string) []Line {
	var lines []Line
	held := 0
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if text == "" {
		return nil
	}
	for raw := range splitLines(text) {
		words := strings.TrimSpace(raw)
		if !fits(lines, held, words) {
			break
		}
		held += len(words)
		lines = append(lines, Line{Text: words})
	}
	return lines
}

// fits reports whether lines, holding held bytes of text, may hold one
// more line of words within maxLines and maxText.
func fits(lines []Line, held int, words string) bool {
	return len(lines) < maxLines && held+len(words) <= maxText
}

// splitLines splits text at its line breaks, of any system, one line
// after the other, so that a reader that stops early splits no more.
func splitLines(text string) iter.Seq[string] {
	text = strings.TrimPrefix(text, "\ufeff")
	if strings.Contains(text, "\r") {
		text = lineBreaks.Replace(text)
	}
	return strings.SplitSeq(text, "\n")
}
