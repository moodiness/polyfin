package jellyfin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
)

// A guest's play, once planned, leaves its version's source connection
// to what reads the version: on an Xtream account of one connection,
// another user's stream finds the connection free once the first bytes
// the plan reads ahead are read, as it does after a PlaybackInfo.
func TestAGuestsPlanLeavesItsSourcesConnectionFree(t *testing.T) {
	t.Parallel()
	ffmpeg, file := vodFile(t, "movie.mp4")
	s := newProbingServer(t, 10, filepath.Join(filepath.Dir(ffmpeg), "ffprobe"))
	sharer := s.user("sharer", nil)
	other := s.user("other", nil)
	s.handler.Playback.LiveSources(s.iptv.Connections, nil)
	s.setting(t, func(settings *accounts.Settings) { settings.ShareLinks = true })
	s.limit(t, sharer, func(c *accounts.UserChanges) { c.CanShare = new(true) })
	token := s.signIn("sharer", "tv")
	on, off := true, false
	box, err := s.iptv.Add(t.Context(), addons.Shared(), iptv.NewSource{Name: "Box", Account: iptv.Account{Kind: addons.KindXtream,
		Server: countedXtream(t, func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, file) }), Username: "user",
		Password: "secret"}, Options: &iptv.OptionsPatch{LiveTv: &off, Movies: &on}}, false)
	if err != nil {
		t.Fatal(err)
	}
	var movies QueryResult
	s.get(t, "/Items?ParentId="+s.viewsByType(t, token)["movies"], token, &movies)
	if len(movies.Items) == 0 {
		t.Fatal("no movie")
	}
	item, _ := accounts.ParseID(movies.Items[0].Id)
	_, link, err := s.store.CreateShareLink(t.Context(), accounts.NewShareLink{User: sharer.ID, Item: item, Kind: accounts.ShareMovie,
		Title: movies.Items[0].Name, Expiry: accounts.DefaultShareLinkExpiry, MaxViewers: 2})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/share/", s.handler.Share())
	site := httptest.NewServer(mux)
	t.Cleanup(site.Close)

	// Twice: a guest who starts again plans again.
	for range 2 {
		request, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, site.URL+"/share/"+link+"/play", nil)
		response, err := noRedirects.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		var answer struct{ Session, Error string }
		if response.StatusCode != http.StatusOK || json.Unmarshal(body, &answer) != nil || answer.Session == "" {
			t.Fatalf("the guest's play: %d %s", response.StatusCode, body)
		}
	}

	// The plan's first bytes read ahead hold the connection while they are
	// read; past them, nothing does.
	deadline := time.Now().Add(10 * time.Second)
	for {
		release, err := s.handler.Playback.Hold(playback.ForUser(t.Context(), other.ID),
			library.Version{ID: accounts.ID{0xEE}, Item: accounts.ID{0xEF}, HoldsConnection: true, Origin: library.Origin{Addon: box.ID}})
		if err == nil {
			release()
			return
		}
		if !errors.Is(err, playback.ErrSlotsInUse) || time.Now().After(deadline) {
			t.Fatalf("another user's stream once the guest's play is planned: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
