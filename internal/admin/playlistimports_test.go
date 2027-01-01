package admin

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playlistimport"
	"github.com/moodiness/polyfin/internal/playlists"
)

// newPlaylistImportsAPI serves the admin API with playlist imports, and a
// Spotify app saved; configure, if any, completes the settings.
func newPlaylistImportsAPI(t *testing.T, client *http.Client, configure func(*accounts.Settings)) testAPI {
	t.Helper()
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		logger := slog.New(slog.DiscardHandler)
		imports := playlistimport.New(playlistimport.Options{DB: deps.pool, Playlists: playlists.New(deps.pool), Accounts: o.Accounts,
			Songs: library.New(deps.pool, deps.addons, deps.client, logger, o.Accounts.Settings), Logger: logger, Version: "test", Client: client})
		t.Cleanup(imports.Close)
		o.PlaylistImports = imports
	})
	settings := api.store.Settings()
	settings.SpotifyClientID = "app"
	if configure != nil {
		configure(&settings)
	}
	if _, err := api.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	return api
}

// Two browsers use the same server. Only the owner sees the preview or
// can save it. A file cannot be followed, and deleting the import leaves
// the saved playlist in place.
func TestPlaylistFileImportFromPreviewToDeletion(t *testing.T) {
	t.Parallel()
	api := newPlaylistImportsAPI(t, nil, nil)
	owner, other := api.signedIn("alex", false), api.signedIn("sam", false)
	const base = "/account/playlist-imports"
	const csv = "Title,Artist\nFirst,North\nSecond,South\n"
	response, err := owner.client.Post(api.url+"/admin/api"+base+"/file?name=Two.csv", "text/csv", strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var imp playlistImportJSON
	if err := json.NewDecoder(response.Body).Decode(&imp); err != nil || response.StatusCode != http.StatusCreated || imp.ID == "" {
		t.Fatalf("upload: %d %+v %v", response.StatusCode, imp, err)
	}
	path := base + "/" + imp.ID
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		status, preview, _ := owner.call(http.MethodGet, path+"?offset=1&limit=1", nil)
		current, _ := preview["import"].(map[string]any)
		if status != http.StatusOK || current["state"] == "failed" || time.Now().After(deadline) {
			t.Fatalf("preview: %d %v", status, preview)
		}
		if current["state"] == "ready" {
			rows, _ := preview["entries"].([]any)
			if preview["total"] != float64(2) || len(rows) != 1 || rows[0].(map[string]any)["title"] != "Second" {
				t.Fatalf("second page: %v", preview)
			}
			break
		}
	}
	for _, step := range []struct{ method, suffix string }{
		{http.MethodGet, ""}, {http.MethodPost, "/save"}, {http.MethodPut, "/follow"}, {http.MethodDelete, ""},
	} {
		if status, _, _ := other.call(step.method, path+step.suffix, map[string]string{}); status != http.StatusNotFound {
			t.Errorf("another account's %s %s: %d", step.method, step.suffix, status)
		}
	}
	name := map[string]string{"name": "Private playlist"}
	status, saved, _ := owner.call(http.MethodPost, path+"/save", name)
	id, _ := saved["playlistId"].(string)
	if status != http.StatusOK || saved["state"] != "saved" || id == "" {
		t.Fatalf("save: %d %v", status, saved)
	}
	if status, _, _ := owner.call(http.MethodPost, path+"/save", name); status != http.StatusConflict {
		t.Errorf("saving twice: %d", status)
	}
	if status, _, _ := owner.call(http.MethodPut, path+"/follow", map[string]string{"follow": "daily"}); status != http.StatusConflict {
		t.Errorf("following a file: %d", status)
	}
	if status, _, _ := owner.call(http.MethodDelete, path, nil); status != http.StatusNoContent {
		t.Fatalf("delete: %d", status)
	}
	status, body, _ := owner.call(http.MethodGet, base, nil)
	imports, _ := body["imports"].([]any)
	lists, _ := body["playlists"].([]any)
	if status != http.StatusOK || len(imports) != 0 || len(lists) != 1 || lists[0].(map[string]any)["id"] != id {
		t.Errorf("after deletion: %d %v", status, body)
	}
}

// Spotify sends the browser back to the public address, whatever the
// browser's: the address an administrator registered. Without a public
// address, the browser's serves.
func TestSpotifyReturnsToThePublicAddress(t *testing.T) {
	t.Parallel()
	returnTo := func(api testAPI, browserAddress string) (int, string) {
		t.Helper()
		b := api.signedIn("alex", false)
		status, body, _ := b.call(http.MethodPost, "/account/playlist-imports/spotify/sign-in", map[string]string{"redirect": browserAddress})
		address, _ := body["url"].(string)
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		return status, u.Query().Get("redirect_uri")
	}
	public := newPlaylistImportsAPI(t, nil, func(s *accounts.Settings) { s.PublicAddress = "https://polyfin.example" })
	if status, redirect := returnTo(public, "http://192.168.1.20:8096/admin/me/account/spotify"); status != http.StatusOK ||
		redirect != "https://polyfin.example/admin/me/account/spotify" {
		t.Errorf("with a public address: %d, returns to %q", status, redirect)
	}
	none := newPlaylistImportsAPI(t, nil, nil)
	if status, redirect := returnTo(none, "https://music.example/admin/me/account/spotify"); status != http.StatusOK ||
		redirect != "https://music.example/admin/me/account/spotify" {
		t.Errorf("without a public address: %d, returns to %q", status, redirect)
	}
}

// A file larger than playlistimport.MaxFileBytes is refused as it is read.
func TestATooLargePlaylistFileIsRefused(t *testing.T) {
	t.Parallel()
	b := newPlaylistImportsAPI(t, nil, nil).signedIn("alex", false)
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, b.api.url+"/admin/api/account/playlist-imports/file?name=a.csv",
		bytes.NewReader(make([]byte, playlistimport.MaxFileBytes+1)))
	response, err := b.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var buffer bytes.Buffer
	_, _ = buffer.ReadFrom(response.Body)
	if response.StatusCode != http.StatusRequestEntityTooLarge || !bytes.Contains(buffer.Bytes(), []byte(`"file_too_large"`)) {
		t.Errorf("%d %s", response.StatusCode, buffer.String())
	}
}
