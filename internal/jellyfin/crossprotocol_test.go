package jellyfin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/source"
	"github.com/moodiness/polyfin/internal/stremio"
)

// dalvikAgent is the User-Agent of Android's HttpURLConnection, which the
// players on Android's default HTTP stack send, with no Authorization.
const dalvikAgent = "Dalvik/2.1.0 (Linux; U; Android 12; Pixel Build/SP1A.210812.016)"

// androidTVClient is the Authorization header of an Android TV Jellyfin
// client whose video player is on Android's default HTTP stack.
func androidTVClient(token string) string {
	header := `MediaBrowser Client="Android TV client", Device="Pixel Tablet", DeviceId="tv-1536", Version="1.1.2"`
	if token != "" {
		header += `, Token="` + token + `"`
	}
	return header
}

// securelyReached serves the https requests for publicSource from the
// TLS server secure, with a client that trusts it.
type securelyReached struct {
	source.Opener
	secure *httptest.Server
}

func (o securelyReached) Open(ctx context.Context, method, target string, header http.Header, confined bool) (*http.Response, error) {
	parsed, err := url.Parse(target)
	if err != nil || parsed.Scheme != "https" || parsed.Host != publicSource {
		return o.Opener.Open(ctx, method, target, header, confined)
	}
	request, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return nil, err
	}
	request.Header = header.Clone()
	// The local TLS server stands in for publicSource. Reporting its
	// address as a redirect would make later ranges bypass this opener.
	local := request.Clone(ctx)
	local.URL.Host = strings.TrimPrefix(o.secure.URL, "https://")
	response, err := o.secure.Client().Do(local)
	if err == nil {
		response.Request = request
	}
	return response, err
}

// httpsSourceServer is a server whose one addon, the server's, lists one
// movie streamed from https://publicSource, served from a TLS server with
// file. It returns the server and the stream's address.
func httpsSourceServer(t *testing.T, file string) (s testServer, stream string) {
	t.Helper()
	return httpsSourceWithHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(file))
	}))
}

func httpsSourceWithHandler(t *testing.T, handler http.Handler) (s testServer, stream string) {
	t.Helper()
	secure := httptest.NewTLSServer(handler)
	t.Cleanup(secure.Close)
	stream = "https://" + publicSource + "/files/secure.mp4"
	meta := stremio.Meta{ID: "tt1536", Type: "movie", Name: "Secure", Runtime: "2h", Year: "2010", Released: "2010-01-01T00:00:00.000Z"}
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.EscapedPath(); {
		case path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "secure", Name: "Secure", Version: "1", Types: []string{"movie"}, IDPrefixes: []string{"tt"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}, {Name: "stream"}},
				Catalogs:  []stremio.Catalog{{Type: "movie", ID: "top", Name: "Top"}}})
		case strings.HasPrefix(path, "/catalog/movie/top"):
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{meta}})
		case path == "/meta/movie/tt1536.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": meta})
		case path == "/stream/movie/tt1536.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"streams": []stremio.Stream{
				{Name: "Secure", URL: stream, BehaviorHints: stremio.StreamBehavior{Filename: "Secure.mp4"}},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(addon.Close)
	s = newServerReaching(t, 10, "ffprobe-not-installed", func(o source.Opener) source.Opener { return securelyReached{Opener: o, secure: secure} })
	if _, err := s.addons.Install(t.Context(), addons.Shared(), addon.URL+"/manifest.json", false); err != nil {
		t.Fatal(err)
	}
	s.setting(t, func(settings *accounts.Settings) { settings.SyncAddonSubtitles = false })
	return s, stream
}

// Players on Android's default HTTP stack never follow a redirect from
// http to https (#1536): an Android TV Jellyfin client's video player
// reaching Polyfin over http gets an https source through Polyfin, where
// browsers and players reaching Polyfin over https can still be sent
// to the source for a full file.
func TestPlayersThatRefuseCrossProtocolRedirectsGetTheSourceThroughPolyfin(t *testing.T) {
	t.Parallel()
	const file = "\x00\x00\x00\x18ftypmp42 media bytes of the secure source"
	s, stream := httpsSourceServer(t, file)
	// The administrator, owner of the server's addon, is sent to its
	// source by default.
	administrator := s.user("admin", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	token := s.signInAs(t, "admin", androidTVClient(""))
	var views, page QueryResult
	s.get(t, "/UserViews", token, &views)
	s.get(t, "/Items?ParentId="+views.Items[0].Id, token, &page)
	if len(page.Items) != 1 {
		t.Fatalf("items: %+v", page.Items)
	}
	movie := page.Items[0].Id
	s.listed(t, administrator, movie)
	id, _ := accounts.ParseID(movie)
	versions, err := s.library.Versions(t.Context(), administrator, id)
	if err != nil || len(versions) != 1 {
		t.Fatalf("versions: %+v %v", versions, err)
	}
	playbackSetup{testServer: s, user: administrator}.analyzed(t, versions[0], "h264-aac-mp4")

	answer := s.androidPlaybackInfo(t, androidTVClient(token), movie, "", "android-tv-exoplayer", 0)
	path := answer.MediaSources[0].Path
	if !answer.MediaSources[0].IsRemote || !strings.HasPrefix(path, s.url+"/Videos/") {
		t.Fatalf("the source: %+v", answer.MediaSources[0])
	}
	ask := func(header http.Header) (*http.Response, string) {
		t.Helper()
		request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		for name, values := range header {
			request.Header[name] = values
		}
		response, err := noRedirects.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = response.Body.Close() }()
		body, _ := io.ReadAll(response.Body)
		return response, string(body)
	}
	// The video player: relayed.
	for _, agent := range []string{dalvikAgent, "Java/17.0.2"} {
		response, body := ask(http.Header{"User-Agent": {agent}})
		if (response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent) || body != file {
			t.Errorf("%s over http: %d to %q, %d bytes, want the source relayed", agent, response.StatusCode, response.Header.Get("Location"), len(body))
		}
	}
	// A browser, and the player over https: sent to the source.
	for name, header := range map[string]http.Header{
		"a browser":                 {"User-Agent": {"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"}},
		"an OkHttp player":          {"User-Agent": {"okhttp/4.12.0"}},
		"the video player on https": {"User-Agent": {dalvikAgent}, "X-Forwarded-Proto": {"https"}},
	} {
		if response, _ := ask(header); response.StatusCode != http.StatusFound || response.Header.Get("Location") != stream {
			t.Errorf("%s: %d to %q, want a 302 to the source", name, response.StatusCode, response.Header.Get("Location"))
		}
	}
}

// The rule that decides the relay of the video, live channel and audio
// stream routes alike (see mustRelay): an https source is relayed over
// http to a player that refuses redirects across protocols, known by its
// client name or by its request's User-Agent, and to no other; an http
// stream its addon marks as not ready for the web is relayed to
// jellyfin-web over https, and to no other app.
func TestMustRelayOnlyPlayersThatRefuseCrossProtocolRedirects(t *testing.T) {
	t.Parallel()
	secure, plain := library.Version{URL: "https://" + publicSource + "/a.mp4"}, library.Version{URL: "http://" + publicSource + "/a.mp4"}
	notWebReady := library.Version{URL: "http://" + publicSource + "/a.mkv", NotWebReady: true}
	notWebReadyTLS := library.Version{URL: "https://" + publicSource + "/a.mkv", NotWebReady: true}
	for _, c := range []struct {
		name, client, agent, proto string
		version                    library.Version
		want                       bool
	}{
		{"Android's default HTTP stack", "", dalvikAgent, "", secure, true},
		{"the JDK's", "", "Java/17.0.2", "", secure, true},
		{"Findroid", "Findroid", "okhttp/4.12.0", "", secure, true},
		{"an http source", "", dalvikAgent, "", plain, false},
		{"over https", "", dalvikAgent, "https", secure, false},
		{"Findroid over https", "Findroid", "", "https", secure, false},
		{"a browser", "Jellyfin Web", "Mozilla/5.0 (X11; Linux x86_64) Chrome/131.0", "", secure, false},
		{"an OkHttp player", "Android TV client", "okhttp/4.12.0", "", secure, false},
		{"jellyfin-web, a stream not ready for the web", "Jellyfin Web", "Mozilla/5.0 (X11; Linux x86_64) Chrome/131.0", "https", notWebReady, true},
		{"jellyfin-web over http, a stream not ready for the web", "Jellyfin Web", "Mozilla/5.0 (X11; Linux x86_64) Chrome/131.0", "", notWebReady, false},
		{"jellyfin-web, an https stream not ready for the web", "Jellyfin Web", "Mozilla/5.0 (X11; Linux x86_64) Chrome/131.0", "https", notWebReadyTLS, false},
		{"another app, a stream not ready for the web", "Android TV client", "okhttp/4.12.0", "", notWebReady, false},
	} {
		request := httptest.NewRequest(http.MethodGet, "http://polyfin.test/Videos/x/stream", nil)
		request.Header.Set("User-Agent", c.agent)
		if c.proto != "" {
			request.Header.Set("X-Forwarded-Proto", c.proto)
		}
		request = request.WithContext(context.WithValue(request.Context(), callerKey{}, caller{Device: accounts.Device{Client: c.client}}))
		if got := mustRelay(request, c.version); got != c.want {
			t.Errorf("%s: relayed %v, want %v", c.name, got, c.want)
		}
	}
}

// A player behind an HTTPS reverse proxy must receive the requested
// bytes on a seek, including after stopping, reading the resume point
// from the title and asking for a fresh PlaybackInfo.
func TestAndroidHTTPSSeekAndResume(t *testing.T) {
	t.Parallel()
	const file = "\x00\x00\x00\x18ftypmp42abcdefghijklmnopqrstuv"
	s, stream := httpsSourceServer(t, file)
	for i, client := range []string{"Jellyfin Android TV", "Moonfin"} {
		name := strings.ReplaceAll(client, " ", "")
		u := s.user(name, func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
		header := func(token string) string {
			return strings.Replace(strings.Replace(androidTVClient(token), "Android TV client", client, 1), "tv-1536", name, 1)
		}
		token := s.signInAs(t, name, header(""))
		var views, page QueryResult
		s.get(t, "/UserViews", token, &views)
		s.get(t, "/Items?ParentId="+views.Items[0].Id, token, &page)
		movie := page.Items[0].Id
		id, err := accounts.ParseID(movie)
		if err != nil {
			t.Fatal(err)
		}
		s.listed(t, u, movie)
		versions, err := s.library.Versions(t.Context(), u, id)
		if err != nil || len(versions) != 1 {
			t.Fatal(err)
		}
		if i == 0 {
			// Match the movie's runtime. Short clips have no resume point.
			analysis := clipAnalysis(t, "h264-aac-mp4")
			analysis.Duration = 2 * time.Hour
			s.storeAnalysis(t, versions[0], analysis)
		}
		var start time.Duration
		for attempt := range 2 {
			answer := s.androidPlaybackInfo(t, header(token), movie, "", "android-tv-exoplayer", start)
			source := answer.MediaSources[0]
			if source.ETag != versions[0].ID.String() {
				t.Fatalf("%s resumed another version", client)
			}
			for _, seek := range []struct{ header, want string }{{"bytes=21-24", file[21:25]}, {"bytes=12-", file[12:]}} {
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, source.Path, nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("X-Forwarded-Proto", "https")
				agent := dalvikAgent
				if start > 0 {
					agent = "okhttp/4.12.0"
				}
				req.Header.Set("User-Agent", agent)
				req.Header.Set("Range", seek.header)
				resp, err := noRedirects.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				got, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				if err != nil || resp.StatusCode != 206 || resp.Header.Get("Content-Range") == "" || string(got) != seek.want {
					t.Errorf("%s %s start %v: code %d, range %s, len %d, error %v", client, seek.header, start, resp.StatusCode, resp.Header.Get("Content-Range"), len(got), err)
				}
				// The same signed URL now follows the owner's source policy,
				// including on a fresh play session at the saved position.
				s.setting(t, func(settings *accounts.Settings) { settings.RedirectAndroidRanges = true })
				direct, err := noRedirects.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				direct.Body.Close()
				if direct.StatusCode != http.StatusFound || direct.Header.Get("Location") != stream {
					t.Errorf("%s %s start %v: expected a redirect, got %d", client, seek.header, start, direct.StatusCode)
				}
				s.setting(t, func(settings *accounts.Settings) { settings.RedirectAndroidRanges = false })
			}
			if attempt == 0 {
				const stop = 7 * time.Minute
				report := map[string]any{"ItemId": movie, "MediaSourceId": source.Id, "PlaySessionId": answer.PlaySessionId,
					"PlayMethod": "DirectPlay", "PositionTicks": 0}
				for _, path := range []string{"/Sessions/Playing", "/Sessions/Playing/Progress", "/Sessions/Playing/Stopped"} {
					if status, _ := s.call(http.MethodPost, path, header(token), report); status != http.StatusNoContent {
						t.Fatalf("%s %s: %d", client, path, status)
					}
					report["PositionTicks"] = ticks(stop)
				}
				var details BaseItemDto
				s.get(t, "/Users/"+u.ID.String()+"/Items/"+movie, token, &details)
				start = time.Duration(details.UserData.PlaybackPositionTicks) * 100
				if start != stop {
					t.Fatalf("%s resume point %v, want %v", client, start, stop)
				}
			}
		}
	}
}

// An origin that ignores Range is why this is opt-in. The default must
// still supply the right bytes. Even with redirects enabled, the server
// keeps enforcing the source policy, token handling and protocol checks.
//
//nolint:paralleltest,tparallel // subtests change one server's policy while reusing the same signed URLs
func TestAndroidRangeRedirectsRespectSourcePolicy(t *testing.T) {
	t.Parallel()
	const file = "\x00\x00\x00\x18ftypmp42abcdefghijklmnopqrstuv"
	s, stream := httpsSourceWithHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Del("Range")
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(file))
	}))
	owner := s.user("admin", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	member := s.user("member", nil)
	token := s.signInAs(t, "admin", androidTVClient(""))
	var views, page QueryResult
	s.get(t, "/UserViews", token, &views)
	s.get(t, "/Items?ParentId="+views.Items[0].Id, token, &page)
	movie := page.Items[0].Id
	s.listed(t, owner, movie)
	s.listed(t, member, movie)
	id, _ := accounts.ParseID(movie)
	versions, err := s.library.Versions(t.Context(), owner, id)
	if err != nil || len(versions) != 1 {
		t.Fatalf("versions: %d, error %v", len(versions), err)
	}
	version := versions[0]
	playbackSetup{testServer: s, user: owner}.analyzed(t, version, "h264-aac-mp4")
	tvToken, auth, own := playedPath(t, s, "admin", "Jellyfin Android TV", "tv", movie, version.ID.String())
	_, _, other := playedPath(t, s, "member", "Moonfin", "other", movie, version.ID.String())
	device, err := accounts.ParseID(deviceOf(t, s, tvToken))
	if err != nil {
		t.Fatal(err)
	}
	grant := s.handler.grant(playback.Grant{Version: version.ID, User: owner.ID, Device: device, Relay: true})
	forced := s.url + "/Videos/" + movie + "/stream.mp4?" + url.Values{grantParameter: {grant}}.Encode()
	const ua = "AndroidXMedia3/1.5.0 (ExoPlayer)"
	for _, tc := range []struct {
		name, path, mode, agent            string
		optIn, overHTTP, withToken, direct bool
	}{
		{name: "default even for everyone", path: own, mode: "everyone", agent: ua},
		{name: "owner", path: own, mode: "owners", agent: ua, optIn: true, direct: true},
		{name: "other viewer", path: other, mode: "owners", agent: "okhttp/4.12.0", optIn: true},
		{name: "other viewer allowed", path: other, mode: "everyone", agent: "okhttp/4.12.0", optIn: true, direct: true},
		{name: "no one", path: own, mode: "none", agent: "Moonfin", optIn: true},
		{name: "header token", path: own, mode: "everyone", agent: ua, optIn: true, withToken: true},
		{name: "relay grant", path: forced, mode: "everyone", agent: ua, optIn: true},
		{name: "cross protocol", path: own, mode: "everyone", agent: dalvikAgent, optIn: true, overHTTP: true},
		{name: "back to relay", path: own, mode: "owners", agent: "okhttp/4.12.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.setting(t, func(settings *accounts.Settings) {
				settings.SendToSource = tc.mode
				settings.RedirectAndroidRanges = tc.optIn
			})
			r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Range", "bytes=21-24")
			r.Header.Set("User-Agent", tc.agent)
			if !tc.overHTTP {
				r.Header.Set("X-Forwarded-Proto", "https")
			}
			if tc.withToken {
				r.Header.Set("Authorization", auth)
			}
			resp, err := noRedirects.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if tc.direct {
				if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != stream {
					t.Errorf("expected a direct redirect, got %d", resp.StatusCode)
				}
				return
			}
			body, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != http.StatusPartialContent || resp.Header.Get("Location") != "" || string(body) != file[21:25] {
				t.Errorf("expected the requested bytes through Polyfin, got %d, %d bytes, error %v", resp.StatusCode, len(body), err)
			}
		})
	}
}
