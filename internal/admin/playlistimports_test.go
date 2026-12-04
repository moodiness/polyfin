package admin

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/url"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/playlistimport"
	"github.com/moodiness/polyfin/internal/playlists"
)

// newPlaylistImportsAPI serves the admin API with playlist imports, and a
// Spotify app saved; configure, if any, completes the settings.
func newPlaylistImportsAPI(t *testing.T, configure func(*accounts.Settings)) testAPI {
	t.Helper()
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		imports := playlistimport.New(playlistimport.Options{DB: deps.pool, Playlists: playlists.New(deps.pool), Accounts: o.Accounts,
			Logger: slog.New(slog.DiscardHandler), Version: "test"})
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
	public := newPlaylistImportsAPI(t, func(s *accounts.Settings) { s.PublicAddress = "https://polyfin.example" })
	if status, redirect := returnTo(public, "http://192.168.1.20:8096/admin/me/account/spotify"); status != http.StatusOK ||
		redirect != "https://polyfin.example/admin/me/account/spotify" {
		t.Errorf("with a public address: %d, returns to %q", status, redirect)
	}
	none := newPlaylistImportsAPI(t, nil)
	if status, redirect := returnTo(none, "https://music.example/admin/me/account/spotify"); status != http.StatusOK ||
		redirect != "https://music.example/admin/me/account/spotify" {
		t.Errorf("without a public address: %d, returns to %q", status, redirect)
	}
}

// A file larger than playlistimport.MaxFileBytes is refused as it is read.
func TestATooLargePlaylistFileIsRefused(t *testing.T) {
	t.Parallel()
	b := newPlaylistImportsAPI(t, nil).signedIn("alex", false)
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
