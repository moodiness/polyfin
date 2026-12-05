package jellyfin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/stremio"
)

// countedXtream is an Xtream account (user / secret) of one connection
// with two movies, both the catalog's, whose files serve answers.
func countedXtream(t *testing.T, serve http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if strings.HasPrefix(r.URL.Path, "/movie/user/secret/") {
			serve(w, r)
			return
		}
		if r.URL.Path != "/player_api.php" || query.Get("username") != "user" || query.Get("password") != "secret" {
			http.NotFound(w, r)
			return
		}
		var answer any
		switch query.Get("action") {
		case "":
			answer = map[string]any{"user_info": map[string]any{"auth": 1, "allowed_output_formats": []string{"ts"}, "max_connections": "1"}}
		case "get_vod_categories":
			answer = []any{map[string]any{"category_id": "1", "category_name": "Movies"}}
		case "get_vod_streams":
			answer = []any{
				map[string]any{"stream_id": 51, "name": "EN - Mesa (2021) 4K", "category_id": "1", "tmdb": "434343", "container_extension": "mp4"},
				map[string]any{"stream_id": 52, "name": "EN - Orb (2001) 4K", "category_id": "1", "tmdb": "2000", "container_extension": "mp4"},
			}
		default:
			answer = []any{}
		}
		_ = json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// On an Xtream account of one connection, a movie's copy plays while the
// account has room. Once another user's play takes the connection, the
// copy steps aside: the title plays its other version, and the copy is
// not offered; a title the account alone offers tells the user that no
// stream suits. Once the connection is free, that title plays.
func TestACopyStepsAsideWhenItsAccountHasNoConnectionFree(t *testing.T) {
	t.Parallel()
	ffmpeg, file := vodFile(t, "movie.mp4")
	s := newProbingServer(t, 10, filepath.Join(filepath.Dir(ffmpeg), "ffprobe"))
	member := s.user("member", nil)
	other := s.user("other", nil)
	s.handler.Playback.LiveSources(s.iptv.Connections, nil)
	token := s.signIn("member", "tv")
	mesa := stremio.Meta{ID: "tt5000", Type: "movie", Name: "Mesa", ReleaseInfo: "2021", TmdbID: "434343"}
	orb := stremio.Meta{ID: "tt6000", Type: "movie", Name: "Orb", ReleaseInfo: "2001", TmdbID: "2000"}
	var addonURL string
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "catalog", Name: "Catalog", Version: "1", Types: []string{"movie"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}, {Name: "stream"}}, IDPrefixes: []string{"tt"},
				Catalogs: []stremio.Catalog{{Type: "movie", ID: "top", Name: "Top"}}})
		case "/catalog/movie/top.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{mesa, orb}})
		case "/meta/movie/tt5000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": mesa})
		case "/meta/movie/tt6000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": orb})
		case "/stream/movie/tt5000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"streams": []stremio.Stream{{Name: "Catalog 1080p", URL: addonURL + "/files/mesa.mp4"}}})
		case "/stream/movie/tt6000.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"streams": []stremio.Stream{}})
		case "/files/mesa.mp4":
			http.ServeFile(w, r, file)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(addon.Close)
	addonURL = addon.URL
	// The account first: its copies come before the addon's versions.
	on, off := true, false
	box, err := s.iptv.Add(t.Context(), addons.Shared(), iptv.NewSource{Name: "Box", Account: iptv.Account{Kind: addons.KindXtream,
		Server: countedXtream(t, func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, file) }), Username: "user",
		Password: "secret"}, Options: &iptv.OptionsPatch{LiveTv: &off, Movies: &on,
		LibraryVersions: &on}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.addons.Install(t.Context(), addons.Shared(), addon.URL+"/manifest.json", false); err != nil {
		t.Fatal(err)
	}
	var views, top QueryResult
	s.get(t, "/UserViews", token, &views)
	for _, view := range views.Items {
		if view.Name == "Top" {
			s.get(t, "/Items?ParentId="+view.Id, token, &top)
		}
	}
	titles := map[string]string{}
	for _, item := range top.Items {
		titles[item.Name] = item.Id
	}
	if titles["Mesa"] == "" || titles["Orb"] == "" {
		t.Fatalf("the catalog's titles: %v", titles)
	}
	play := func(title string) (playbackInfoResponse, noCompatibleStream) {
		t.Helper()
		status, data := s.call(http.MethodPost, "/Items/"+titles[title]+"/PlaybackInfo", app("tv", token),
			map[string]any{"UserId": member.ID.String(), "DeviceProfile": deviceProfile(t, "jellyfin-web-chrome")})
		var info playbackInfoResponse
		var refused noCompatibleStream
		if status != http.StatusOK || json.Unmarshal(data, &info) != nil || json.Unmarshal(data, &refused) != nil {
			t.Fatalf("PlaybackInfo of %s: %d %s", title, status, data)
		}
		return info, refused
	}
	copied := func(info playbackInfoResponse) []bool {
		var copies []bool
		for _, source := range info.MediaSources {
			copies = append(copies, strings.HasPrefix(source.Name, "Box"))
		}
		return copies
	}

	// With room, the copy, which comes first, plays.
	info, _ := play("Mesa")
	if got := copied(info); len(got) != 2 || !got[0] || got[1] {
		t.Fatalf("with room, the copies among the sources: %v", got)
	}

	// Another user's play takes the account's connection.
	release, err := s.handler.Playback.Hold(playback.ForUser(t.Context(), other.ID),
		library.Version{ID: accounts.ID{0xEE}, Item: accounts.ID{0xEF}, HoldsConnection: true, Origin: library.Origin{Addon: box.ID}})
	if err != nil {
		t.Fatal(err)
	}
	info, _ = play("Mesa")
	if got := copied(info); len(got) != 1 || got[0] {
		t.Errorf("without room, the copies among the sources: %v", got)
	}
	if info, refused := play("Orb"); len(info.MediaSources) != 0 || refused.ErrorCode != "NoCompatibleStream" {
		t.Errorf("a title of the account alone without room: %+v", refused)
	}

	// The connection free again, the account's title plays.
	release()
	if info, _ := play("Orb"); len(info.MediaSources) != 1 || !copied(info)[0] {
		t.Errorf("a title of the account alone with room: %v", copied(info))
	}
}

// A stream an app asks for without PlaybackInfo holds the account's
// connection for its user: once that user paused the movie on every
// device, their next stream of the account closes it, and another
// user's does not.
func TestAStreamRequestHoldsTheConnectionForItsUser(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	member := s.user("member", nil)
	other := s.user("other", nil)
	s.handler.Playback.LiveSources(s.iptv.Connections, nil)
	token := s.signIn("member", "tv")
	// The provider sends the file slowly, without end: the stream stays
	// in use while the app holds it.
	provider := countedXtream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		chunk := make([]byte, 64<<10)
		for {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	})
	on, off := true, false
	box, err := s.iptv.Add(t.Context(), addons.Shared(), iptv.NewSource{Name: "Box", Account: iptv.Account{Kind: addons.KindXtream,
		Server: provider, Username: "user", Password: "secret"}, Options: &iptv.OptionsPatch{LiveTv: &off, Movies: &on}}, false)
	if err != nil {
		t.Fatal(err)
	}
	var movies QueryResult
	s.get(t, "/Items?ParentId="+s.viewsByType(t, token)["movies"], token, &movies)
	if len(movies.Items) == 0 {
		t.Fatal("no movie")
	}
	id, _ := parseGUID(movies.Items[0].Id)
	versions, err := s.library.Versions(t.Context(), member, id)
	if err != nil || len(versions) != 1 || !versions[0].HoldsConnection {
		t.Fatalf("the movie's versions: %+v %v", versions, err)
	}
	response, err := testClient.Get(s.url + "/Videos/" + movies.Items[0].Id + "/stream?static=true&mediaSourceId=" + versions[0].ID.String() +
		"&ApiKey=" + token)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if _, err := io.ReadFull(response.Body, make([]byte, 1024)); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("the stream: %d %v", response.StatusCode, err)
	}
	if status, data := s.call(http.MethodPost, "/Sessions/Playing", app("tv", token), map[string]any{"ItemId": movies.Items[0].Id,
		"MediaSourceId": versions[0].ID.String(), "PositionTicks": 0, "PlayMethod": "DirectPlay", "IsPaused": true}); status != http.StatusNoContent {
		t.Fatalf("the pause: %d %s", status, data)
	}
	next := func(user accounts.ID, n byte) error {
		release, err := s.handler.Playback.Hold(playback.ForUser(t.Context(), user),
			library.Version{ID: accounts.ID{0xEE, n}, Item: accounts.ID{0xEF, n}, HoldsConnection: true, Origin: library.Origin{Addon: box.ID}})
		if err == nil {
			release()
		}
		return err
	}
	if err := next(other.ID, 1); !errors.Is(err, playback.ErrSlotsInUse) {
		t.Errorf("another user's stream while the movie is paused: %v, want refused", err)
	}
	if err := next(member.ID, 2); err != nil {
		t.Errorf("the user's next stream while the movie is paused: %v", err)
	}
}
