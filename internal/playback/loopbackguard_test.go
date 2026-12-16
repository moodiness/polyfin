package playback

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
)

// credentialed is request with the credential of the loopback interface it
// is sent to, as FFmpeg and ffprobe send it (see media.Guard).
func credentialed(request *http.Request) *http.Request {
	if proxy := media.Proxy(request.URL.String()); proxy != nil {
		password, _ := proxy.User.Password()
		request.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(proxy.User.Username()+":"+password)))
	}
	return request
}

// The loopback interface relays a source or a live channel to the requests
// that carry its credential alone: ffprobe and FFmpeg have it in their
// environment, but neither another user of the host, who may read the
// addresses on their command lines, nor Polyfin's own client, to which a
// .strm file may name one. ffprobe, given it, analyzes the source.
func TestTheLoopbackInterfaceRelaysToItsCredentialAlone(t *testing.T) {
	t.Parallel()
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	movie := filepath.Join(t.TempDir(), "movie.mkv")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=10:duration=1", "-c:v", "mpeg4",
		movie).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	data, err := os.ReadFile(movie)
	if err != nil {
		t.Fatal(err)
	}
	s := newService(t, &fileSource{data: data}, filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), nil)
	version := library.Version{ID: accounts.ID{0xA2, 1}, Name: "Movie.2026.1080p.mkv", URL: "https://cdn.example/movie.mkv", Size: int64(len(data))}
	src := s.open(version)
	defer src.Release()
	target, release := s.loopback.register(version, src)
	defer release()
	live := s.loopback.registerLiveFor(library.Version{ID: accounts.ID{0xA2, 2}, URL: "https://tv.example/live/master.m3u8"}, accounts.ID{9})
	defer live.release()
	get := func(address string, credential bool) (int, []byte, string) {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
		if err != nil {
			t.Fatal(err)
		}
		if credential {
			request = credentialed(request)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return response.StatusCode, body, response.Header.Get("Proxy-Authenticate")
	}
	for _, address := range []string{target, live.target} {
		if status, _, challenge := get(address, false); status != http.StatusProxyAuthRequired || challenge == "" {
			t.Errorf("%s without the credential: HTTP %d, challenge %q", address, status, challenge)
		}
	}
	if status, body, _ := get(target, true); status != http.StatusOK || !bytes.Equal(body, data) {
		t.Errorf("the source with the credential: HTTP %d, %d bytes", status, len(body))
	}
	analysis, err := s.Analyze(t.Context(), version)
	if err != nil || !slices.ContainsFunc(analysis.Streams, func(stream media.Stream) bool { return stream.Type == "video" }) {
		t.Errorf("ffprobe through the loopback interface: %+v, %v", analysis.Streams, err)
	}
}
