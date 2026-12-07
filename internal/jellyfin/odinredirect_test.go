package jellyfin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/bandwidth"
	"github.com/moodiness/polyfin/internal/source"
)

// signedInApp is the Authorization header of an app named client on
// device, with token when set.
func signedInApp(client, device, token string) string {
	header := `MediaBrowser Client="` + client + `", Device="` + device + `", DeviceId="` + device + `-id", Version="1.0.0"`
	if token != "" {
		header += `, Token="` + token + `"`
	}
	return header
}

// askWith fetches target without following redirects, with headers and
// a range from the start, as players ask.
func askWith(t *testing.T, target string, headers http.Header) (*http.Response, string) {
	t.Helper()
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	for name, values := range headers {
		for _, value := range values {
			request.Header.Add(name, value)
		}
	}
	request.Header.Set("Range", "bytes=0-")
	response, err := noRedirects.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(response.Body)
	return response, string(body)
}

// deviceOf is the identifier of the device token signed in.
func deviceOf(t *testing.T, s testServer, token string) string {
	t.Helper()
	device, _, err := s.store.DeviceByToken(t.Context(), token, "")
	if err != nil {
		t.Fatal(err)
	}
	return device.ID.String()
}

// Odin sends its token in the Authorization header with the media
// source's Path, which carries a grant, and sends no header on to the
// host a redirect names (#1734). Its user, sent to the source as the
// owner of a server addon, is sent there, and Polyfin sends no bytes of
// it; a user who may not be sent there gets the file through Polyfin.
// Another app sending the same request is relayed, as its player might
// send the header on to the source, and so is an app sending its token
// in a legacy header alone, which Polyfin reads only with legacy
// authorization. Downloads follow the same rule. Odin's Path is relayed
// once any token in a header is not an Odin device's.
func TestOdinIsSentToTheSourceWithItsTokenInAHeader(t *testing.T) {
	t.Parallel()
	const file = "\x1a\x45\xdf\xa3 media bytes"
	manifest, host := directPlayAddon(t, file)
	sent := bandwidth.New()
	s := newServerReaching(t, 10, "ffprobe-not-installed", func(o source.Opener) source.Opener { return reachedAt{Opener: o, local: host} },
		func(o *Options, _ *pgxpool.Pool) { o.Sent = sent })
	if _, err := s.addons.Install(t.Context(), addons.Shared(), manifest, false); err != nil {
		t.Fatal(err)
	}
	s.setting(t, func(settings *accounts.Settings) { settings.SyncAddonSubtitles = false })
	administrator := s.user("admin", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	member := s.user("member", nil)
	token := s.signInAs(t, "admin", signedInApp("Odin", "iphone", ""))
	var views, page QueryResult
	s.get(t, "/UserViews", token, &views)
	s.get(t, "/Items?ParentId="+views.Items[0].Id, token, &page)
	movie := page.Items[0].Id
	s.listed(t, administrator, movie)
	s.listed(t, member, movie)
	p := playbackSetup{testServer: s, user: administrator}
	versions := p.versionsOf(t, movie)
	for _, version := range versions {
		p.analyzed(t, version, "h264-aac-mp4")
	}
	// The second version is on publicSource, which Polyfin may send apps to.
	redirected := versions[1]
	location := "http://" + publicSource + "/files/redirected.mp4"

	// header is where the request carries the token: Authorization and
	// X-Emby-Authorization hold the app's whole header, X-Emby-Token and
	// X-MediaBrowser-Token the token alone. Polyfin reads none of the
	// legacy three without legacy authorization, but they carry the token
	// all the same.
	for i, c := range []struct {
		name, user, client, header string
		sentToSource               bool
	}{
		{"Odin, its user sent to the source", "admin", "Odin", "Authorization", true},
		{"Odin, its user kept from the source", "member", "Odin", "Authorization", false},
		{"Swiftfin", "admin", "Swiftfin iOS", "Authorization", false},
		{"jellyfin-web", "admin", "Jellyfin Web", "Authorization", false},
		{"Odin in another case", "admin", "oDiN", "Authorization", true},
		{"Odin, X-Emby-Token alone", "admin", "Odin", "X-Emby-Token", true},
		{"an unlisted app, X-Emby-Token alone", "admin", "Unlisted", "X-Emby-Token", false},
		{"Odin, X-Emby-Authorization alone", "admin", "Odin", "X-Emby-Authorization", true},
		{"an unlisted app, X-Emby-Authorization alone", "admin", "Unlisted", "X-Emby-Authorization", false},
		{"Odin, X-MediaBrowser-Token alone", "admin", "Odin", "X-MediaBrowser-Token", true},
		{"an unlisted app, X-MediaBrowser-Token alone", "admin", "Unlisted", "X-MediaBrowser-Token", false},
	} {
		device := fmt.Sprintf("device-%d", i)
		token, authorization, path := playedPath(t, s, c.user, c.client, device, movie, redirected.ID.String())
		if !strings.Contains(path, grantParameter+"=") || strings.Contains(path, relayParameter) {
			t.Errorf("%s: the Path %q, want a grant and no relay mark", c.name, path)
		}
		id := deviceOf(t, s, token)
		routes := []struct{ name, target string }{
			{"the Path", path},
			{"a download", s.url + "/Items/" + redirected.ID.String() + "/Download"},
		}
		value := authorization
		switch c.header {
		case "X-Emby-Token", "X-MediaBrowser-Token":
			value = token
		}
		if c.header != "Authorization" {
			// The download route, without a grant, reads no legacy header
			// without legacy authorization.
			routes = routes[:1]
		}
		for _, route := range routes {
			before := sent.Total(id)
			response, got := askWith(t, route.target, http.Header{c.header: {value}})
			switch {
			case c.sentToSource && (response.StatusCode != http.StatusFound || response.Header.Get("Location") != location):
				t.Errorf("%s, %s: %d to %q, want a redirection to the source", c.name, route.name, response.StatusCode, response.Header.Get("Location"))
			case c.sentToSource && sent.Total(id) != before:
				t.Errorf("%s, %s: Polyfin sent %d bytes, want none", c.name, route.name, sent.Total(id)-before)
			case !c.sentToSource && (response.StatusCode != http.StatusPartialContent || got != file):
				t.Errorf("%s, %s: %d %q to %q, want the file through Polyfin", c.name, route.name, response.StatusCode, got, response.Header.Get("Location"))
			}
		}
	}

	// Odin's Path, which the headers above send to the source, is relayed
	// as soon as one token in a header is not an Odin device's: another
	// app's beside Odin's, an API key, a token no device signed in with,
	// that of a user disabled since, or an empty one.
	_, authorization, path := playedPath(t, s, "admin", "Odin", "mixed", movie, redirected.ID.String())
	if response, _ := askWith(t, path, http.Header{"Authorization": {authorization}}); response.StatusCode != http.StatusFound {
		t.Fatalf("Odin's Path: %d, want a redirection to the source", response.StatusCode)
	}
	elsewhere := s.signInAs(t, "admin", signedInApp("Unlisted", "elsewhere", ""))
	_, key, err := s.store.CreateAPIKey(t.Context(), "Script", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.user("gone", nil)
	gone := s.signInAs(t, "gone", signedInApp("Odin", "gone", ""))
	if _, err := s.store.UpdateUser(t.Context(), mustUser(t, s, "gone").ID, accounts.UserChanges{IsDisabled: new(true)}, nil); err != nil {
		t.Fatal(err)
	}
	for name, header := range map[string]http.Header{
		"another app's token beside Odin's": {"Authorization": {authorization}, "X-Emby-Token": {elsewhere}},
		"an API key":                        {"Authorization": {`MediaBrowser Token="` + key + `"`}},
		"an unknown token":                  {"X-Emby-Token": {"no-such-token"}},
		"a disabled user's Odin token":      {"Authorization": {signedInApp("Odin", "gone", gone)}},
		"an empty token":                    {"Authorization": {signedInApp("Odin", "mixed", "") + `, Token=""`}},
	} {
		if response, got := askWith(t, path, header); response.StatusCode != http.StatusPartialContent || got != file {
			t.Errorf("%s: %d %q to %q, want the file through Polyfin", name, response.StatusCode, got, response.Header.Get("Location"))
		}
	}
}

// playedPath signs user in as client on device and returns the token,
// the app's Authorization header with it, and the Path PlaybackInfo
// gives for version of item.
func playedPath(t *testing.T, s testServer, user, client, device, item, version string) (token, authorization, path string) {
	t.Helper()
	token = s.signInAs(t, user, signedInApp(client, device, ""))
	authorization = signedInApp(client, device, token)
	status, body := s.call(http.MethodPost, "/Items/"+item+"/PlaybackInfo", authorization, map[string]any{"MediaSourceId": version})
	var info playbackInfoResponse
	if err := json.Unmarshal(body, &info); status != http.StatusOK || err != nil || len(info.MediaSources) != 1 {
		t.Fatalf("%s of %s: playback info: %d %s", client, user, status, body)
	}
	return token, authorization, info.MediaSources[0].Path
}

// Odin's audio player follows a track's redirect as its video player
// does: with its token in a header, the track's Path sends it to the
// source, where a user kept from the source and another app are relayed.
func TestOdinIsSentToATracksSourceWithItsTokenInAHeader(t *testing.T) {
	t.Parallel()
	// An MP3 header: bytes that read as no text, so that a user kept from
	// the source gets them relayed (see namesSource).
	const file = "ID3\x04\x00\x00\x00\x00\x00\x00\xff\xfb track bytes"
	var addon *httptest.Server
	addon = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		track := map[string]any{"id": "t1", "title": "Song", "artist": "Rig", "duration": 10, "format": "mp3"}
		switch path := r.URL.Path; {
		case path == "/manifest.json":
			answer(map[string]any{"id": "org.example.public", "name": "Public", "version": "1.0.0", "resources": []string{"search", "stream", "catalog"},
				"types": []string{"track", "album"}, "catalogs": []any{map[string]string{"id": "albums", "type": "album", "name": "Public Albums"}}})
		case path == "/catalog/albums":
			answer(map[string]any{"items": []any{map[string]any{"id": "one", "title": "Album one", "artist": "Rig"}}})
		case path == "/album/one":
			answer(map[string]any{"id": "one", "title": "Album one", "artist": "Rig", "tracks": []any{track}})
		case path == "/search":
			answer(map[string]any{})
		case strings.HasPrefix(path, "/stream/"):
			answer(map[string]any{"url": "http://" + publicSource + "/tone.mp3", "codec": "mp3", "container": "mp3"})
		case path == "/tone.mp3":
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
	s.user("admin", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	s.user("member", nil)
	token := s.signInAs(t, "admin", signedInApp("Odin", "iphone", ""))
	var views QueryResult
	s.get(t, "/UserViews", token, &views)
	var library string
	for _, view := range views.Items {
		if view.Name == "Public Albums" {
			library = view.Id
		}
	}
	song := albumSongs(t, s, token, library, "one")[0].Id
	for i, c := range []struct {
		name, user, client, header string
		sentToSource               bool
	}{
		{"Odin", "admin", "Odin", "Authorization", true},
		{"Odin, X-Emby-Token alone", "admin", "Odin", "X-Emby-Token", true},
		{"Odin, its user kept from the source", "member", "Odin", "Authorization", false},
		{"Swiftfin", "admin", "Swiftfin iOS", "Authorization", false},
	} {
		device := fmt.Sprintf("device-%d", i)
		token := s.signInAs(t, c.user, signedInApp(c.client, device, ""))
		authorization := signedInApp(c.client, device, token)
		status, body := s.call(http.MethodPost, "/Items/"+song+"/PlaybackInfo", authorization, map[string]any{"DeviceProfile": mp3Profile})
		var info playbackInfoResponse
		if err := json.Unmarshal(body, &info); status != http.StatusOK || err != nil || len(info.MediaSources) != 1 || !info.MediaSources[0].SupportsDirectPlay {
			t.Fatalf("%s: playback info: %d %s", c.name, status, body)
		}
		value := authorization
		if c.header == "X-Emby-Token" {
			value = token
		}
		response, got := askWith(t, info.MediaSources[0].Path, http.Header{c.header: {value}})
		switch {
		case c.sentToSource && (response.StatusCode != http.StatusFound || response.Header.Get("Location") != "http://"+publicSource+"/tone.mp3"):
			t.Errorf("%s: %d to %q, want a redirection to the source", c.name, response.StatusCode, response.Header.Get("Location"))
		case !c.sentToSource && (response.StatusCode != http.StatusPartialContent || got != file):
			t.Errorf("%s: %d %q to %q, want the track through Polyfin", c.name, response.StatusCode, got, response.Header.Get("Location"))
		}
	}
}
