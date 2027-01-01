package admin

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playlistimport"
	"github.com/moodiness/polyfin/internal/playlists"
)

// searchSongs are songs matching finds none of, and a search finds all.
type searchSongs []library.Item

func (searchSongs) LocalSongs(context.Context, accounts.User, func(string, string) bool) ([]library.Item, error) {
	return nil, nil
}

func (searchSongs) AddonSongs(context.Context, accounts.User, string) ([]library.Item, error) {
	return nil, nil
}

func (searchSongs) AddonAlbumSongs(context.Context, accounts.User, string, func(string, string) bool) ([]library.Item, error) {
	return nil, nil
}

func (s searchSongs) SearchMusic(context.Context, accounts.User, string, []library.Kind, int) ([]library.Item, error) {
	return s, nil
}

func (s searchSongs) ItemsOf(_ context.Context, _ accounts.User, ids []accounts.ID, _ []library.Kind) ([]library.Item, error) {
	var found []library.Item
	for _, song := range s {
		if slices.Contains(ids, song.ID) {
			found = append(found, song)
		}
	}
	return found, nil
}

// An entry's song is searched for and picked from Check and save, by the
// user whose import it is or an administrator: the search's words are
// required, and another user reaches nothing.
func TestAPlaylistEntrysSongIsSearchedAndPicked(t *testing.T) {
	t.Parallel()
	found := library.Item{ID: accounts.ID{7}, Kind: library.KindTrack, Name: "Paper Lanterns", Artists: []library.Credit{{Name: "Velmor"}},
		Album: "Night Ferry", Runtime: 215 * time.Second, LocalFolder: true}
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		imports := playlistimport.New(playlistimport.Options{DB: deps.pool, Songs: searchSongs{found}, Playlists: playlists.New(deps.pool),
			Accounts: o.Accounts, Logger: slog.New(slog.DiscardHandler), Version: "test"})
		t.Cleanup(imports.Close)
		o.PlaylistImports = imports
	})
	alex, sam, root := api.signedIn("alex", false), api.signedIn("sam", false), api.signedIn("root", true)
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, api.url+"/admin/api/account/playlist-imports/file?name=mix.csv",
		strings.NewReader("Title,Artist\nPapr Lantrns,Velmor\n"))
	response, err := alex.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var imp struct {
		ID string `json:"id"`
	}
	err = json.NewDecoder(response.Body).Decode(&imp)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusCreated {
		t.Fatalf("import: %d %v", response.StatusCode, err)
	}
	base := "/account/playlist-imports/" + imp.ID
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		_, body, _ := alex.call(http.MethodGet, base, nil)
		if state, _ := body["import"].(map[string]any)["state"].(string); state == "ready" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("import %v", body)
		}
	}

	search := func(b browser, term string) (int, map[string]any) {
		t.Helper()
		status, body, _ := b.call(http.MethodGet, base+"/entries/0/songs?"+url.Values{"q": {term}}.Encode(), nil)
		return status, body
	}
	for _, term := range []string{"", "  ", strings.Repeat("a", playlistimport.MaxSearchLength+1)} {
		if status, body := search(alex, term); status != http.StatusBadRequest {
			t.Errorf("search %q: %d %v", term, status, body)
		}
	}
	for _, position := range []string{"-1", "1", "2147483648"} {
		entry := base + "/entries/" + position
		if status, _, _ := alex.call(http.MethodGet, entry+"/songs?q=Velmor", nil); status != http.StatusNotFound {
			t.Errorf("search missing entry %s: %d", position, status)
		}
		if status, _, _ := alex.call(http.MethodPut, entry, map[string]bool{"leftOut": true}); status != http.StatusNotFound {
			t.Errorf("skip missing entry %s: %d", position, status)
		}
	}
	if status, body := search(sam, "Velmor"); status != http.StatusNotFound {
		t.Errorf("another user's search: %d %v", status, body)
	}
	for _, b := range []browser{alex, root} {
		status, body := search(b, "Velmor Paper Lanterns")
		songs, _ := body["songs"].([]any)
		if status != http.StatusOK || len(songs) != 1 {
			t.Fatalf("search: %d %v", status, body)
		}
		if song := songs[0].(map[string]any); song["id"] != found.ID.String() || song["title"] != "Paper Lanterns" ||
			song["artist"] != "Velmor" || song["local"] != true || song["match"] != "searched" {
			t.Errorf("song found %v", song)
		}
	}
	status, entry, _ := alex.call(http.MethodPut, base+"/entries/0", map[string]string{"itemId": found.ID.String()})
	candidates, _ := entry["candidates"].([]any)
	if status != http.StatusOK || entry["choice"] != "picked" || entry["itemId"] != found.ID.String() || len(candidates) != 1 ||
		candidates[0].(map[string]any)["match"] != "searched" {
		t.Errorf("the song found picked: %d %v", status, entry)
	}
	if status, body, _ := alex.call(http.MethodPut, base+"/entries/0", map[string]string{"itemId": accounts.ID{9}.String()}); status != http.StatusNotFound {
		t.Errorf("a song no search finds picked: %d %v", status, body)
	}
}
