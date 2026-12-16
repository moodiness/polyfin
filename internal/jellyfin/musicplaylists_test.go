package jellyfin

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
)

// TestMusicAppsListTheMusicPlaylistsTheyMake replays how music apps make
// playlists of an Eclipse addon's songs and list them: one made empty for
// songs and filled next, one made with a song, beside a playlist of
// movies and the watchlist. Asked for audio playlists, as music apps ask
// for their playlists and for those to add a song to, the playlists of
// songs and the empty one are listed, to a user one is shared with too;
// asked for their Path, as an app that tells the user's playlists from
// playlist files by it asks, each is in a data folder, as Jellyfin's.
func TestMusicAppsListTheMusicPlaylistsTheyMake(t *testing.T) {
	t.Parallel()
	s, token, views := browsing(t)
	titles := titlesForPlaylists(t, s, token, views)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), newFakeEclipse(t, "").url, false); err != nil {
		t.Fatal(err)
	}
	member, err := s.store.Authenticate(t.Context(), "member", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	user := member.ID.String()
	ids := func(token, path string) map[string]string {
		t.Helper()
		var result QueryResult
		if status := s.get(t, path, token, &result); status != http.StatusOK {
			t.Fatalf("%s: %d", path, status)
		}
		found := map[string]string{}
		for _, item := range result.Items {
			found[item.Name] = item.Id
		}
		return found
	}
	artists := ids(token, "/Artists?searchTerm=tone")
	albums := ids(token, "/Items?ParentId="+artists["Tone Quartet"])
	songs := ids(token, "/Items?ParentId="+albums["Sine Studies"])
	if songs["First Light"] == "" || songs["Second Wind"] == "" {
		t.Fatalf("songs: %v", songs)
	}
	post := func(path string, body any) []byte {
		t.Helper()
		status, response := s.call(http.MethodPost, path, app("phone", token), body)
		if status != http.StatusOK && status != http.StatusNoContent {
			t.Fatalf("%s: %d %s", path, status, response)
		}
		return response
	}
	created := func(path string, body any) string {
		t.Helper()
		var result PlaylistCreationResult
		if err := json.Unmarshal(post(path, body), &result); err != nil || result.Id == "" {
			t.Fatalf("%s: %v", path, err)
		}
		return result.Id
	}
	// Made empty for songs, then filled.
	road := created("/Playlists?userId="+user+"&mediaType=Audio", map[string]any{"Name": "Road", "IsPublic": false, "MediaType": "Audio"})
	post("/Playlists/"+road+"/Items?ids="+songs["First Light"]+","+songs["Second Wind"]+"&userId="+user, nil)
	created("/Playlists?userId="+user+"&mediaType=Audio", map[string]any{"Name": "Fresh", "IsPublic": false, "MediaType": "Audio"})
	// Made with a song.
	created("/Playlists", map[string]any{"Name": "Drive", "Ids": []string{songs["Second Wind"]}, "UserId": user, "MediaType": "Audio"})
	created("/Playlists", map[string]any{"Name": "Mix", "Ids": []string{titles.movies[0]}, "MediaType": "Video"})

	listed := func(token, path string) (names []string, media map[string]string, paths map[string]string) {
		t.Helper()
		var result QueryResult
		if status := s.get(t, path, token, &result); status != http.StatusOK {
			t.Fatalf("%s: %d", path, status)
		}
		media, paths = map[string]string{}, map[string]string{}
		for _, item := range result.Items {
			names = append(names, item.Name)
			media[item.Name], paths[item.Name] = item.MediaType, item.Path
		}
		return names, media, paths
	}
	audio := []string{"Drive", "Fresh", "Road"}
	for _, path := range []string{
		"/Items?userId=" + user + "&includeItemTypes=Playlist&recursive=true&sortBy=SortName&mediaTypes=Audio",
		"/Users/" + user + "/Items?IncludeItemTypes=Playlist&MediaTypes=" + url.QueryEscape("Audio, Unknown") + "&Recursive=true&SortBy=SortName",
	} {
		if got, _, _ := listed(token, path); !slices.Equal(got, audio) {
			t.Errorf("%s: %v, want %v", path, got, audio)
		}
	}
	if got, _, _ := listed(token, "/Items?includeItemTypes=Playlist&recursive=true&sortBy=SortName&mediaTypes=Video"); !slices.Equal(got,
		[]string{"Fresh", "Mix", "Watchlist"}) {
		t.Errorf("video playlists: %v", got)
	}
	names, media, paths := listed(token, "/Items?userId="+user+"&fields=Path,ChildCount&includeItemTypes=Playlist&recursive=true&sortBy=SortName")
	want := map[string]string{"Drive": "Audio", "Fresh": "Audio", "Mix": "Video", "Road": "Audio", "Watchlist": "Video"}
	if len(names) != len(want) {
		t.Errorf("playlists: %v", names)
	}
	for name, kind := range want {
		if media[name] != kind || !strings.Contains(paths[name], "/data/") {
			t.Errorf("%s: MediaType %q, Path %q, want %s in a data folder", name, media[name], paths[name], kind)
		}
	}
	if got, _, _ := listed(token, "/Items?searchTerm=road&includeItemTypes=Playlist&mediaTypes=Video"); len(got) != 0 {
		t.Errorf("searched among video playlists: %v", got)
	}
	if got, _, _ := listed(token, "/Items?searchTerm=road&includeItemTypes=Playlist&mediaTypes=Audio"); !slices.Equal(got, []string{"Road"}) {
		t.Errorf("searched among audio playlists: %v", got)
	}

	// Shared with another user, it is among their audio playlists.
	sam := s.user("sam", func(c *accounts.UserChanges) { c.IsHidden = new(false) })
	post("/Playlists/"+road+"/Users/"+sam.ID.String(), map[string]any{"CanEdit": false})
	if got, _, _ := listed(s.signIn("sam", "phone"), "/Items?includeItemTypes=Playlist&recursive=true&mediaTypes=Audio"); !slices.Equal(got,
		[]string{"Road"}) {
		t.Errorf("sam's audio playlists: %v", got)
	}
}
