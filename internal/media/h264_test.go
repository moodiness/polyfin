package media

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestH264ReferenceHeaders(t *testing.T) {
	t.Parallel()
	const dump = "\n00000000: 0142 c01f ffe1 0018 6742 c01f db01 4011  .B......gB....@.\n00000010: 6c04 4000 0003 0040 0000 0300 83c6 0cb8  l.@....@........\n00000020: 0100 0468 ca83 f2                        ...h...\n"
	if got := h264References(dump); got != 2 {
		t.Fatalf("AVC: %d", got)
	}
	const annex = "\n00000000: 0000 0001 6742 c01f db01 4011 6c04 4000  ....gB....@.l.@.\n00000010: 0003 0040 0000 0300 83c6 0cb8            ...@........\n"
	if got := h264References(annex); got != 2 {
		t.Fatalf("Annex B: %d", got)
	}
	for _, bad := range []string{"", "garbage", dump[:64], strings.Replace(dump, "0018", "fffe", 1), strings.Replace(dump, "6742", "6842", 1), strings.Replace(dump, "00000010", "00000011", 1), strings.Repeat("x", 257<<10)} {
		if n := h264References(bad); n != 0 {
			t.Errorf("count %d on a malformed header", n)
		}
	}
}

func TestH264ReferenceProbe(t *testing.T) {
	t.Parallel()
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	dir := t.TempDir()
	server := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer server.Close()
	p := Prober{Path: filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), Timeout: 10 * time.Second}
	for _, tc := range []struct {
		name string
		refs int
	}{{"two.mp4", 2}, {"five.mkv", 5}} {
		cmd := exec.Command(ffmpeg, "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=size=320x240:rate=5", "-t", "2", "-c:v", "libx264", "-threads", "1", "-preset", "ultrafast", "-refs", fmt.Sprint(tc.refs), filepath.Join(dir, tc.name))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if got := p.H264References(t.Context(), Input{Path: server.URL + "/" + tc.name}, 0); got != tc.refs {
			t.Errorf("%s: got %d references, want %d", tc.name, got, tc.refs)
		}
	}
}
