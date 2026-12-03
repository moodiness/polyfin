package jellyfin

import (
	"net/url"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// A user's playlists are theirs: another user neither lists nor reads a
// private one, reads a public one without changing or deleting it, and
// an administrator lists anyone's.
func TestSubsonicKeepsAnotherUsersPlaylistsTheirs(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	_, alexPassword := s.listener("alex", "Car", nil)
	_, samPassword := s.listener("sam", "Phone", nil)
	_, adminPassword := s.listener("root", "Desk", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	alex, sam, admin := signedIn("alex", alexPassword), signedIn("sam", samPassword), signedIn("root", adminPassword)
	ids := s.songIDs(alex)

	list := object(s.ok("createPlaylist", with(alex, "name", "Road", "songId", ids["First Light"], "songId", ids["Far Call"])), "playlist")
	id := list["id"].(string)
	if list["owner"] != "alex" || list["public"] != false || list["songCount"] != float64(2) {
		t.Fatalf("created: %v", list)
	}
	if answer := s.call("getPlaylists", with(sam, "username", "alex")); answer.errorCode() != ssUnauthorized {
		t.Errorf("another user's list: %s", answer.body)
	}
	if lists := listAt(object(s.ok("getPlaylists", sam), "playlists"), "playlist"); len(lists) != 0 {
		t.Errorf("a private playlist listed to another user: %v", lists)
	}
	if answer := s.call("getPlaylist", with(sam, "id", id)); answer.errorCode() != ssNotFound {
		t.Errorf("a private playlist read by another user: %s", answer.body)
	}
	if lists := listAt(object(s.ok("getPlaylists", with(admin, "username", "alex")), "playlists"), "playlist"); !slices.Equal(fieldOf(lists, "name"), []string{"Road"}) {
		t.Errorf("alex's playlists, for an administrator: %v", lists)
	}
	if answer := s.call("getPlaylists", with(admin, "username", "nobody")); answer.errorCode() != ssNotFound {
		t.Errorf("an unknown user's playlists: %s", answer.body)
	}

	// Made public, it is read, but neither changed nor deleted.
	s.ok("updatePlaylist", with(alex, "playlistId", id, "public", "true"))
	read := object(s.ok("getPlaylist", with(sam, "id", id)), "playlist")
	if read["public"] != true || !slices.Equal(fieldOf(listAt(read, "entry"), "title"), []string{"First Light", "Far Call"}) {
		t.Errorf("a public playlist: %v", read)
	}
	for _, c := range []struct {
		method string
		params url.Values
	}{
		{"updatePlaylist", with(sam, "playlistId", id, "name", "Mine")},
		{"updatePlaylist", with(sam, "playlistId", id, "songIndexToRemove", "0")},
		{"createPlaylist", with(sam, "playlistId", id, "songId", ids["Square One"])},
		{"deletePlaylist", with(sam, "id", id)},
	} {
		if answer := s.call(c.method, c.params); answer.errorCode() != ssUnauthorized {
			t.Errorf("%s by another user: %s", c.method, answer.body)
		}
	}
	read = object(s.ok("getPlaylist", with(alex, "id", id)), "playlist")
	if read["name"] != "Road" || read["songCount"] != float64(2) {
		t.Errorf("after another user's changes: %v", read)
	}

	// Its owner changes and deletes it.
	s.ok("updatePlaylist", with(alex, "playlistId", id, "name", "Trip", "songIndexToRemove", "0", "songIdToAdd", ids["Square One"]))
	read = object(s.ok("getPlaylist", with(alex, "id", id)), "playlist")
	if read["name"] != "Trip" || !slices.Equal(fieldOf(listAt(read, "entry"), "title"), []string{"Far Call", "Square One"}) {
		t.Errorf("changed by its owner: %v", read)
	}
	s.ok("deletePlaylist", with(alex, "id", id))
	if answer := s.call("getPlaylist", with(alex, "id", id)); answer.errorCode() != ssNotFound {
		t.Errorf("a deleted playlist: %s", answer.body)
	}
}

// A play queue saved by one app of a user is read by their others, with
// the song playing and where; another user has none of it, songs the
// user does not reach are left out, and saving none clears it.
func TestSubsonicPlayQueueFollowsTheUser(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	_, alexPassword := s.listener("alex", "Car", func(c *accounts.UserChanges) { c.BlockedGenres = &[]string{"Metal"} })
	_, samPassword := s.listener("sam", "Phone", nil)
	alex, sam := signedIn("alex", alexPassword), signedIn("sam", samPassword)
	ids := s.songIDs(sam)

	if answer := s.ok("getPlayQueue", alex); answer["playQueue"] != nil {
		t.Errorf("a play queue before any: %v", answer)
	}
	s.ok("savePlayQueue", with(alex, "id", ids["First Light"], "id", ids["Square One"], "id", ids["Far Call"],
		"current", ids["Far Call"], "position", "12500"))
	other := with(alex)
	other.Set("c", "Other app")
	queue := object(s.ok("getPlayQueue", other), "playQueue")
	if queue["username"] != "alex" || queue["changedBy"] != "Test app" || queue["current"] != ids["Far Call"] ||
		queue["position"] != float64(12500) || queue["changed"] == "" ||
		!slices.Equal(fieldOf(listAt(queue, "entry"), "title"), []string{"First Light", "Far Call"}) {
		t.Errorf("the play queue: %v", queue)
	}
	if answer := s.ok("getPlayQueue", sam); answer["playQueue"] != nil {
		t.Errorf("another user's play queue: %v", answer)
	}

	// A song playing that is not in the queue is not kept as playing.
	s.ok("savePlayQueue", with(alex, "id", ids["Second Wind"], "current", ids["First Light"], "position", "900"))
	queue = object(s.ok("getPlayQueue", alex), "playQueue")
	if _, playing := queue["current"]; playing || !slices.Equal(fieldOf(listAt(queue, "entry"), "title"), []string{"Second Wind"}) {
		t.Errorf("a queue without its current song: %v", queue)
	}

	s.ok("savePlayQueue", alex)
	if answer := s.ok("getPlayQueue", alex); answer["playQueue"] != nil {
		if entries := listAt(object(answer, "playQueue"), "entry"); len(entries) != 0 {
			t.Errorf("a cleared play queue: %v", answer)
		}
	}
}

// Parental control and blocked genres leave the songs they hide out of
// every list, search and song read, lists paged one at a time included,
// and a library hidden from the user leaves its music folder and songs
// out.
func TestSubsonicKeepsToWhatTheUserReaches(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	_, alexPassword := s.listener("alex", "Car", nil)
	alex := signedIn("alex", alexPassword)
	ids := s.songIDs(alex)

	_, samPassword := s.listener("sam", "Phone", func(c *accounts.UserChanges) { c.BlockedGenres = &[]string{"Metal"} })
	sam := signedIn("sam", samPassword)
	titles := slices.Sorted(func(yield func(string) bool) {
		for title := range s.songIDs(sam) {
			if !yield(title) {
				return
			}
		}
	})
	if !slices.Equal(titles, []string{"Far Call", "First Light", "Second Wind"}) {
		t.Errorf("songs past a blocked genre: %v", titles)
	}
	if genres := listAt(object(s.ok("getGenres", sam), "genres"), "genre"); !slices.Equal(fieldOf(genres, "value"), []string{"Ambient"}) {
		t.Errorf("genres past a blocked genre: %v", genres)
	}
	// Paged one at a time, the albums and songs left come each once.
	for _, order := range []string{"alphabeticalByName", "alphabeticalByArtist"} {
		albums := s.paged(sam, "getAlbumList2", "albumList2", "album", "size", "offset", "type", order)
		if !eachOnce(albums, "name", []string{"Echo Valley", "Sine Studies"}) {
			t.Errorf("albums %s past a blocked genre, one at a time: %v", order, fieldOf(albums, "name"))
		}
	}
	songs := s.paged(sam, "search3", "searchResult3", "song", "songCount", "songOffset", "query", "", "artistCount", "0", "albumCount", "0")
	if !eachOnce(songs, "title", []string{"Far Call", "First Light", "Second Wind"}) {
		t.Errorf("songs past a blocked genre, one at a time: %v", fieldOf(songs, "title"))
	}
	if found := object(s.ok("search3", with(sam, "query", "Square")), "searchResult3"); len(listAt(found, "song")) != 0 ||
		len(listAt(found, "album")) != 0 {
		t.Errorf("a search past a blocked genre: %v", found)
	}
	for _, method := range []string{"getSong", "stream", "download"} {
		if answer := s.call(method, with(sam, "id", ids["Square One"])); answer.errorCode() != ssNotFound {
			t.Errorf("%s of a song of a blocked genre: %s", method, answer.body[:min(len(answer.body), 200)])
		}
	}

	_, kimPassword := s.listener("kim", "Tablet", func(c *accounts.UserChanges) {
		c.Parental = &accounts.ParentalControl{BlockUnrated: []string{"Music"}}
	})
	kim := signedIn("kim", kimPassword)
	if songs := listAt(object(s.ok("getRandomSongs", with(kim, "size", "50")), "randomSongs"), "song"); len(songs) != 0 {
		t.Errorf("unrated songs under parental control: %v", fieldOf(songs, "title"))
	}
	if albums := listAt(object(s.ok("getAlbumList2", with(kim, "type", "alphabeticalByName")), "albumList2"), "album"); len(albums) != 0 {
		t.Errorf("unrated albums under parental control: %v", fieldOf(albums, "name"))
	}
	if answer := s.call("getSong", with(kim, "id", ids["First Light"])); answer.errorCode() != ssNotFound {
		t.Errorf("an unrated song under parental control: %s", answer.body)
	}

	hidden, leePassword := s.listener("lee", "Watch", nil)
	libraries, err := s.handler.Library.Libraries(t.Context(), hidden)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(libraries, func(l library.Item) bool { return l.Name == "Records" })
	if i < 0 {
		t.Fatalf("no library Records: %v", libraries)
	}
	if _, err := s.store.UpdateUser(t.Context(), hidden.ID, accounts.UserChanges{HiddenLibraries: &[]accounts.ID{libraries[i].ID}}, nil); err != nil {
		t.Fatal(err)
	}
	lee := signedIn("lee", leePassword)
	if folders := listAt(object(s.ok("getMusicFolders", lee), "musicFolders"), "musicFolder"); len(folders) != 0 {
		t.Errorf("music folders of a hidden library: %v", folders)
	}
	if songs := listAt(object(s.ok("getRandomSongs", lee), "randomSongs"), "song"); len(songs) != 0 {
		t.Errorf("songs of a hidden library: %v", fieldOf(songs, "title"))
	}
	if answer := s.call("getSong", with(lee, "id", ids["First Light"])); answer.errorCode() != ssNotFound {
		t.Errorf("a song of a hidden library: %s", answer.body)
	}
}
