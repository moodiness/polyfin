package jellyfin

import (
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
)

// A track's file, downloaded or read through /Items/{itemId}/File, has
// the content type and the extension of its audio, as Jellyfin serves an
// audio file under its own type: players that go by the content type play
// it, and the file saved opens as audio.
func TestTrackFilesHaveTheirAudioType(t *testing.T) {
	t.Parallel()
	tone := "fLaC\x00\x00\x00\x22\x10\x00\x10\x00"
	flac := filepath.Join(t.TempDir(), "tone.flac")
	if err := os.WriteFile(flac, []byte(tone), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 10)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), newFakeEclipse(t, flac).url, false); err != nil {
		t.Fatal(err)
	}
	s.user("downloader", func(c *accounts.UserChanges) { c.ContentDownloading = new(true) })
	token := s.signIn("downloader", "web")
	var songs QueryResult
	s.get(t, "/Items?IncludeItemTypes=Audio&Recursive=true&SearchTerm=Second", token, &songs)
	if len(songs.Items) != 1 {
		t.Fatalf("songs: %+v", songs.Items)
	}
	song := songs.Items[0]

	response, body := s.fetch(t, "/Items/"+song.Id+"/Download?ApiKey="+token)
	_, params, _ := mime.ParseMediaType(response.Header.Get("Content-Disposition"))
	if response.StatusCode != http.StatusOK || string(body) != tone || response.Header.Get("Content-Type") != "audio/flac" ||
		params["filename"] != song.Name+".flac" {
		t.Errorf("download: %d %q, %q", response.StatusCode, response.Header.Get("Content-Type"), response.Header.Get("Content-Disposition"))
	}
	response, body = s.fetch(t, "/Items/"+song.Id+"/File?ApiKey="+token)
	if response.StatusCode != http.StatusOK || string(body) != tone || response.Header.Get("Content-Type") != "audio/flac" ||
		response.Header.Get("Content-Disposition") != "" {
		t.Errorf("file: %d %q, %q", response.StatusCode, response.Header.Get("Content-Type"), response.Header.Get("Content-Disposition"))
	}
}
