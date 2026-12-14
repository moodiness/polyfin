package media

import (
	"encoding/base64"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrLineBreak reports a path holding a line break, which would end its
// line in FFmpeg's list of files: what follows would be read as more of
// the list's directives, such as other files to open.
var ErrLineBreak = errors.New("the path holds a line break")

// ConcatInput is the input FFmpeg plays files on the server's disk from,
// one after the other as one video, with its concat demuxer: paths, each
// playing for its duration, which places the next file and lets FFmpeg
// seek across them. Their list is the input's address, a data: URI, which
// names each file with the file protocol, so that FFmpeg reads the path
// as it is, a Windows drive's included. FFmpeg may open nothing else: the
// files, with the file protocol alone, by the demuxers of one file. A path
// holding a line break, as a symbolic link's target may, is refused
// (ErrLineBreak).
func ConcatInput(paths []string, durations []time.Duration) (Input, error) {
	var list strings.Builder
	list.WriteString("ffconcat version 1.0\n")
	for i, p := range paths {
		if strings.ContainsAny(p, "\n\r") {
			return Input{}, ErrLineBreak
		}
		// Within single quotes, FFmpeg reads every character as it is but
		// the quote, written as a quoted one between two quoted strings.
		list.WriteString("file 'file:" + strings.ReplaceAll(filepath.ToSlash(p), "'", `'\''`) + "'\n")
		micros := durations[i].Round(time.Microsecond) / time.Microsecond
		list.WriteString("duration " + strconv.FormatFloat(float64(micros)/1e6, 'f', 6, 64) + "\n")
	}
	return Input{Format: "concat", Options: []string{"-safe", "0", "-protocol_whitelist", "data,file", "-format_whitelist", "concat," + oneFile},
		Path: "data:text/plain;base64," + base64.StdEncoding.EncodeToString([]byte(list.String()))}, nil
}
