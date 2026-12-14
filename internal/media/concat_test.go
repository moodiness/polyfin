package media

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

// The list of files FFmpeg plays one after the other names each in single
// quotes, a quote in a path written as FFmpeg reads it; a path holding a
// line break, which would end its line and have what follows read as more
// of the list, such as another file to open, is refused.
func TestConcatInputLists(t *testing.T) {
	t.Parallel()
	in, err := ConcatInput([]string{"/media/Murnau's films/part1.mkv", "/media/part2.mkv"}, []time.Duration{3 * time.Second, 2500 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	encoded, ok := strings.CutPrefix(in.Path, "data:text/plain;base64,")
	list, decodeErr := base64.StdEncoding.DecodeString(encoded)
	want := "ffconcat version 1.0\nfile 'file:/media/Murnau'\\''s films/part1.mkv'\nduration 3.000000\nfile 'file:/media/part2.mkv'\nduration 2.500000\n"
	if !ok || decodeErr != nil || string(list) != want {
		t.Errorf("list: %q %v, want %q", list, decodeErr, want)
	}
	for _, path := range []string{"/media/a\nfile 'file:b'\n#", "/media/a\rfile 'file:b'"} {
		if _, err := ConcatInput([]string{"/media/part1.mkv", path}, []time.Duration{time.Second, time.Second}); !errors.Is(err, ErrLineBreak) {
			t.Errorf("%q: %v", path, err)
		}
	}
}
