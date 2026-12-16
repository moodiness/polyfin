package localfiles

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/moodiness/polyfin/internal/media"
)

// probeClient asks the guarded server of address as FFmpeg does once the
// server asks for its credential: through the server, its proxy, with it.
func probeClient(t *testing.T, address string) *http.Client {
	t.Helper()
	proxy := media.Proxy(address)
	if proxy == nil {
		t.Fatalf("%s is not on a guarded server", address)
	}
	transport := &http.Transport{Proxy: http.ProxyURL(proxy)}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

// The loopback server a scan reads a share's files through serves them
// to the commands it runs alone: what their command lines hold, a file's
// address among them, reads nothing for another process of the host,
// which the credential of their environment is not among.
func TestAShareFileIsServedToItsProbersAlone(t *testing.T) {
	t.Parallel()
	body := []byte("the bytes of a song")
	var mu sync.Mutex
	var opened []string
	list := listing{files: map[string]found{"Band/01 Song.flac": {size: int64(len(body))}},
		open: func(_ context.Context, rel string) (io.ReadCloser, error) {
			mu.Lock()
			opened = append(opened, rel)
			mu.Unlock()
			return readSeekNopCloser{bytes.NewReader(body)}, nil
		}}
	target, stop, err := probeServer(list, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	defer func() {
		if !stopped {
			stop()
		}
	}()
	address := target("Band/01 Song.flac")
	proxy := media.Proxy(address)
	if proxy == nil {
		t.Fatal("the server of a share's files is not guarded")
	}
	credential, _ := proxy.User.Password()
	if command := strings.Join(append(media.Opens(address, media.File), address), " "); credential == "" || strings.Contains(command, credential) {
		t.Errorf("the command line %q holds the credential", command)
	}
	if environ := media.Environ(address); !strings.Contains(strings.Join(environ, "\n"), "http_proxy="+proxy.String()) {
		t.Errorf("the environment of ffprobe names no proxy with the credential")
	}

	wrong := *proxy
	wrong.User = url.UserPassword(proxy.User.Username(), strings.Repeat("0", len(credential)))
	for _, tc := range []struct {
		name  string
		proxy *url.URL
	}{{"asked directly", nil}, {"asked through the server", &url.URL{Scheme: "http", Host: proxy.Host}}, {"with another credential", &wrong}} {
		transport := &http.Transport{Proxy: http.ProxyURL(tc.proxy)}
		response, err := (&http.Client{Transport: transport}).Get(address)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		response.Body.Close()
		transport.CloseIdleConnections()
		if response.StatusCode != http.StatusProxyAuthRequired || !strings.HasPrefix(response.Header.Get("Proxy-Authenticate"), "Basic ") {
			t.Errorf("%s: %d %q, want 407 and a Basic challenge", tc.name, response.StatusCode, response.Header.Get("Proxy-Authenticate"))
		}
	}
	mu.Lock()
	if len(opened) > 0 {
		t.Fatalf("the share was read for a request without the credential: %q", opened)
	}
	mu.Unlock()

	response, err := probeClient(t, address).Get(address)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || !bytes.Equal(got, body) {
		t.Fatalf("with the credential: %d %q, %v; want the file", response.StatusCode, got, err)
	}
	stop()
	stopped = true
	if media.Proxy(address) != nil || media.Environ(address) != nil {
		t.Error("the credential of a stopped server is kept")
	}
}

// ffprobe and FFmpeg read the tags and the cover of a share's file
// through its guarded server with the environment they are given, the
// index an MP4 file keeps at its end too, which they seek to. With their
// command line alone, they read nothing.
func TestFFmpegReadsAShareFileThroughItsGuardedServer(t *testing.T) {
	t.Parallel()
	ffmpeg, ffprobe := musicTools(t)
	dir := t.TempDir()
	art := filepath.Join(dir, "art.png")
	image(t, ffmpeg, art, "red")
	files := map[string][]byte{}
	for rel, cover := range map[string]string{"01 Song.mp3": art, "02 Song.m4a": ""} {
		path := filepath.Join(dir, rel)
		tone(t, ffmpeg, path, map[string]string{"title": "Song " + rel[:2]}, cover)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files[rel] = data
	}
	list := listing{files: map[string]found{}, open: func(_ context.Context, rel string) (io.ReadCloser, error) {
		data, ok := files[rel]
		if !ok {
			return nil, fs.ErrNotExist
		}
		return readSeekNopCloser{bytes.NewReader(data)}, nil
	}}
	target, stop, err := probeServer(list, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	s := &Service{ffprobe: ffprobe, ffmpeg: ffmpeg}
	for rel := range files {
		info, err := s.probeTrack(t.Context(), target(rel))
		if err != nil || info.title != "Song "+rel[:2] {
			t.Errorf("the tags of %s: %+v, %v", rel, info, err)
		}
	}
	if data, contentType, err := s.readCover(t.Context(), target("01 Song.mp3")); err != nil || contentType != "image/png" || len(data) == 0 {
		t.Errorf("the cover: %d bytes of %q, %v; want a PNG", len(data), contentType, err)
	}
	address := target("01 Song.mp3")
	cmd := exec.CommandContext(t.Context(), ffprobe, append(append([]string{"-v", "error", "-show_format"}, media.Opens(address, media.File)...),
		address)...)
	// No proxy of the server's environment is asked: the server alone.
	cmd.Env = []string{}
	if out, err := cmd.Output(); err == nil {
		t.Errorf("ffprobe read the file with its command line alone: %s", out)
	}
}
