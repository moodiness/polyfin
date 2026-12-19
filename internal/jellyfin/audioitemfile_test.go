package jellyfin

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
)

// Music apps that play without conversion read a song from
// /Items/{itemId}/File, with the token in the address, as Jellyfin serves
// it to any signed-in user. It plays a track to a user without the
// download permission as the track's stream does; the download stays
// theirs only with the permission. A playlist or a manifest is no file.
func TestSongsPlayFromTheirFileWithoutTheDownloadPermission(t *testing.T) {
	t.Parallel()
	tone := "fLaC\x00\x00\x00\x22\x10\x00\x10\x00"
	flac := filepath.Join(t.TempDir(), "tone.flac")
	if err := os.WriteFile(flac, []byte(tone), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 10)
	addon := newFakeEclipse(t, flac)
	addon.manifests = map[string]string{"t2": "hls"}
	if _, err := s.addons.Install(t.Context(), addons.Shared(), addon.url, false); err != nil {
		t.Fatal(err)
	}
	s.user("listener", func(c *accounts.UserChanges) { c.ContentDownloading = new(false) })
	token := s.signIn("listener", "web")
	var songs QueryResult
	s.get(t, "/Items?IncludeItemTypes=Audio&Recursive=true", token, &songs)
	ids := map[string]string{}
	for _, song := range songs.Items {
		ids[song.Name] = song.Id
	}
	if ids["First Light"] == "" || ids["Second Wind"] == "" {
		t.Fatalf("songs: %v", ids)
	}

	response, body := s.fetch(t, "/Items/"+ids["First Light"]+"/File?ApiKey="+token)
	if response.StatusCode != http.StatusOK || string(body) != tone {
		t.Errorf("a song's file: %d %q", response.StatusCode, body)
	}
	if response, _ := s.fetch(t, "/Items/"+ids["First Light"]+"/Download?ApiKey="+token); response.StatusCode != http.StatusForbidden {
		t.Errorf("a song's download without the permission: %d", response.StatusCode)
	}
	if response, body := s.fetch(t, "/Items/"+ids["Second Wind"]+"/File?ApiKey="+token); response.StatusCode != http.StatusBadRequest ||
		string(body) == tonePlaylist {
		t.Errorf("an HLS song's file: %d %q", response.StatusCode, body)
	}
}
