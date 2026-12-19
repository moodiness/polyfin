package jellyfin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/process"
)

// untimedAddon is an Eclipse addon whose search lists three songs of a
// ten-second tone: "Untimed Lantern", of a known format, and "Bare
// Lantern", only a URL, both without a length, and "Timed Lantern", of
// a known format, which it says lasts 7 seconds. The tone is served once
// hold, when given, is closed.
func untimedAddon(t *testing.T, mp3 string, hold <-chan struct{}) string {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch path := r.URL.Path; {
		case path == "/tone.mp3":
			if hold != nil {
				select {
				case <-hold:
				case <-r.Context().Done():
					return
				}
			}
			http.ServeFile(w, r, mp3)
		case path == "/manifest.json":
			answer(map[string]any{"id": "org.example.untimed", "name": "Untimed", "version": "1.0.0", "resources": []string{"search", "stream"},
				"types": []string{"track"}})
		case path == "/search":
			answer(map[string]any{"tracks": []any{
				map[string]any{"id": "untimed", "title": "Untimed Lantern", "artist": "Rig", "format": "mp3"},
				map[string]any{"id": "bare", "title": "Bare Lantern", "artist": "Rig"},
				map[string]any{"id": "timed", "title": "Timed Lantern", "artist": "Rig", "format": "mp3", "duration": 7},
			}})
		case strings.HasPrefix(path, "/stream/"):
			reply := map[string]any{"url": server.URL + "/tone.mp3"}
			if id := strings.TrimPrefix(path, "/stream/"); id != "bare" {
				reply["codec"], reply["container"] = "mp3", "mp3"
			}
			answer(reply)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/manifest.json"
}

// seconds is a length in ticks as whole seconds, 0 when unknown.
func seconds(ticks *int64) int {
	if ticks == nil {
		return 0
	}
	return int((time.Duration(*ticks*100) + time.Second/2) / time.Second)
}

func TestPlayedSongsKeepTheLengthTheirAddonDoesNotGive(t *testing.T) {
	t.Parallel()
	ffprobe, mp3 := mp3Tone(t)
	s := newProbingServer(t, 10, ffprobe)
	// Whatever the machine's speed, the play waits for the analysis.
	s.handler.lengthWait = time.Minute
	token, _, _ := listening(t, s, untimedAddon(t, mp3, nil))
	ids := map[string]string{}
	lengths := func() map[string]int {
		t.Helper()
		var found QueryResult
		s.get(t, "/Items?searchTerm=lantern&IncludeItemTypes=Audio&Recursive=true", token, &found)
		result := map[string]int{}
		for _, song := range found.Items {
			result[song.Name], ids[song.Name] = seconds(song.RunTimeTicks), song.Id
		}
		return result
	}
	if before := lengths(); before["Untimed Lantern"] != 0 || before["Bare Lantern"] != 0 || before["Timed Lantern"] != 7 {
		t.Fatalf("listed before any play: %v", before)
	}
	// A play tells the app the length, analyzed when the addon gives none.
	for name, want := range map[string]int{"Untimed Lantern": 10, "Bare Lantern": 10, "Timed Lantern": 7} {
		info, body := playbackInfo(t, s, token, ids[name])
		if len(info.MediaSources) != 1 || seconds(info.MediaSources[0].RunTimeTicks) != want {
			t.Errorf("%s: playback info %s, want %d seconds", name, body, want)
		}
	}
	// Listings and details show it from then on; the addon's own length
	// stays, and a track whose addon gives one is not analyzed.
	if after := lengths(); after["Untimed Lantern"] != 10 || after["Bare Lantern"] != 10 || after["Timed Lantern"] != 7 {
		t.Errorf("listed after a play: %v", after)
	}
	var details BaseItemDto
	s.get(t, "/Items/"+ids["Untimed Lantern"], token, &details)
	if got := seconds(details.RunTimeTicks); got != 10 {
		t.Errorf("details after a play: %d seconds", got)
	}
	timed := mustID(t, ids["Timed Lantern"])
	version, err := s.library.Version(t.Context(), mustUser(t, s, "listener"), timed, timed)
	if err != nil {
		t.Fatal(err)
	}
	if _, analyzed := s.handler.Playback.Analyzed(t.Context(), version.ID); analyzed {
		t.Error("a track whose addon gives its length and format was analyzed")
	}
}

func TestSubsonicAppsGetTheLengthOfSongsPlayed(t *testing.T) {
	t.Parallel()
	_, mp3 := mp3Tone(t)
	s := newSubsonicSuite(t, 10, false)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), untimedAddon(t, mp3, nil), false); err != nil {
		t.Fatal(err)
	}
	_, password := s.listener("sam", "Phone", nil)
	me := signedIn("sam", password)
	song := func() map[string]any {
		t.Helper()
		for _, found := range listAt(object(s.ok("search3", with(me, "query", "untimed")), "searchResult3"), "song") {
			if found["title"] == "Untimed Lantern" {
				return found
			}
		}
		t.Fatal("no song Untimed Lantern")
		return nil
	}
	first := song()
	if _, known := first["duration"]; known {
		t.Fatalf("listed with a length before any play: %v", first)
	}
	id, _ := first["id"].(string)
	if answer := s.call("stream", with(me, "id", id)); answer.status != http.StatusOK || len(answer.body) == 0 {
		t.Fatalf("stream: %d", answer.status)
	}
	// The stream does not wait for the analysis, which goes on.
	eventually(t, "getSong to give the length after a play", func() bool {
		return object(s.ok("getSong", with(me, "id", id)), "song")["duration"] == float64(10)
	})
	if got := song()["duration"]; got != float64(10) {
		t.Errorf("search3 after a play: duration %v, want 10", got)
	}
}

// heldProbe is the ffprobe at real, whose analyses of an address wait
// until the test releases them, which it does as it ends.
func heldProbe(t *testing.T, real string) (ffprobe string, release func()) {
	t.Helper()
	ffprobe = t.TempDir() + "/ffprobe"
	script := "#!/bin/sh\ncase \"$*\" in *http*) while [ ! -e \"$0.released\" ] && [ -e \"$0\" ]; do sleep 0.01; done;; esac\n" +
		"exec '" + real + "' \"$@\"\n"
	if err := process.WriteExecutable(ffprobe, strings.NewReader(script), 0o700); err != nil {
		t.Fatal(err)
	}
	release = func() { _ = os.WriteFile(ffprobe+".released", nil, 0o600) }
	t.Cleanup(release)
	return ffprobe, release
}

// startsWithin asks target and returns the answer's status and body,
// failing the test when no answer comes within bound.
func startsWithin(t *testing.T, target string, bound time.Duration) (int, []byte) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type answer struct {
		status int
		body   []byte
		err    error
	}
	done := make(chan answer, 1)
	go func() {
		request, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		response, err := testClient.Do(request)
		if err != nil {
			done <- answer{err: err}
			return
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		done <- answer{status: response.StatusCode, body: body, err: err}
	}()
	select {
	case a := <-done:
		if a.err != nil {
			t.Fatal(a.err)
		}
		return a.status, a.body
	case <-time.After(bound):
		t.Fatalf("no answer within %s: the play waits for the track's analysis", bound)
		return 0, nil
	}
}

// A play of a track's bytes, as /Audio/{id}/universal and Subsonic's
// stream answer, starts without waiting for the analysis that finds the
// length its addon does not give: the bytes do not tell it. The analysis
// goes on, and its length is kept for listings and the next plays.
func TestTheBytesOfATrackWithoutALengthStartAtOnce(t *testing.T) {
	t.Parallel()
	real, mp3 := mp3Tone(t)
	tone, err := os.ReadFile(mp3)
	if err != nil {
		t.Fatal(err)
	}
	ffprobe, release := heldProbe(t, real)
	s := newProbingServer(t, 10, ffprobe)
	// A play that waited for the analysis would wait this long.
	s.handler.lengthWait = time.Hour
	token, _, _ := listening(t, s, untimedAddon(t, mp3, nil))
	s.setting(t, func(settings *accounts.Settings) { settings.SubsonicApps = true })
	api := httptest.NewServer(s.handler.SubsonicAPI())
	t.Cleanup(api.Close)
	subsonic := subsonicSuite{testServer: s, t: t, api: api.URL + "/rest/"}
	_, password := subsonic.listener("sam", "Phone", nil)
	song := func() BaseItemDto {
		t.Helper()
		var found QueryResult
		s.get(t, "/Items?searchTerm=untimed&IncludeItemTypes=Audio&Recursive=true", token, &found)
		for _, item := range found.Items {
			if item.Name == "Untimed Lantern" {
				return item
			}
		}
		t.Fatal("no song Untimed Lantern")
		return BaseItemDto{}
	}
	id := song().Id

	universal := s.url + "/Audio/" + id + "/universal?" + url.Values{"Container": {"mp3"}, "api_key": {token}}.Encode()
	if status, body := startsWithin(t, universal, 20*time.Second); status != http.StatusOK || string(body) != string(tone) {
		t.Fatalf("universal: %d, %d bytes of %d", status, len(body), len(tone))
	}
	stream := subsonic.api + "stream?" + with(signedIn("sam", password), "id", id, "f", "json").Encode()
	if status, body := startsWithin(t, stream, 20*time.Second); status != http.StatusOK || string(body) != string(tone) {
		t.Fatalf("Subsonic stream: %d, %d bytes of %d", status, len(body), len(tone))
	}
	if got := song().RunTimeTicks; got != nil {
		t.Fatalf("a length listed before its analysis ended: %d", *got)
	}
	release()
	eventually(t, "the length the play's analysis found to be listed", func() bool { return seconds(song().RunTimeTicks) == 10 })
}

func TestASlowAnalysisKeepsTheLengthForTheNextPlay(t *testing.T) {
	t.Parallel()
	ffprobe, mp3 := mp3Tone(t)
	s := newProbingServer(t, 10, ffprobe)
	s.handler.lengthWait = 50 * time.Millisecond
	hold := make(chan struct{})
	token, _, _ := listening(t, s, untimedAddon(t, mp3, hold))
	song := func() BaseItemDto {
		t.Helper()
		var found QueryResult
		s.get(t, "/Items?searchTerm=untimed&IncludeItemTypes=Audio&Recursive=true", token, &found)
		for _, item := range found.Items {
			if item.Name == "Untimed Lantern" {
				return item
			}
		}
		t.Fatal("no song Untimed Lantern")
		return BaseItemDto{}
	}
	id := song().Id
	// The tone is held: the play does not wait for its analysis.
	info, body := playbackInfo(t, s, token, id)
	if len(info.MediaSources) != 1 || info.MediaSources[0].Container != "mp3" || info.MediaSources[0].RunTimeTicks != nil {
		t.Fatalf("playback info while the analysis is held: %s", body)
	}
	close(hold)
	for deadline := time.Now().Add(20 * time.Second); seconds(song().RunTimeTicks) != 10; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the length found after the play was not kept")
		}
	}
	if info, body := playbackInfo(t, s, token, id); seconds(info.MediaSources[0].RunTimeTicks) != 10 {
		t.Errorf("the next play: %s", body)
	}
}
