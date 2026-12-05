package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localfiles"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/userdata"
)

// stremioSetup is a plainSetup whose member may give Stremio apps links,
// with a link of theirs, its movie file and its show linked to the movie
// and the show the catalog addon lists, and an H.264 movie of its own with
// a subtitle file beside it; url serves the addon's routes beside the
// Jellyfin API, as package server does.
type stremioSetup struct {
	plainSetup
	addon  string
	member accounts.User
	link   string
	// clip is the folder's unmatched movie, clear its H.264 one, both
	// named by Polyfin's identifiers.
	clip, clear accounts.ID
}

func newStremioSetup(t *testing.T) stremioSetup {
	t.Helper()
	p := newPlainSetup(t)
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	scratch := filepath.Join(t.TempDir(), "clear.mp4")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=duration=60:size=64x48:rate=10", "-f", "lavfi",
		"-i", "sine=duration=60", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", "-movflags", "+faststart",
		scratch).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	clear, err := os.ReadFile(scratch)
	if err != nil {
		t.Fatal(err)
	}
	p.write(t, "Movies/Clear.Day.2015.mp4", clear)
	p.write(t, "Movies/Clear.Day.2015.en.srt", []byte("1\n00:00:01,000 --> 00:00:02,500\nA line beside the file\n"))
	p.scan(t)
	if err := p.folders.Link(t.Context(), p.movies, "Harbor.Lights.2.2011.1080p.mp4", "tt0000"); err != nil {
		t.Fatal(err)
	}
	if err := p.folders.Link(t.Context(), p.shows, "Harbor Show (2011)", "tt0100"); err != nil {
		t.Fatal(err)
	}
	// A stream's link is checked again at once.
	p.handler.iptvRecheck = 100 * time.Millisecond
	p.setting(t, func(settings *accounts.Settings) { settings.StremioAddon = true })
	member, err := p.store.UpdateUser(t.Context(), mustID(t, p.user), accounts.UserChanges{StremioAddon: new(true)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, link, err := p.store.CreateAppLink(t.Context(), member.ID, accounts.AppLinkStremio, "Phone")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/stremio/", p.handler.StremioAddon())
	mux.Handle("/", p.handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s := stremioSetup{plainSetup: p, addon: server.URL + "/stremio/", member: member, link: link}
	for _, movie := range p.listed(t, p.token, p.moviesLibrary, "Movie") {
		switch movie.Name {
		case "Unknown clip":
			s.clip = mustID(t, movie.Id)
		case "Clear Day":
			s.clear = mustID(t, movie.Id)
		}
	}
	if s.clip == (accounts.ID{}) || s.clear == (accounts.ID{}) {
		t.Fatalf("the folder's movies: %v", itemNames(p.listed(t, p.token, p.moviesLibrary, "Movie")))
	}
	return s
}

// getStremio gets path under the addon of link, decoding a JSON answer
// into into when set, and returns its status.
func (s stremioSetup) getStremio(t *testing.T, link, path string, into any) int {
	t.Helper()
	response, body := getIPTV(t, s.addon+link+"/"+path, nil)
	if into != nil && response.StatusCode == http.StatusOK {
		if err := json.Unmarshal(body, into); err != nil {
			t.Fatalf("%s: %v: %s", path, err, body)
		}
	}
	return response.StatusCode
}

type stremioCatalogPage struct {
	Metas []stremio.Meta `json:"metas"`
}

type stremioStreamList struct {
	Streams []stremio.Stream `json:"streams"`
}

func metaIDs(metas []stremio.Meta) []string {
	ids := make([]string, 0, len(metas))
	for _, meta := range metas {
		ids = append(ids, meta.ID)
	}
	return ids
}

// The addon's manifest names the user's libraries of local folders as
// catalogs, searched and paged, beside the addon's; their titles are
// named by IMDb's identifiers where Polyfin knows them, else by
// Polyfin's, with Polyfin's descriptions and images; a series lists its
// episodes. Streams are at Polyfin's addresses under the link, and their
// plays ask no subtitle addon.
func TestStremioAddonListsWhatPolyfinHolds(t *testing.T) {
	t.Parallel()
	s := newStremioSetup(t)
	// A stream addon lists a stream of every title, and a subtitle addon
	// subtitles: none is asked for while apps wait.
	var subtitled atomic.Int32
	streamAddon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.EscapedPath(); {
		case path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "streams", Name: "Streams", Version: "1", Types: []string{"movie", "series", "tv"},
				IDPrefixes: []string{"tt"}, Resources: []stremio.Resource{{Name: "catalog"}, {Name: "stream"}, {Name: "subtitles"}},
				Catalogs: []stremio.Catalog{{Type: "tv", ID: "live", Name: "Live"}}})
		case strings.HasPrefix(path, "/stream/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"streams": []stremio.Stream{{Name: "Elsewhere", URL: "http://elsewhere.invalid/file.mkv"}}})
		case strings.HasPrefix(path, "/subtitles/"):
			subtitled.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"subtitles": []stremio.Subtitle{}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(streamAddon.Close)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), streamAddon.URL+"/manifest.json", false); err != nil {
		t.Fatal(err)
	}
	var manifest stremio.Manifest
	if status := s.getStremio(t, s.link, "manifest.json", &manifest); status != http.StatusOK {
		t.Fatalf("the manifest: %d", status)
	}
	movies, shows := stremioCatalogPrefix+s.moviesLibrary, stremioCatalogPrefix+s.showsLibrary
	var catalogs []string
	for _, c := range manifest.Catalogs {
		catalogs = append(catalogs, c.Type+" "+c.ID)
		if (c.ID == movies || c.ID == shows) && (!slices.ContainsFunc(c.Extra, func(e stremio.Extra) bool { return e.Name == "skip" }) ||
			!slices.ContainsFunc(c.Extra, func(e stremio.Extra) bool { return e.Name == "search" })) {
			t.Errorf("a folder's catalog neither paged nor searched: %+v", c)
		}
	}
	if !slices.Contains(catalogs, "movie "+movies) || !slices.Contains(catalogs, "series "+shows) {
		t.Errorf("the catalogs: %v", catalogs)
	}
	if !slices.Equal(manifest.IDPrefixes, []string{"tt", stremioPrefix}) || !manifest.HasResource("stream") || !manifest.HasResource("meta") {
		t.Errorf("the manifest: %+v", manifest)
	}
	// The addon shows Polyfin's logo, at the address the app asked.
	if want := strings.TrimSuffix(s.addon, "/stremio/") + "/admin/polyfin.png"; manifest.Logo != want {
		t.Errorf("the manifest's logo: %q, want %q", manifest.Logo, want)
	}
	// The stream addon's live TV catalog is no IPTV source's: with Live TV,
	// the member still has no channel the addon lists.
	s.limit(t, s.member, func(c *accounts.UserChanges) { c.LiveTv = new(true) })
	s.getStremio(t, s.link, "manifest.json", &manifest)
	if slices.Contains(manifest.Types, "tv") || slices.ContainsFunc(manifest.Catalogs, func(c stremio.Catalog) bool { return c.ID == stremioLive }) {
		t.Errorf("Live TV without an IPTV source's channel: %+v %+v", manifest.Types, manifest.Catalogs)
	}

	var page stremioCatalogPage
	if status := s.getStremio(t, s.link, "catalog/movie/"+movies+".json", &page); status != http.StatusOK {
		t.Fatalf("the movies: %d", status)
	}
	ids := metaIDs(page.Metas)
	slices.Sort(ids)
	want := []string{stremioPrefix + s.clear.String(), stremioPrefix + s.clip.String(), "tt0000"}
	slices.Sort(want)
	if !slices.Equal(ids, want) {
		t.Errorf("the movies: %v, want %v", ids, want)
	}
	for _, meta := range page.Metas {
		if meta.Type != "movie" || meta.Poster != "" && !strings.HasPrefix(meta.Poster, strings.TrimSuffix(s.addon, "/stremio/")+"/Items/") {
			t.Errorf("a movie: %+v", meta)
		}
	}
	if status := s.getStremio(t, s.link, "catalog/movie/"+movies+"/search=Unknown%20clip.json", &page); status != http.StatusOK ||
		!slices.Equal(metaIDs(page.Metas), []string{stremioPrefix + s.clip.String()}) {
		t.Errorf("a search: %d %v", status, metaIDs(page.Metas))
	}
	if status := s.getStremio(t, s.link, "catalog/movie/"+movies+"/skip=100.json", &page); status != http.StatusOK || len(page.Metas) != 0 {
		t.Errorf("past the catalog's end: %d %v", status, metaIDs(page.Metas))
	}

	var described struct{ Meta stremio.Meta }
	if status := s.getStremio(t, s.link, "meta/movie/tt0000.json", &described); status != http.StatusOK || described.Meta.ID != "tt0000" ||
		described.Meta.Name == "" {
		t.Errorf("the linked movie: %d %+v", status, described.Meta)
	}
	var streams stremioStreamList
	// The linked movie's file is a short clip, whose analysis fails for a
	// title of its runtime: it would not play, and is not offered; the
	// stream addon's stream is.
	if s.getStremio(t, s.link, "stream/movie/tt0000.json", &streams); len(streams.Streams) != 1 ||
		!strings.HasPrefix(streams.Streams[0].Description, "Elsewhere") {
		t.Errorf("the streams of a file that fails its analysis: %+v", streams.Streams)
	}

	if status := s.getStremio(t, s.link, "meta/series/tt0100.json", &described); status != http.StatusOK {
		t.Fatalf("the linked show: %d", status)
	}
	var videos []string
	for _, video := range described.Meta.Videos {
		videos = append(videos, video.ID)
	}
	if !slices.Contains(videos, "tt0100:1:1") || !slices.Contains(videos, "tt0100:2:1") {
		t.Errorf("the show's episodes: %v", videos)
	}
	s.getStremio(t, s.link, "stream/series/tt0100:1:1.json", &streams)
	at := slices.IndexFunc(streams.Streams, func(stream stremio.Stream) bool {
		return strings.HasPrefix(stream.URL, s.addon+s.link+"/hls/")
	})
	if at < 0 || slices.ContainsFunc(streams.Streams, func(stream stremio.Stream) bool { return !strings.HasPrefix(stream.URL, s.addon+s.link+"/") }) {
		t.Fatalf("an episode's streams: %+v", streams.Streams)
	}
	// Its play over HLS asks no subtitle addon.
	master := streams.Streams[at].URL
	base := strings.TrimSuffix(master, "master.m3u8")
	response, _ := getIPTV(t, master, nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("the episode's master playlist: %d", response.StatusCode)
	}
	response, body := getIPTV(t, base+"main.m3u8", nil)
	segment := ""
	for line := range strings.Lines(string(body)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			segment = line
			break
		}
	}
	if response.StatusCode != http.StatusOK || segment == "" {
		t.Fatalf("the episode's media playlist: %d %s", response.StatusCode, body)
	}
	if response, _ = getIPTV(t, base+segment, nil); response.StatusCode != http.StatusOK {
		t.Errorf("the episode's first segment: %d", response.StatusCode)
	}
	if n := subtitled.Load(); n != 0 {
		t.Errorf("the subtitle addon was asked %d times", n)
	}
	// Cross-origin requests are allowed, as Stremio's web app makes them.
	response, _ = getIPTV(t, s.addon+s.link+"/manifest.json", http.Header{"Origin": {"https://web.example"}})
	if response.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("the manifest's CORS headers: %v", response.Header)
	}
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodOptions, s.addon+s.link+"/manifest.json", nil)
	if preflight, err := testClient.Do(request); err != nil || preflight.StatusCode != http.StatusNoContent ||
		preflight.Header.Get("Access-Control-Allow-Methods") == "" {
		t.Errorf("a preflight: %v %v", preflight, err)
	} else {
		preflight.Body.Close()
	}
}

// A stream plays from Polyfin under the link: an H.264 file as it is,
// with byte ranges and the subtitle file beside it, another converted over
// HLS, in which the app seeks. It is listed among the sessions as the
// link's device, and in the statistics.
func TestStremioStreamsPlayThroughPolyfin(t *testing.T) {
	t.Parallel()
	s := newStremioSetup(t)
	var streams stremioStreamList
	s.getStremio(t, s.link, "stream/movie/"+stremioPrefix+s.clear.String()+".json", &streams)
	if len(streams.Streams) != 1 || !strings.HasPrefix(streams.Streams[0].URL, s.addon+s.link+"/play/") {
		t.Fatalf("the H.264 movie's streams: %+v", streams.Streams)
	}
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, streams.Streams[0].URL, nil)
	request.Header.Set("Range", "bytes=0-99")
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	head, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusPartialContent || len(head) != 100 || string(head[4:8]) != "ftyp" ||
		!strings.HasPrefix(response.Header.Get("Content-Range"), "bytes 0-99/") {
		t.Errorf("the file as it is: %d %v % x", response.StatusCode, response.Header, head[:min(len(head), 8)])
	}
	subtitles := streams.Streams[0].Subtitles
	if len(subtitles) != 1 || !strings.HasPrefix(subtitles[0].URL, s.addon+s.link+"/subtitles/") || subtitles[0].Lang != "eng" {
		t.Fatalf("the subtitles beside the file: %+v", subtitles)
	}
	response, body := getIPTV(t, subtitles[0].URL, nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "00:00:01,000 --> 00:00:02,500") ||
		!strings.Contains(string(body), "A line beside the file") {
		t.Errorf("the subtitle file: %d %q", response.StatusCode, body)
	}
	if status := s.getStremio(t, s.link, strings.TrimPrefix(subtitles[0].URL, s.addon+s.link+"/")+"x", nil); status != http.StatusNotFound {
		t.Errorf("a subtitle file no version has: %d", status)
	}

	s.getStremio(t, s.link, "stream/movie/"+stremioPrefix+s.clip.String()+".json", &streams)
	if len(streams.Streams) != 1 || !strings.HasSuffix(streams.Streams[0].URL, "/master.m3u8") ||
		!strings.HasPrefix(streams.Streams[0].URL, s.addon+s.link+"/hls/") {
		t.Fatalf("the MPEG-4 movie's streams: %+v", streams.Streams)
	}
	master := streams.Streams[0].URL
	response, body = getIPTV(t, master, nil)
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "#EXTM3U") || !strings.Contains(string(body), "main.m3u8") {
		t.Fatalf("the master playlist: %d %s", response.StatusCode, body)
	}
	base := strings.TrimSuffix(master, "master.m3u8")
	response, body = getIPTV(t, base+"main.m3u8", nil)
	var segments []string
	for line := range strings.Lines(string(body)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			segments = append(segments, line)
		}
	}
	if response.StatusCode != http.StatusOK || len(segments) < 3 || !strings.Contains(string(body), "#EXT-X-ENDLIST") {
		t.Fatalf("the media playlist: %d %s", response.StatusCode, body)
	}
	// The app seeks: a segment far in the title plays at once.
	for _, segment := range []string{segments[len(segments)-2], segments[0]} {
		response, body = getIPTV(t, base+segment, nil)
		if response.StatusCode != http.StatusOK || len(body) < 188 || body[0] != 0x47 {
			t.Fatalf("the segment %s: %d % x", segment, response.StatusCode, body[:min(len(body), 4)])
		}
	}
	sessions, err := s.handler.LiveSessions(t.Context())
	if err != nil || !slices.ContainsFunc(sessions, func(session LiveSession) bool {
		return session.Device.Client == stremioApp && session.Device.DeviceName == "Phone" && session.Item.ID == s.clip && session.User.ID == s.member.ID
	}) {
		t.Errorf("the sessions while it plays: %+v %v", sessions, err)
	}
}

// A Nuvio app's streams stay under the addon's address for Nuvio apps, as
// the streams of one naming itself at the addon's own address do, and
// show among the sessions under Nuvio's name, a file played as it is as
// one converted over HLS.
func TestStremioNuvioStreamsAreNuvios(t *testing.T) {
	t.Parallel()
	s := newStremioSetup(t)
	nuvio := s.addon + s.link + "/nuvio/"
	var streams stremioStreamList
	response, body := getIPTV(t, s.addon+s.link+"/stream/movie/"+stremioPrefix+s.clear.String()+".json", http.Header{"User-Agent": {"Nuvio/0.9.1"}})
	if err := json.Unmarshal(body, &streams); err != nil || response.StatusCode != http.StatusOK || len(streams.Streams) != 1 ||
		!strings.HasPrefix(streams.Streams[0].URL, nuvio+"play/") {
		t.Fatalf("the streams for a Nuvio app naming itself: %d %s", response.StatusCode, body)
	}
	playing := func(item accounts.ID) bool {
		t.Helper()
		sessions, err := s.handler.LiveSessions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(sessions, func(session LiveSession) bool {
			return session.Device.Client == nuvioApp && session.Device.DeviceName == "Phone" && session.Item.ID == item && session.User.ID == s.member.ID
		}) && !slices.ContainsFunc(sessions, func(session LiveSession) bool { return session.Device.Client == stremioApp })
	}
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, streams.Streams[0].URL, nil)
	played, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(played.Body, make([]byte, 100)); played.StatusCode != http.StatusOK || err != nil || !playing(s.clear) {
		t.Errorf("the file played as it is, as Nuvio's: %d %v", played.StatusCode, err)
	}
	played.Body.Close()
	s.getStremio(t, s.link+"/nuvio", "stream/movie/"+stremioPrefix+s.clip.String()+".json", &streams)
	if len(streams.Streams) != 1 || !strings.HasPrefix(streams.Streams[0].URL, nuvio+"hls/") {
		t.Fatalf("the streams for Nuvio apps: %+v", streams.Streams)
	}
	master := streams.Streams[0].URL
	response, body = getIPTV(t, master, nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "main.m3u8") {
		t.Fatalf("the master playlist: %d %s", response.StatusCode, body)
	}
	if response, body = getIPTV(t, strings.TrimSuffix(master, "master.m3u8")+"main.m3u8", nil); response.StatusCode != http.StatusOK {
		t.Fatalf("the media playlist: %d %s", response.StatusCode, body)
	}
	sessions, err := s.handler.LiveSessions(t.Context())
	if err != nil || !slices.ContainsFunc(sessions, func(session LiveSession) bool {
		return session.Device.Client == nuvioApp && session.Device.DeviceName == "Phone" && session.Item.ID == s.clip && session.User.ID == s.member.ID
	}) || slices.ContainsFunc(sessions, func(session LiveSession) bool { return session.Device.Client == stremioApp }) {
		t.Errorf("the sessions while it plays: %+v %v", sessions, err)
	}
}

// stremioPlayURL is the address that plays the version of an HLS stream
// of the addon as one stream, as streams of versions never analyzed are
// offered.
func stremioPlayURL(stream stremio.Stream) string {
	played, _ := strings.CutSuffix(strings.Replace(stream.URL, "/hls/", "/play/", 1), "/master.m3u8")
	return played
}

// stremioStatus gets address and returns its status, its body left
// unread.
func stremioStatus(t *testing.T, address string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	return response.StatusCode
}

// Past the user's playbacks at once, a file is refused with 429, as it is
// played or over HLS, as a channel is.
func TestStremioPlaysPastTheLimitAreRefused(t *testing.T) {
	t.Parallel()
	s := newStremioSetup(t)
	s.limit(t, s.member, func(c *accounts.UserChanges) { c.MaxPlaybacks = new(1) })
	var streams stremioStreamList
	s.getStremio(t, s.link, "stream/movie/"+stremioPrefix+s.clip.String()+".json", &streams)
	if len(streams.Streams) != 1 {
		t.Fatalf("the streams: %+v", streams.Streams)
	}
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, stremioPlayURL(streams.Streams[0]), nil)
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	packet := make([]byte, 188)
	if _, err := io.ReadFull(response.Body, packet); response.StatusCode != http.StatusOK || err != nil {
		t.Fatalf("the first playback: %d %v", response.StatusCode, err)
	}
	_, tablet, err := s.store.CreateAppLink(t.Context(), s.member.ID, accounts.AppLinkStremio, "Tablet")
	if err != nil {
		t.Fatal(err)
	}
	var clear, clip stremioStreamList
	s.getStremio(t, tablet, "stream/movie/"+stremioPrefix+s.clear.String()+".json", &clear)
	s.getStremio(t, tablet, "stream/movie/"+stremioPrefix+s.clip.String()+".json", &clip)
	if len(clear.Streams) != 1 || len(clip.Streams) != 1 {
		t.Fatalf("the tablet's streams: %+v %+v", clear.Streams, clip.Streams)
	}
	for _, address := range []string{clear.Streams[0].URL, clip.Streams[0].URL, stremioPlayURL(clip.Streams[0])} {
		if status := stremioStatus(t, address); status != http.StatusTooManyRequests {
			t.Errorf("%s past the limit: %d", strings.TrimPrefix(address, s.addon), status)
		}
	}
}

// A link revoked is refused at once, and a stream it plays ends within a
// recheck, a file played as it is too, however much of it the sockets
// could hold; so is a link whose user lost the permission.
func TestStremioLinksAreRefusedOnceRevoked(t *testing.T) {
	t.Parallel()
	s := newStremioSetup(t)
	// A file far bigger than what the sockets hold, played as it is.
	long := filepath.Join(s.dir, "Movies", "Long.Night.2016.mp4")
	if out, err := exec.Command(os.Getenv("POLYFIN_TEST_FFMPEG"), "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=duration=240:size=320x240:rate=24",
		"-f", "lavfi", "-i", "sine=duration=240", "-c:v", "libx264", "-preset", "ultrafast", "-b:v", "2M", "-pix_fmt", "yuv420p", "-c:a", "aac",
		"-shortest", "-movflags", "+faststart", long).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	info, err := os.Stat(long)
	if err != nil {
		t.Fatal(err)
	}
	// A conversion that outlasts the wait, played as one stream.
	slow := filepath.Join(s.dir, "Movies", "Slow.Burn.2017.avi")
	if out, err := exec.Command(os.Getenv("POLYFIN_TEST_FFMPEG"), "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=duration=600:size=320x240:rate=24",
		"-f", "lavfi", "-i", "sine=duration=600", "-c:v", "mpeg4", "-q:v", "8", "-c:a", "mp3", "-shortest", slow).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	s.scan(t)
	var found stremioCatalogPage
	s.getStremio(t, s.link, "catalog/movie/"+stremioCatalogPrefix+s.moviesLibrary+"/search=Long%20Night.json", &found)
	if len(found.Metas) != 1 {
		t.Fatalf("the long movie: %v", metaIDs(found.Metas))
	}
	var files stremioStreamList
	s.getStremio(t, s.link, "stream/movie/"+found.Metas[0].ID+".json", &files)
	if len(files.Streams) != 1 || !strings.Contains(files.Streams[0].URL, "/play/") {
		t.Fatalf("the long movie's streams: %+v", files.Streams)
	}
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, files.Streams[0].URL, nil)
	file, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Body.Close()
	read, err := io.CopyN(io.Discard, file.Body, 1<<20)
	if file.StatusCode != http.StatusOK || err != nil {
		t.Fatalf("the file as it is: %d %v", file.StatusCode, err)
	}

	var burn stremioCatalogPage
	s.getStremio(t, s.link, "catalog/movie/"+stremioCatalogPrefix+s.moviesLibrary+"/search=Slow%20Burn.json", &burn)
	if len(burn.Metas) != 1 {
		t.Fatalf("the slow movie: %v", metaIDs(burn.Metas))
	}
	var streams stremioStreamList
	s.getStremio(t, s.link, "stream/movie/"+burn.Metas[0].ID+".json", &streams)
	if len(streams.Streams) != 1 {
		t.Fatalf("the streams: %+v", streams.Streams)
	}
	// The version over HLS plays as one stream at its play address.
	request, _ = http.NewRequestWithContext(t.Context(), http.MethodGet, stremioPlayURL(streams.Streams[0]), nil)
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if _, err := io.CopyN(io.Discard, response.Body, 1<<20); response.StatusCode != http.StatusOK || err != nil {
		t.Fatalf("the stream: %d %v", response.StatusCode, err)
	}
	links, err := s.store.AppLinks(t.Context(), s.member.ID, accounts.AppLinkStremio)
	if err != nil || len(links) != 1 {
		t.Fatalf("links: %+v %v", links, err)
	}
	if _, err := s.store.RevokeAppLink(t.Context(), links[0].ID, accounts.AppLinkStremio, &s.member.ID); err != nil {
		t.Fatal(err)
	}
	if status := s.getStremio(t, s.link, "manifest.json", nil); status != http.StatusUnauthorized {
		t.Errorf("the manifest of a revoked link: %d", status)
	}
	if status := stremioStatus(t, streams.Streams[0].URL); status != http.StatusUnauthorized {
		t.Errorf("the HLS playlist of a revoked link: %d", status)
	}
	// Read slowly, as a player does: the body ends within the wait.
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		chunk := make([]byte, 64<<10)
		for {
			if _, err := io.ReadFull(response.Body, chunk); err != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the stream of a revoked link played on")
	}
	// The file played as it is ends too: what the sockets held at most.
	time.Sleep(time.Second)
	rest, _ := io.Copy(io.Discard, file.Body)
	if read+rest >= info.Size() {
		t.Errorf("the file of a revoked link played to its end: %d bytes of %d", read+rest, info.Size())
	}

	_, other, err := s.store.CreateAppLink(t.Context(), s.member.ID, accounts.AppLinkStremio, "Tablet")
	if err != nil {
		t.Fatal(err)
	}
	if status := s.getStremio(t, other, "manifest.json", nil); status != http.StatusOK {
		t.Fatalf("a new link: %d", status)
	}
	s.limit(t, s.member, func(c *accounts.UserChanges) { c.StremioAddon = new(false) })
	if status := s.getStremio(t, other, "manifest.json", nil); status != http.StatusUnauthorized {
		t.Errorf("a link once the permission is taken: %d", status)
	}
	// A link for IPTV apps opens no route of the addon.
	s.setting(t, func(settings *accounts.Settings) { settings.IptvPlaylists = true })
	s.limit(t, s.member, func(c *accounts.UserChanges) { c.IptvPlaylists, c.LiveTv = new(true), new(true) })
	_, playlist, err := s.store.CreateAppLink(t.Context(), s.member.ID, accounts.AppLinkIPTV, "Box")
	if err != nil {
		t.Fatal(err)
	}
	if status := s.getStremio(t, playlist, "manifest.json", nil); status != http.StatusUnauthorized {
		t.Errorf("a link for IPTV apps: %d", status)
	}
}

// Another user's titles are never listed nor played: those of a folder
// only they use are no catalog of the member's, and their identifiers
// describe and stream nothing. Parental control leaves out what it hides
// in Jellyfin apps, by catalog and by identifier; a title the member hid
// leaves their catalogs, and still opens by its identifier.
func TestStremioAddonKeepsToTheUsersOwnTitles(t *testing.T) {
	t.Parallel()
	s := newStremioSetup(t)
	bob := s.testServer.user("bob", nil)
	s.write(t, "Bob/Quiet.Field.2019.mp4", s.video)
	folder, err := s.folders.Add(t.Context(), localfiles.NewFolder{Name: "Bob's movies", Path: filepath.Join(s.dir, "Bob"),
		Kind: localfiles.KindMovies, UsedBy: addons.UsedBy{Listed: true, Users: []accounts.ID{bob.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.folders.Scan(t.Context(), folder.ID); err != nil {
		t.Fatal(err)
	}
	catalogs, err := s.library.AppCatalogs(t.Context(), bob)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(catalogs, func(c library.AppCatalog) bool { return c.Name == "Bob's movies" })
	if i < 0 {
		t.Fatalf("bob's catalogs: %+v", catalogs)
	}
	window, err := s.library.AppTitles(t.Context(), bob, catalogs[i].ID, "", 0, stremioPage)
	if err != nil || len(window.Items) != 1 {
		t.Fatalf("bob's movies: %+v %v", window, err)
	}
	quiet := stremioPrefix + window.Items[0].ID.String()
	var manifest stremio.Manifest
	s.getStremio(t, s.link, "manifest.json", &manifest)
	if slices.ContainsFunc(manifest.Catalogs, func(c stremio.Catalog) bool { return c.Name == "Bob's movies" }) {
		t.Errorf("the member's catalogs: %+v", manifest.Catalogs)
	}
	if status := s.getStremio(t, s.link, "catalog/movie/"+stremioCatalogPrefix+catalogs[i].ID.String()+".json", nil); status != http.StatusNotFound {
		t.Errorf("bob's catalog through the member's link: %d", status)
	}
	if status := s.getStremio(t, s.link, "meta/movie/"+quiet+".json", nil); status != http.StatusNotFound {
		t.Errorf("bob's movie described for the member: %d", status)
	}
	var streams stremioStreamList
	if s.getStremio(t, s.link, "stream/movie/"+quiet+".json", &streams); len(streams.Streams) != 0 {
		t.Errorf("bob's movie streamed for the member: %+v", streams.Streams)
	}
	if status := s.getStremio(t, s.link, "play/"+window.Items[0].ID.String()+"/"+window.Items[0].ID.String(), nil); status != http.StatusNotFound {
		t.Errorf("bob's movie played for the member: %d", status)
	}

	// Parental control hides the unrated clip.
	movies := stremioCatalogPrefix + s.moviesLibrary
	clip := stremioPrefix + s.clip.String()
	s.limit(t, s.member, func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{BlockUnrated: []string{"Movie"}} })
	var page stremioCatalogPage
	s.getStremio(t, s.link, "catalog/movie/"+movies+".json", &page)
	if slices.Contains(metaIDs(page.Metas), clip) {
		t.Errorf("the movies under parental control: %v", metaIDs(page.Metas))
	}
	if status := s.getStremio(t, s.link, "meta/movie/"+clip+".json", nil); status != http.StatusNotFound {
		t.Errorf("the unrated clip under parental control: %d", status)
	}
	if s.getStremio(t, s.link, "stream/movie/"+clip+".json", &streams); len(streams.Streams) != 0 {
		t.Errorf("the unrated clip's streams under parental control: %+v", streams.Streams)
	}
	s.limit(t, s.member, func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{} })

	// A hidden title leaves the catalogs, and opens by its identifier.
	if err := userdata.New(s.pool).Hide(t.Context(), s.member.ID, s.clip, time.Now()); err != nil {
		t.Fatal(err)
	}
	s.getStremio(t, s.link, "catalog/movie/"+movies+".json", &page)
	if ids := metaIDs(page.Metas); slices.Contains(ids, clip) || len(ids) != 2 {
		t.Errorf("the movies with one hidden: %v", ids)
	}
	if status := s.getStremio(t, s.link, "meta/movie/"+clip+".json", nil); status != http.StatusOK {
		t.Errorf("the hidden clip by its identifier: %d", status)
	}
}

// A catalog's page is full unless the catalog ends, however many titles
// the user's listings leave out: its reads go on past them.
func TestStremioCatalogPagesAreFull(t *testing.T) {
	t.Parallel()
	s := newStremioSetup(t)
	const reels = 30
	for i := range reels {
		s.write(t, fmt.Sprintf("Reels/Reel.%02d.2001.mp4", i+1), s.video)
	}
	folder, err := s.folders.Add(t.Context(), localfiles.NewFolder{Name: "Reels", Path: filepath.Join(s.dir, "Reels"), Kind: localfiles.KindMovies})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.folders.Scan(t.Context(), folder.ID); err != nil {
		t.Fatal(err)
	}
	catalogs, err := s.library.AppCatalogs(t.Context(), s.member)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(catalogs, func(c library.AppCatalog) bool { return c.Name == "Reels" })
	if i < 0 {
		t.Fatalf("the catalogs: %+v", catalogs)
	}
	catalog := catalogs[i].ID
	all, err := s.library.AppTitles(t.Context(), s.member, catalog, "", 0, 2*reels)
	if err != nil || len(all.Items) != reels || !all.End {
		t.Fatalf("the reels: %d %+v %v", len(all.Items), all, err)
	}
	// The member hides every reel but the last two: a page of two reads
	// past the twenty-eight others.
	data := userdata.New(s.pool)
	for _, item := range all.Items[:reels-2] {
		if err := data.Hide(t.Context(), s.member.ID, item.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.library.AppTitles(t.Context(), s.member, catalog, "", 0, 2)
	if err != nil || len(page.Items) != 2 || page.Items[0].ID != all.Items[reels-2].ID || page.Items[1].ID != all.Items[reels-1].ID {
		t.Fatalf("the page past the hidden reels: %+v %v", page, err)
	}
	if exact, err := s.library.AppPagedExactly(t.Context(), s.member, catalog); err != nil || exact {
		t.Errorf("the catalog with hidden reels pages exactly: %v %v", exact, err)
	}
	if next, err := s.library.AppTitles(t.Context(), s.member, catalog, "", page.Next, 2); err != nil || len(next.Items) != 0 || !next.End {
		t.Errorf("the page after: %+v %v", next, err)
	}
	var listed stremioCatalogPage
	s.getStremio(t, s.link, "catalog/movie/"+stremioCatalogPrefix+catalog.String()+".json", &listed)
	if ids := metaIDs(listed.Metas); len(ids) != 2 || ids[1] != stremioPrefix+all.Items[reels-1].ID.String() {
		t.Errorf("the catalog's page: %v", ids)
	}
}

// A folder's search is paged as its catalog is: every page full unless
// the matches end, hidden titles left out.
func TestStremioFolderSearchesArePaged(t *testing.T) {
	t.Parallel()
	s := newStremioSetup(t)
	const reels = 150
	for i := range reels {
		s.write(t, fmt.Sprintf("Reels/Reel.%03d.2001.mp4", i+1), s.video)
	}
	folder, err := s.folders.Add(t.Context(), localfiles.NewFolder{Name: "Reels", Path: filepath.Join(s.dir, "Reels"), Kind: localfiles.KindMovies})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.folders.Scan(t.Context(), folder.ID); err != nil {
		t.Fatal(err)
	}
	catalogs, err := s.library.AppCatalogs(t.Context(), s.member)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(catalogs, func(c library.AppCatalog) bool { return c.Name == "Reels" })
	if i < 0 {
		t.Fatalf("the catalogs: %+v", catalogs)
	}
	searched := "catalog/movie/" + stremioCatalogPrefix + catalogs[i].ID.String() + "/search=Reel"
	pages := func() (first, second []stremio.Meta) {
		t.Helper()
		var page stremioCatalogPage
		if status := s.getStremio(t, s.link, searched+".json", &page); status != http.StatusOK {
			t.Fatalf("the search: %d", status)
		}
		first = page.Metas
		page = stremioCatalogPage{}
		if status := s.getStremio(t, s.link, searched+"&skip=100.json", &page); status != http.StatusOK {
			t.Fatalf("the search's second page: %d", status)
		}
		return first, page.Metas
	}
	first, second := pages()
	if len(first) != 100 || len(second) != reels-100 {
		t.Fatalf("the search's pages: %d and %d", len(first), len(second))
	}
	// The member hides 30 of the first page: it still holds 100, and the
	// second the 20 left.
	data := userdata.New(s.pool)
	for _, meta := range first[:30] {
		if err := data.Hide(t.Context(), s.member.ID, mustID(t, strings.TrimPrefix(meta.ID, stremioPrefix)), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	first, second = pages()
	if len(first) != 100 || len(second) != reels-30-100 {
		t.Errorf("the search's pages with 30 hidden: %d and %d", len(first), len(second))
	}
}

// A home videos folder is a catalog of movies: its videos are described,
// and play, by Polyfin's identifiers.
func TestStremioAddonListsHomeVideos(t *testing.T) {
	t.Parallel()
	s := newStremioSetup(t)
	s.write(t, "Family/Garden party.mp4", s.video)
	folder, err := s.folders.Add(t.Context(), localfiles.NewFolder{Name: "Family", Path: filepath.Join(s.dir, "Family"), Kind: localfiles.KindHomeVideos})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.folders.Scan(t.Context(), folder.ID); err != nil {
		t.Fatal(err)
	}
	var manifest stremio.Manifest
	s.getStremio(t, s.link, "manifest.json", &manifest)
	i := slices.IndexFunc(manifest.Catalogs, func(c stremio.Catalog) bool { return c.Name == "Family" })
	if i < 0 || manifest.Catalogs[i].Type != "movie" {
		t.Fatalf("the catalogs: %+v", manifest.Catalogs)
	}
	var page stremioCatalogPage
	s.getStremio(t, s.link, "catalog/movie/"+manifest.Catalogs[i].ID+".json", &page)
	if len(page.Metas) != 1 || page.Metas[0].Name != "Garden party" || !strings.HasPrefix(page.Metas[0].ID, stremioPrefix) ||
		page.Metas[0].Type != "movie" {
		t.Fatalf("the home videos: %+v", page.Metas)
	}
	var described struct{ Meta stremio.Meta }
	if status := s.getStremio(t, s.link, "meta/movie/"+page.Metas[0].ID+".json", &described); status != http.StatusOK ||
		described.Meta.Name != "Garden party" {
		t.Errorf("the home video's description: %d %+v", status, described.Meta)
	}
	var streams stremioStreamList
	s.getStremio(t, s.link, "stream/movie/"+page.Metas[0].ID+".json", &streams)
	if len(streams.Streams) != 1 {
		t.Fatalf("the home video's streams: %+v", streams.Streams)
	}
	if response, body := getIPTV(t, streams.Streams[0].URL, nil); response.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "#EXTM3U") {
		t.Errorf("the home video's stream: %d %.40q", response.StatusCode, body)
	}
}

// The addon lists the channels of the user's IPTV sources as Live TV,
// those of another user's own source left out, and plays them from
// Polyfin; at the address for Nuvio apps, under it and as Nuvio's.
func TestStremioAddonListsChannels(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, tsStream(t))
	s := newPlaylistServer(t, provider)
	s.setting(t, func(settings *accounts.Settings) { settings.StremioAddon = true })
	alice := s.user("alice", func(c *accounts.UserChanges) {
		c.StremioAddon, c.UseSharedAddons, c.MaxPlaybacks = new(true), new(true), new(1)
	})
	bob := s.user("bob", func(c *accounts.UserChanges) { c.UseSharedAddons, c.PersonalAddons = new(true), new(true) })
	if _, err := s.iptv.Add(t.Context(), addons.Personal(bob.ID), iptv.NewSource{Name: "Mine",
		Account: iptv.Account{Kind: addons.KindM3U, URL: provider.url + "/get.php?username=own&password=secret"}}, false); err != nil {
		t.Fatal(err)
	}
	_, link, err := s.store.CreateAppLink(t.Context(), alice.ID, accounts.AppLinkStremio, "Phone")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/stremio/", s.handler.StremioAddon())
	mux.Handle("/", s.handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	channels, err := s.library.Channels(t.Context(), alice)
	if err != nil || len(channels) != 2 {
		t.Fatalf("channels: %+v %v", channels, err)
	}
	seedTSAnalysis(t, s.testServer, alice, channels[0].ID, 360)
	get := func(path string, into any) int {
		t.Helper()
		response, body := getIPTV(t, server.URL+"/stremio/"+link+"/"+path, nil)
		if into != nil && response.StatusCode == http.StatusOK {
			if err := json.Unmarshal(body, into); err != nil {
				t.Fatal(err)
			}
		}
		return response.StatusCode
	}
	var manifest stremio.Manifest
	get("manifest.json", &manifest)
	if !slices.ContainsFunc(manifest.Catalogs, func(c stremio.Catalog) bool { return c.Type == "tv" && c.ID == stremioLive }) {
		t.Fatalf("the catalogs: %+v", manifest.Catalogs)
	}
	// The catalog is named in the user's language: the server's for alice.
	s.setting(t, func(settings *accounts.Settings) { settings.Language = "fr" })
	get("manifest.json", &manifest)
	if !slices.ContainsFunc(manifest.Catalogs, func(c stremio.Catalog) bool { return c.ID == stremioLive && c.Name == "TV en direct" }) {
		t.Errorf("the catalogs in French: %+v", manifest.Catalogs)
	}
	var page stremioCatalogPage
	get("catalog/tv/"+stremioLive+".json", &page)
	var names []string
	for _, meta := range page.Metas {
		names = append(names, meta.Name)
	}
	if !slices.Equal(names, []string{channels[0].Name, channels[1].Name}) {
		t.Errorf("the channels: %v", names)
	}
	var streams stremioStreamList
	get("stream/tv/"+stremioPrefix+channels[0].ID.String()+".json", &streams)
	if len(streams.Streams) != 1 || streams.Streams[0].URL != server.URL+"/stremio/"+link+"/channels/"+channels[0].ID.String()+".ts" ||
		strings.Contains(streams.Streams[0].URL, provider.url) {
		t.Fatalf("the channel's streams: %+v", streams.Streams)
	}
	// At the address for Nuvio apps, the channel plays under it, as Nuvio's.
	get("nuvio/stream/tv/"+stremioPrefix+channels[0].ID.String()+".json", &streams)
	if len(streams.Streams) != 1 || streams.Streams[0].URL != server.URL+"/stremio/"+link+"/nuvio/channels/"+channels[0].ID.String()+".ts" {
		t.Fatalf("the channel's streams for Nuvio apps: %+v", streams.Streams)
	}
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, streams.Streams[0].URL, nil)
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	head := make([]byte, 188)
	if _, err := io.ReadFull(response.Body, head); response.StatusCode != http.StatusOK || err != nil || head[0] != 0x47 {
		t.Errorf("the channel's stream: %d %v", response.StatusCode, err)
	}
	sessions, err := s.handler.LiveSessions(t.Context())
	if err != nil || !slices.ContainsFunc(sessions, func(session LiveSession) bool {
		return session.Device.Client == nuvioApp && session.Device.DeviceName == "Phone" && session.User.ID == alice.ID
	}) {
		t.Errorf("the sessions while the channel plays: %+v %v", sessions, err)
	}
	// Past the user's playbacks at once, a channel is refused with 429, as
	// a file is.
	_, tablet, err := s.store.CreateAppLink(t.Context(), alice.ID, accounts.AppLinkStremio, "Tablet")
	if err != nil {
		t.Fatal(err)
	}
	if status := stremioStatus(t, server.URL+"/stremio/"+tablet+"/channels/"+channels[0].ID.String()+".ts"); status != http.StatusTooManyRequests {
		t.Errorf("a channel past the limit: %d", status)
	}
	// Without Live TV, the stream ends within a recheck, and no channel is
	// listed nor played.
	s.limit(t, alice, func(c *accounts.UserChanges) { c.LiveTv = new(false) })
	ended := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, response.Body)
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the channel's stream played on without Live TV")
	}
	if status := get("stream/tv/"+stremioPrefix+channels[0].ID.String()+".json", &streams); status != http.StatusOK || len(streams.Streams) != 0 {
		t.Errorf("a channel's streams without Live TV: %d %+v", status, streams.Streams)
	}
	if get("catalog/tv/"+stremioLive+".json", &page); len(page.Metas) != 0 {
		t.Errorf("the channels without Live TV: %+v", page.Metas)
	}
}

// The test client of the addon: as a Stremio app, it installs the
// manifest, reads a catalog, a title's description and its streams, and
// plays a stream for a few seconds with FFmpeg.
func TestStremioClientInstallsAndPlays(t *testing.T) {
	t.Parallel()
	s := newStremioSetup(t)
	var manifest stremio.Manifest
	if status := s.getStremio(t, s.link, "manifest.json", &manifest); status != http.StatusOK || len(manifest.Catalogs) == 0 {
		t.Fatalf("installed: %d %+v", status, manifest)
	}
	movies := slices.IndexFunc(manifest.Catalogs, func(c stremio.Catalog) bool { return c.ID == stremioCatalogPrefix+s.moviesLibrary })
	if movies < 0 {
		t.Fatalf("the catalogs: %+v", manifest.Catalogs)
	}
	catalog := manifest.Catalogs[movies]
	t.Logf("installed %q, version %s, %d catalogs: %s", manifest.Name, manifest.Version, len(manifest.Catalogs), catalog.Name)
	var page stremioCatalogPage
	s.getStremio(t, s.link, "catalog/"+catalog.Type+"/"+catalog.ID+".json", &page)
	at := slices.IndexFunc(page.Metas, func(m stremio.Meta) bool { return m.ID == stremioPrefix+s.clear.String() })
	if at < 0 {
		t.Fatalf("the catalog: %v", metaIDs(page.Metas))
	}
	t.Logf("catalog %q: %d titles", catalog.Name, len(page.Metas))
	var described struct{ Meta stremio.Meta }
	if status := s.getStremio(t, s.link, "meta/movie/"+page.Metas[at].ID+".json", &described); status != http.StatusOK {
		t.Fatalf("the description: %d", status)
	}
	t.Logf("meta %s: %q, poster %t", described.Meta.ID, described.Meta.Name, described.Meta.Poster != "")
	var streams stremioStreamList
	s.getStremio(t, s.link, "stream/movie/"+described.Meta.ID+".json", &streams)
	if len(streams.Streams) == 0 {
		t.Fatal("no stream")
	}
	t.Logf("%d stream(s), the first %q", len(streams.Streams), streams.Streams[0].Name)
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	version, _ := exec.Command(ffmpeg, "-version").Output()
	first, _, _ := strings.Cut(string(version), "\n")
	out, err := exec.CommandContext(t.Context(), ffmpeg, "-v", "error", "-stats", "-t", "4", "-i", streams.Streams[0].URL,
		"-f", "null", "-").CombinedOutput()
	if err != nil {
		t.Fatalf("%s played the stream: %v: %s", first, err, out)
	}
	t.Logf("%s played 4 s of the stream: %s", first, strings.TrimSpace(string(out)))
}

func TestStremioDescriptionElidesBeforeAVowel(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ language, user, want string }{
		{"fr", "admin", "en direct d’admin sur Home,"},
		{"fr", "Élodie", "en direct d’Élodie sur Home,"},
		{"fr", "Ángel", "en direct d’Ángel sur Home,"},
		{"fr", "Hugo", "en direct d’Hugo sur Home,"},
		{"fr", "Yves", "en direct d’Yves sur Home,"},
		{"fr", "Yann", "en direct de Yann sur Home,"},
		{"fr", "Marie", "en direct de Marie sur Home,"},
		{"fr", "8mile", "en direct de 8mile sur Home,"},
		{"it", "Ilaria", "in diretta d’Ilaria su Home,"},
		{"it", "Iacopo", "in diretta di Iacopo su Home,"},
		{"it", "admin", "in diretta di admin su Home,"},
		{"it", "Hugo", "in diretta di Hugo su Home,"},
		{"es", "admin", "en vivo de admin en Home,"},
	} {
		if got := stremioDescribe(c.language, c.user, "Home"); !strings.Contains(got, c.want) {
			t.Errorf("%s %s: %q, want %q in it", c.language, c.user, got, c.want)
		}
	}
}
