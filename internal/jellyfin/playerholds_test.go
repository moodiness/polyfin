package jellyfin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
)

// A movie an Xtream app plays through Polyfin, as DLNA devices and
// Stremio apps play theirs, holds its source's connection while it is
// served: once the app read it, another user's stream finds the
// account's one connection free.
func TestAPlayersStreamLeavesItsSourcesConnectionFree(t *testing.T) {
	t.Parallel()
	ffmpeg, file := vodFile(t, "movie.mp4")
	s := newProbingServer(t, 10, filepath.Join(filepath.Dir(ffmpeg), "ffprobe"))
	s.setting(t, func(settings *accounts.Settings) { settings.IptvPlaylists = true })
	viewer := s.user("viewer", func(c *accounts.UserChanges) { c.IptvPlaylists, c.UseSharedAddons = new(true), new(true) })
	other := s.user("other", nil)
	s.handler.Playback.LiveSources(s.iptv.Connections, nil)
	on, off := true, false
	box, err := s.iptv.Add(t.Context(), addons.Shared(), iptv.NewSource{Name: "Box", Account: iptv.Account{Kind: addons.KindXtream,
		Server: countedXtream(t, func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, file) }), Username: "user",
		Password: "secret"}, Options: &iptv.OptionsPatch{LiveTv: &off, Movies: &on}}, false)
	if err != nil {
		t.Fatal(err)
	}
	link, password, err := s.store.CreateAppLink(t.Context(), viewer.ID, accounts.AppLinkXtream, "viewer's TV")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	xtream := s.handler.XtreamAPI()
	for _, path := range []string{"/player_api.php", "/movie/"} {
		mux.Handle(path, xtream)
	}
	site := httptest.NewServer(mux)
	t.Cleanup(site.Close)
	var movies []struct {
		ID int64 `json:"stream_id"`
	}
	query := url.Values{"username": {link.UserName}, "password": {password}, "action": {"get_vod_streams"}}
	response, body := getIPTV(t, site.URL+"/player_api.php?"+query.Encode(), nil)
	if response.StatusCode != http.StatusOK || json.Unmarshal(body, &movies) != nil || len(movies) == 0 {
		t.Fatalf("the movies: %d %s", response.StatusCode, body)
	}
	response, body = getIPTV(t, fmt.Sprintf("%s/movie/%s/%s/%d.mp4", site.URL, link.UserName, password, movies[0].ID),
		http.Header{"Range": {"bytes=0-99"}})
	if response.StatusCode != http.StatusPartialContent || len(body) != 100 {
		t.Fatalf("the movie: %d, %d bytes", response.StatusCode, len(body))
	}

	// What reads the movie holds the connection while it reads; past it,
	// nothing does.
	deadline := time.Now().Add(10 * time.Second)
	for {
		release, err := s.handler.Playback.Hold(playback.ForUser(t.Context(), other.ID),
			library.Version{ID: accounts.ID{0xEE}, Item: accounts.ID{0xEF}, HoldsConnection: true, Origin: library.Origin{Addon: box.ID}})
		if err == nil {
			release()
			break
		}
		if !errors.Is(err, playback.ErrSlotsInUse) || time.Now().After(deadline) {
			t.Fatalf("another user's stream once the app's was served: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
