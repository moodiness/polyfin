package jellyfin

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

func TestSubsonicIndexesLettersWithoutCase(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"東京": "東", "عمر": "ع", "The\u00a0Beatles": "B", "Les\tÉtoiles": "É",
		"los lobos": "L", "Le": "L", "Theodore": "T", "ëcho": "Ë",
		"3 Doors": "#", " The + ": "#", " ": "#",
	} {
		if got := indexName(name); got != want {
			t.Errorf("index %q under %q, want %q", name, got, want)
		}
	}
}

func BenchmarkArtistIndex(b *testing.B) {
	artists := []string{"The Doors", "Arcade Fire", "Les Musiciens", "La Luz", "Adele", "El Cantante", "Élodie", "Theatre", "123", "Blue"}
	for b.Loop() {
		for range 100 {
			for _, name := range artists {
				indexName(name)
			}
		}
	}
}

// with is params and the pairs of keys and values that follow.
func with(params url.Values, pairs ...string) url.Values {
	values := url.Values{}
	for k, v := range params {
		values[k] = slices.Clone(v)
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		values.Add(pairs[i], pairs[i+1])
	}
	return values
}

// Each method answers in JSON and in XML with the shape the Subsonic API
// and OpenSubsonic give it, from the music folder: its folder, artists by
// their first letter, articles left out, an artist's albums, an album's
// songs in order, a song, folders to browse, genres, lists of every type,
// random songs, songs of a genre, searches, and the lyrics of a song.
func TestSubsonicAnswersEachMethodInJSONAndXML(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	_, password := s.listener("alex", "Car", nil)
	me := signedIn("alex", password)

	// The system.
	if extensions := listAt(s.ok("getOpenSubsonicExtensions", me), "openSubsonicExtensions"); !slices.Equal(fieldOf(extensions, "name"),
		[]string{"apiKeyAuthentication", "formPost", "songLyrics", "transcodeOffset"}) {
		t.Errorf("extensions: %v", extensions)
	}
	if license := object(s.ok("getLicense", me), "license"); license["valid"] != true {
		t.Errorf("license: %v", license)
	}
	user := object(s.ok("getUser", with(me, "username", "alex")), "user")
	if user["username"] != "alex" || user["streamRole"] != true || user["adminRole"] != false || len(user["folder"].([]any)) != 1 {
		t.Errorf("user: %v", user)
	}

	// Browsing.
	folders := listAt(object(s.ok("getMusicFolders", me), "musicFolders"), "musicFolder")
	if len(folders) != 1 || folders[0]["name"] != "Records" {
		t.Fatalf("music folders: %v", folders)
	}
	folderID := strconv.Itoa(int(folders[0]["id"].(float64)))
	artists := object(s.ok("getArtists", me), "artists")
	index := listAt(artists, "index")
	if artists["ignoredArticles"] == "" || !slices.Equal(fieldOf(index, "name"), []string{"E", "S", "T"}) {
		t.Fatalf("artists: %v", artists)
	}
	echoes := listAt(index[0], "artist")
	if len(echoes) != 1 || echoes[0]["name"] != "The Echoes" || echoes[0]["albumCount"] != float64(1) || echoes[0]["coverArt"] == "" {
		t.Errorf("artists of E: %v", echoes)
	}
	tone := listAt(index[2], "artist")[0]
	if indexes := object(s.ok("getIndexes", with(me, "musicFolderId", folderID)), "indexes"); len(listAt(indexes, "index")) != 3 ||
		indexes["lastModified"] == nil {
		t.Errorf("indexes: %v", indexes)
	}
	if answer := s.call("getArtists", with(me, "musicFolderId", "12345")); answer.errorCode() != ssNotFound {
		t.Errorf("artists of an unknown folder: %s", answer.body)
	}
	artist := object(s.ok("getArtist", with(me, "id", tone["id"].(string))), "artist")
	albums := listAt(artist, "album")
	if artist["name"] != "Tone Quartet" || len(albums) != 1 || albums[0]["name"] != "Sine Studies" || albums[0]["songCount"] != float64(2) ||
		albums[0]["artist"] != "Tone Quartet" || albums[0]["created"] == "" || albums[0]["year"] != float64(2001) {
		t.Fatalf("artist: %v", artist)
	}
	albumID := albums[0]["id"].(string)
	album := object(s.ok("getAlbum", with(me, "id", albumID)), "album")
	songs := listAt(album, "song")
	if album["songCount"] != float64(2) || album["duration"] != float64(64) || !slices.Equal(fieldOf(songs, "title"), []string{"First Light", "Second Wind"}) {
		t.Fatalf("album: %v", album)
	}
	first := songs[0]
	for key, want := range map[string]any{"isDir": false, "album": "Sine Studies", "artist": "Tone Quartet", "track": float64(1),
		"year": float64(2001), "genre": "Ambient", "duration": float64(32), "suffix": "flac", "contentType": "audio/flac", "albumId": albumID,
		"type": "music", "mediaType": "song", "isVideo": false, "displayArtist": "Tone Quartet", "musicBrainzId": "", "sortName": ""} {
		if first[key] != want {
			t.Errorf("song's %s: %v, want %v", key, first[key], want)
		}
	}
	if genres, _ := first["genres"].([]any); len(genres) != 1 {
		t.Errorf("song's genres: %v", first["genres"])
	}
	if isrc, ok := first["isrc"].([]any); !ok || len(isrc) != 0 {
		t.Errorf("song's ISRC: %v", first["isrc"])
	}
	songID := first["id"].(string)
	if song := object(s.ok("getSong", with(me, "id", songID)), "song"); song["title"] != "First Light" || song["coverArt"] != songID {
		t.Errorf("song: %v", song)
	}
	for _, c := range []struct{ method, id string }{{"getSong", albumID}, {"getAlbum", songID}, {"getArtist", albumID},
		{"getSong", "00000000000000000000000000000001"}, {"getSong", "nothing"}} {
		if answer := s.call(c.method, with(me, "id", c.id)); answer.errorCode() != ssNotFound {
			t.Errorf("%s of %s: %s", c.method, c.id, answer.body)
		}
	}
	directory := object(s.ok("getMusicDirectory", with(me, "id", tone["id"].(string))), "directory")
	if children := listAt(directory, "child"); directory["name"] != "Tone Quartet" || len(children) != 1 || children[0]["isDir"] != true ||
		children[0]["title"] != "Sine Studies" {
		t.Errorf("an artist's folder: %v", directory)
	}
	directory = object(s.ok("getMusicDirectory", with(me, "id", albumID)), "directory")
	if children := listAt(directory, "child"); len(children) != 2 || directory["parent"] != tone["id"] {
		t.Errorf("an album's folder: %v", directory)
	}
	genres := listAt(object(s.ok("getGenres", me), "genres"), "genre")
	if !slices.Equal(fieldOf(genres, "value"), []string{"Ambient", "Metal"}) || genres[0]["songCount"] != float64(3) ||
		genres[0]["albumCount"] != float64(2) {
		t.Errorf("genres: %v", genres)
	}

	// Lists.
	albumNames := func(kind string, more ...string) []string {
		t.Helper()
		return fieldOf(listAt(object(s.ok("getAlbumList2", with(me, append([]string{"type", kind}, more...)...)), "albumList2"), "album"), "name")
	}
	for _, c := range []struct {
		kind string
		more []string
		want []string
	}{
		{"alphabeticalByName", nil, []string{"Echo Valley", "Pulse Works", "Sine Studies"}},
		{"alphabeticalByName", []string{"offset", "1", "size", "1"}, []string{"Pulse Works"}},
		{"alphabeticalByArtist", nil, []string{"Pulse Works", "Echo Valley", "Sine Studies"}},
		{"byYear", []string{"fromYear", "2000", "toYear", "2020"}, []string{"Sine Studies", "Echo Valley"}},
		{"byYear", []string{"fromYear", "2020", "toYear", "1990"}, []string{"Echo Valley", "Sine Studies", "Pulse Works"}},
		{"byGenre", []string{"genre", "Metal"}, []string{"Pulse Works"}},
		{"alphabeticalByName", []string{"musicFolderId", folderID}, []string{"Echo Valley", "Pulse Works", "Sine Studies"}},
	} {
		if got := albumNames(c.kind, c.more...); !slices.Equal(got, c.want) {
			t.Errorf("%s %v: %v, want %v", c.kind, c.more, got, c.want)
		}
	}
	for _, kind := range []string{"random", "newest"} {
		if got := albumNames(kind); len(got) != 3 {
			t.Errorf("%s: %v", kind, got)
		}
	}
	if answer := s.call("getAlbumList2", with(me, "type", "sideways")); answer.errorCode() != ssGeneric {
		t.Errorf("an unknown list: %s", answer.body)
	}
	if answer := s.call("getAlbumList2", me); answer.errorCode() != ssMissing {
		t.Errorf("no type: %s", answer.body)
	}
	if list := listAt(object(s.ok("getAlbumList", with(me, "type", "alphabeticalByName")), "albumList"), "album"); len(list) != 3 ||
		list[0]["isDir"] != true || list[0]["title"] != "Echo Valley" {
		t.Errorf("getAlbumList: %v", list)
	}
	// Starred, rated, listened to.
	s.ok("star", with(me, "albumId", albumID, "id", songID, "artistId", tone["id"].(string)))
	s.ok("setRating", with(me, "id", albums[0]["id"].(string), "rating", "4"))
	if got := albumNames("starred"); !slices.Equal(got, []string{"Sine Studies"}) {
		t.Errorf("starred: %v", got)
	}
	if got := albumNames("highest"); !slices.Equal(got, []string{"Sine Studies"}) {
		t.Errorf("highest: %v", got)
	}
	s.ok("scrobble", with(me, "id", songID))
	for _, kind := range []string{"frequent", "recent"} {
		if got := albumNames(kind); !slices.Equal(got, []string{"Sine Studies"}) {
			t.Errorf("%s: %v", kind, got)
		}
	}
	starred := object(s.ok("getStarred2", me), "starred2")
	if len(listAt(starred, "artist")) != 1 || len(listAt(starred, "album")) != 1 || len(listAt(starred, "song")) != 1 ||
		listAt(starred, "album")[0]["starred"] == nil || listAt(starred, "album")[0]["userRating"] != float64(4) {
		t.Errorf("starred2: %v", starred)
	}
	if old := object(s.ok("getStarred", me), "starred"); len(listAt(old, "album")) != 1 || listAt(old, "album")[0]["isDir"] != true {
		t.Errorf("starred: %v", old)
	}
	s.ok("unstar", with(me, "id", songID))
	if song := object(s.ok("getSong", with(me, "id", songID)), "song"); song["starred"] != nil || song["playCount"] != float64(1) || song["played"] == nil {
		t.Errorf("a song unstarred, listened to once: %v", song)
	}
	random := listAt(object(s.ok("getRandomSongs", with(me, "size", "10")), "randomSongs"), "song")
	if len(random) != 4 {
		t.Errorf("random songs: %v", random)
	}
	if random := listAt(object(s.ok("getRandomSongs", with(me, "size", "10", "genre", "Metal")), "randomSongs"), "song"); len(random) != 1 ||
		random[0]["title"] != "Square One" {
		t.Errorf("random songs of Metal: %v", random)
	}
	byGenre := listAt(object(s.ok("getSongsByGenre", with(me, "genre", "Ambient", "count", "2", "offset", "1")), "songsByGenre"), "song")
	if !slices.Equal(fieldOf(byGenre, "title"), []string{"First Light", "Second Wind"}) {
		t.Errorf("songs of Ambient from the second: %v", fieldOf(byGenre, "title"))
	}

	// Searches: of a word, and of nothing, a window at a time.
	found := object(s.ok("search3", with(me, "query", "light")), "searchResult3")
	if songs := listAt(found, "song"); len(songs) != 1 || songs[0]["title"] != "First Light" {
		t.Errorf("search3 of light: %v", found)
	}
	all := object(s.ok("search3", with(me, "query", `""`, "artistCount", "2", "albumCount", "1", "albumOffset", "2", "songCount", "10")),
		"searchResult3")
	if len(listAt(all, "artist")) != 2 || !slices.Equal(fieldOf(listAt(all, "album"), "name"), []string{"Sine Studies"}) ||
		len(listAt(all, "song")) != 4 {
		t.Errorf("search3 of nothing: %v", all)
	}
	if old := object(s.ok("search2", with(me, "query", "square")), "searchResult2"); len(listAt(old, "song")) != 1 {
		t.Errorf("search2 of square: %v", old)
	}

	// Lyrics, synced in milliseconds.
	lyrics := listAt(object(s.ok("getLyricsBySongId", with(me, "id", songID)), "lyricsList"), "structuredLyrics")
	if len(lyrics) != 1 || lyrics[0]["synced"] != true || len(listAt(lyrics[0], "line")) != 2 ||
		listAt(lyrics[0], "line")[1]["start"] != float64(2500) || listAt(lyrics[0], "line")[1]["value"] != "A second line" {
		t.Errorf("lyrics by song: %v", lyrics)
	}
	if plain := object(s.ok("getLyrics", with(me, "artist", "Tone Quartet", "title", "First Light")), "lyrics"); plain["value"] !=
		"A first line\nA second line" {
		t.Errorf("lyrics: %v", plain)
	}
	if none := listAt(object(s.ok("getLyricsBySongId", with(me, "id", byGenre[1]["id"].(string))), "lyricsList"), "structuredLyrics"); len(none) != 0 {
		t.Errorf("lyrics of a song without: %v", none)
	}

	// The same as XML: values as attributes, lists as elements.
	root := s.xmlCall("getAlbum", with(me, "id", albumID))
	if root.attr("status") != "ok" || root.attr("openSubsonic") != "true" || root.attr("type") != "polyfin" || root.attr("version") != subsonicVersion {
		t.Errorf("XML envelope: %+v", root.Attrs)
	}
	xmlAlbum := root.children("album")
	if len(xmlAlbum) != 1 || xmlAlbum[0].attr("name") != "Sine Studies" || xmlAlbum[0].attr("songCount") != "2" ||
		len(xmlAlbum[0].children("song")) != 2 || xmlAlbum[0].children("song")[0].attr("title") != "First Light" ||
		len(xmlAlbum[0].children("song")[0].children("genres")) != 1 || xmlAlbum[0].children("song")[0].children("genres")[0].attr("name") != "Ambient" {
		t.Errorf("XML album: %+v", xmlAlbum)
	}
	if xmlGenres := s.xmlCall("getGenres", me).children("genres"); len(xmlGenres) != 1 || len(xmlGenres[0].children("genre")) != 2 ||
		strings.TrimSpace(xmlGenres[0].children("genre")[0].Text) != "Ambient" || xmlGenres[0].children("genre")[0].attr("songCount") != "3" {
		t.Errorf("XML genres: %+v", xmlGenres)
	}
	for _, method := range []struct {
		name    string
		params  url.Values
		element string
	}{
		{"ping", me, ""},
		{"getLicense", me, "license"},
		{"getUser", with(me, "username", "alex"), "user"},
		{"getMusicFolders", me, "musicFolders"},
		{"getIndexes", me, "indexes"},
		{"getArtists", me, "artists"},
		{"getArtist", with(me, "id", tone["id"].(string)), "artist"},
		{"getSong", with(me, "id", songID), "song"},
		{"getMusicDirectory", with(me, "id", albumID), "directory"},
		{"getAlbumList", with(me, "type", "newest"), "albumList"},
		{"getAlbumList2", with(me, "type", "newest"), "albumList2"},
		{"getRandomSongs", me, "randomSongs"},
		{"getSongsByGenre", with(me, "genre", "Ambient"), "songsByGenre"},
		{"getStarred", me, "starred"},
		{"getStarred2", me, "starred2"},
		{"getNowPlaying", me, "nowPlaying"},
		{"search2", with(me, "query", "light"), "searchResult2"},
		{"search3", with(me, "query", "light"), "searchResult3"},
		{"getPlaylists", me, "playlists"},
		{"getLyrics", with(me, "title", "First Light"), "lyrics"},
		{"getLyricsBySongId", with(me, "id", songID), "lyricsList"},
		{"getPlayQueue", me, ""},
	} {
		root := s.xmlCall(method.name, method.params)
		if root.attr("status") != "ok" || method.element != "" && len(root.children(method.element)) != 1 {
			t.Errorf("%s as XML: %+v", method.name, root)
		}
	}
	if folders := s.xmlCall("getMusicFolders", me).children("musicFolders")[0].children("musicFolder"); len(folders) != 1 ||
		folders[0].attr("id") != folderID {
		t.Errorf("XML music folders: %+v", folders)
	}

	// Cover art, at a size.
	answer := s.request(http.MethodGet, "getCoverArt", with(me, "id", albumID, "size", "64"), nil)
	if answer.status != http.StatusOK || !strings.HasPrefix(answer.header.Get("Content-Type"), "image/") {
		t.Errorf("cover art: %d %s", answer.status, answer.header.Get("Content-Type"))
	}
	if answer := s.call("getCoverArt", with(me, "id", "00000000000000000000000000000001")); answer.errorCode() != ssNotFound {
		t.Errorf("the cover art of nothing: %s", answer.body)
	}
}

// paged pages method one item at a time, its size in sizeKey and its
// offset in offsetKey, until a page comes empty, and returns the items of
// each page, at key of element.
func (s subsonicSuite) paged(me url.Values, method, element, key, sizeKey, offsetKey string, params ...string) []map[string]any {
	s.t.Helper()
	var all []map[string]any
	for offset := range 50 {
		page := listAt(object(s.ok(method, with(me, append(params, sizeKey, "1", offsetKey, strconv.Itoa(offset))...)), element), key)
		if len(page) == 0 {
			return all
		}
		if len(page) != 1 {
			s.t.Fatalf("%s at %d: %v", method, offset, page)
		}
		all = append(all, page[0])
	}
	s.t.Fatalf("%s: no end", method)
	return nil
}

// eachOnce reports whether entries hold each identifier once, and their
// field, sorted, is want.
func eachOnce(entries []map[string]any, field string, want []string) bool {
	ids := fieldOf(entries, "id")
	slices.Sort(ids)
	return len(slices.Compact(ids)) == len(entries) && slices.Equal(slices.Sorted(slices.Values(fieldOf(entries, field))), want)
}

// Album and song lists page in one order: one at a time, by name and by
// artist, albums whose names the database and Go sort apart (letter case,
// accents, spaces and signs) and six albums of one name each come once,
// and so do their songs.
func TestSubsonicListsPageEachItemOnce(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, false)
	if s.ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	dir := t.TempDir()
	names := []string{"Ab", "Abba", "A Day", "a-ha", "Echo", "Écho Two", "Zed"}
	for i, name := range names {
		band := "Band " + strconv.Itoa(i)
		s.song(dir, band+"/1.flac", 1, "title=Song of "+name, "artist="+band, "album="+name, "track=1")
	}
	for i := range 6 {
		band := "Group " + strconv.Itoa(i)
		s.song(dir, band+"/1.flac", 1, "title=Hit "+strconv.Itoa(i), "artist="+band, "album=Greatest Hits", "track=1")
		names = append(names, "Greatest Hits")
	}
	slices.Sort(names)
	s.scanned("Albums", dir)
	_, password := s.listener("alex", "Car", nil)
	me := signedIn("alex", password)
	for _, order := range []string{"alphabeticalByName", "alphabeticalByArtist"} {
		albums := s.paged(me, "getAlbumList2", "albumList2", "album", "size", "offset", "type", order)
		if !eachOnce(albums, "name", names) {
			t.Errorf("%s, one at a time: %v", order, fieldOf(albums, "name"))
		}
	}
	songs := s.paged(me, "search3", "searchResult3", "song", "songCount", "songOffset", "query", "", "artistCount", "0", "albumCount", "0")
	if !eachOnce(songs, "album", names) {
		t.Errorf("songs, one at a time: %v", fieldOf(songs, "title"))
	}
}

// What Polyfin does not keep answers empty rather than as an unknown
// method; getUser tells an administrator's role and the user's bitrate
// limit; a folder's playlist shows its first song's cover and lasts as
// long as its songs.
func TestSubsonicAnswersWhatItLacksEmpty(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, false)
	if s.ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	dir := t.TempDir()
	s.song(dir, "Duo/Pair/1 One.flac", 2, "title=One", "artist=Duo", "album=Pair", "track=1")
	s.song(dir, "Duo/Pair/2 Two.flac", 3, "title=Two", "artist=Duo", "album=Pair", "track=2")
	if out, err := exec.Command(s.ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", "color=c=blue:s=256x256", "-frames:v", "1",
		filepath.Join(dir, "Duo", "Pair", "cover.png")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "Mix.m3u"), []byte("Duo/Pair/1 One.flac\nDuo/Pair/2 Two.flac\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.scanned("Mixes", dir)
	_, password := s.listener("alex", "Car", func(c *accounts.UserChanges) { c.MaxBitrate = new(160_000) })
	_, rootPassword := s.listener("root", "Desk", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	me := signedIn("alex", password)
	for _, c := range []struct{ method, element, list string }{
		{"getArtistInfo2", "artistInfo2", ""},
		{"getAlbumInfo2", "albumInfo", ""},
		{"getTopSongs", "topSongs", "song"},
		{"getSimilarSongs2", "similarSongs2", "song"},
		{"getScanStatus", "scanStatus", ""},
		{"getInternetRadioStations", "internetRadioStations", "internetRadioStation"},
		{"getPodcasts", "podcasts", "channel"},
		{"getBookmarks", "bookmarks", "bookmark"},
	} {
		answer := s.ok(c.method, with(me, "id", "00000000000000000000000000000001", "artist", "Duo"))
		found, ok := answer[c.element].(map[string]any)
		if list, isList := found[c.list].([]any); !ok || c.list != "" && (!isList || len(list) != 0) {
			t.Errorf("%s: %v", c.method, answer)
		}
		if root := s.xmlCall(c.method, with(me, "id", "00000000000000000000000000000001")); root.attr("status") != "ok" ||
			len(root.children(c.element)) != 1 {
			t.Errorf("%s as XML: %+v", c.method, root)
		}
	}
	if status := object(s.ok("getScanStatus", me), "scanStatus"); status["scanning"] != false {
		t.Errorf("scan status: %v", status)
	}

	user := object(s.ok("getUser", with(me, "username", "alex")), "user")
	if user["adminRole"] != false || user["maxBitRate"] != float64(160) {
		t.Errorf("a member: %v", user)
	}
	root := object(s.ok("getUser", with(signedIn("root", rootPassword), "username", "root")), "user")
	if root["adminRole"] != true || root["maxBitRate"] != nil {
		t.Errorf("an administrator: %v", root)
	}

	lists := listAt(object(s.ok("getPlaylists", me), "playlists"), "playlist")
	if len(lists) != 1 || lists[0]["name"] != "Mix" || lists[0]["songCount"] != float64(2) || lists[0]["duration"] != float64(5) {
		t.Fatalf("a folder's playlist: %v", lists)
	}
	list := object(s.ok("getPlaylist", with(me, "id", lists[0]["id"].(string))), "playlist")
	entries := listAt(list, "entry")
	if len(entries) != 2 || lists[0]["coverArt"] != entries[0]["id"] || list["coverArt"] != entries[0]["id"] || list["duration"] != float64(5) {
		t.Errorf("a folder's playlist read: %v", list)
	}
	answer := s.request(http.MethodGet, "getCoverArt", with(me, "id", lists[0]["coverArt"].(string)), nil)
	if answer.status != http.StatusOK || answer.errorCode() != -1 {
		t.Errorf("a folder's playlist's cover: %d %s", answer.status, answer.body[:min(len(answer.body), 200)])
	}
}
