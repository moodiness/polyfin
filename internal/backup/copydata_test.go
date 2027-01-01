package backup

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
)

// A binary value such as a subtitle track can span many buffers in
// pg_restore's text output. The last fragment of a row can look exactly
// like the marker on its own line.
func TestCopyDataStreamsLongRows(t *testing.T) {
	t.Parallel()
	for _, newline := range []string{"\n", "\r\n"} {
		row := strings.Repeat("x", 31) + "\\\\." + newline
		rows := row + "next" + newline
		input := strings.NewReader(rows + "\\." + newline + "SET client_encoding = 'UTF8';\n")
		s := &script{r: bufio.NewReaderSize(input, 16)}
		data := &copyData{s: s}
		var first [1]byte
		if n, err := data.Read(first[:]); n != 1 || err != nil {
			t.Fatalf("first byte: %d, %v", n, err)
		}
		if input.Size()-int64(input.Len()) >= int64(len(row)) {
			t.Error("read the entire row before returning its first byte")
		}
		rest, err := io.ReadAll(data)
		if got := string(first[:]) + string(rest); err != nil || got != rows {
			t.Fatalf("got %q, %v, want %q", got, err, rows)
		}
		if _, err := data.Read(first[:]); err != io.EOF {
			t.Fatalf("read past the end of COPY: %v", err)
		}
		if next, err := s.next(); err != nil || next.kind != scriptEncoding || next.name != "UTF8" {
			t.Fatalf("after COPY: %v, %v", next, err)
		}
	}
}

func TestCopyDataRejectsTruncatedRows(t *testing.T) {
	t.Parallel()
	for _, tail := range []string{"", "\\.", "\n", "\n\\.\r"} {
		input := strings.NewReader(strings.Repeat("x", 32) + tail)
		data := &copyData{s: &script{r: bufio.NewReaderSize(input, 16)}}
		if _, err := io.Copy(io.Discard, data); !errors.Is(err, errScript) {
			t.Errorf("truncated COPY ending in %q: %v", tail, err)
		}
	}
}
