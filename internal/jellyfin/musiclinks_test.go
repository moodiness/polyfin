package jellyfin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/source"
)

// A player is sent to the link a track's addon just gave without Polyfin
// asking it for its first byte before: the player would wait for it twice,
// and the addon, asked again, would give the same link. A link listed
// with its track, which may be as old as its listing, is asked first, as
// before, so that one that expired is renewed.
func TestPlayersAreSentToTheLinkATracksAddonJustGave(t *testing.T) {
	t.Parallel()
	const file = "ID3\x04\x00\x00\x00\x00\x00\x00\xff\xfb track bytes"
	var asked atomic.Int32
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		track := func(id string) map[string]any {
			return map[string]any{"id": id, "title": "Song " + id, "artist": "Rig", "duration": 10, "format": "mp3"}
		}
		listed := track("listed")
		listed["streamURL"] = "http://" + publicSource + "/tone.mp3"
		switch path := r.URL.Path; {
		case path == "/manifest.json":
			answer(map[string]any{"id": "org.example.public", "name": "Public", "version": "1.0.0", "resources": []string{"search", "stream", "catalog"},
				"types": []string{"track", "album"}, "catalogs": []any{map[string]string{"id": "albums", "type": "album", "name": "Public Albums"}}})
		case path == "/catalog/albums":
			answer(map[string]any{"items": []any{map[string]any{"id": "one", "title": "Album one", "artist": "Rig"}}})
		case path == "/album/one":
			answer(map[string]any{"id": "one", "title": "Album one", "artist": "Rig", "tracks": []any{track("info"), track("universal"), listed}})
		case path == "/search":
			answer(map[string]any{})
		case strings.HasPrefix(path, "/stream/"):
			answer(map[string]any{"url": "http://" + publicSource + "/tone.mp3", "codec": "mp3", "container": "mp3"})
		case path == "/tone.mp3":
			asked.Add(1)
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader(file))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(addon.Close)
	s := newServerReaching(t, 10, "ffprobe-not-installed", func(o source.Opener) source.Opener {
		return reachedAt{Opener: o, local: strings.TrimPrefix(addon.URL, "http://")}
	})
	if _, err := s.addons.Install(t.Context(), addons.Shared(), addon.URL+"/manifest.json", false); err != nil {
		t.Fatal(err)
	}
	// The owner of a server addon may be sent to its sources.
	s.user("admin", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	token := s.signInAs(t, "admin", signedInApp("Test App", "phone", ""))
	var views QueryResult
	s.get(t, "/UserViews", token, &views)
	var library string
	for _, view := range views.Items {
		if view.Name == "Public Albums" {
			library = view.Id
		}
	}
	songs := map[string]string{}
	for _, song := range albumSongs(t, s, token, library, "one") {
		songs[strings.TrimPrefix(song.Name, "Song ")] = song.Id
	}
	sentToSource := func(name, target string, want int32) {
		t.Helper()
		response, _ := s.fetch(t, target)
		if location := response.Header.Get("Location"); response.StatusCode == http.StatusFound && strings.HasPrefix(location, "/") {
			// An address holding a token sends the player on through a
			// ticket.
			response, _ = s.fetch(t, location)
		}
		if response.StatusCode != http.StatusFound || response.Header.Get("Location") != "http://"+publicSource+"/tone.mp3" {
			t.Fatalf("%s: %d to %q, want a redirection to the source", name, response.StatusCode, response.Header.Get("Location"))
		}
		if got := asked.Load(); got != want {
			t.Errorf("%s: the source was asked %d times before the player was sent to it, want %d", name, got, want)
		}
		asked.Store(0)
	}
	pathOf := func(song string) string {
		t.Helper()
		status, body := s.call(http.MethodPost, "/Items/"+songs[song]+"/PlaybackInfo", signedInApp("Test App", "phone", token),
			map[string]any{"DeviceProfile": mp3Profile})
		var info playbackInfoResponse
		if err := json.Unmarshal(body, &info); status != http.StatusOK || err != nil || len(info.MediaSources) != 1 || !info.MediaSources[0].SupportsDirectPlay {
			t.Fatalf("%s: playback info: %d %s", song, status, body)
		}
		return info.MediaSources[0].Path
	}
	sentToSource("PlaybackInfo, then the track's Path", pathOf("info"), 0)
	sentToSource("universal", "/Audio/"+songs["universal"]+"/universal?"+url.Values{"Container": {"mp3"}, "api_key": {token}}.Encode(), 0)
	sentToSource("a link listed with its track", pathOf("listed"), 1)
}
