package jellyfin

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/mosaic"
)

// coverColors are the colors of coverAddon's images, by name.
var coverColors = map[string]color.RGBA{
	"amber": {R: 230, G: 20, B: 20, A: 255}, "birch": {R: 20, G: 200, B: 20, A: 255}, "cobalt": {R: 20, G: 20, B: 230, A: 255},
	"dune": {R: 230, G: 220, B: 20, A: 255}, "ember": {R: 220, G: 20, B: 220, A: 255}, "grey": {R: 128, G: 128, B: 128, A: 255},
}

// newCoverAddon is a music addon of five albums, Amber, Birch, Cobalt,
// Dune and Echo, whose songs give their album's cover as their own, each
// of one color, as most addons do; but Cobalt's song gives a grey picture
// of its own, while Cobalt's page gives its cover. It returns the address
// of its manifest.
func newCoverAddon(t *testing.T) string {
	t.Helper()
	images := map[string][]byte{}
	for name, ink := range coverColors {
		picture := image.NewRGBA(image.Rect(0, 0, 64, 64))
		for x := range 64 {
			for y := range 64 {
				picture.Set(x, y, ink)
			}
		}
		var out bytes.Buffer
		if err := png.Encode(&out, picture); err != nil {
			t.Fatal(err)
		}
		images[name] = out.Bytes()
	}
	var server *httptest.Server
	art := func(name string) string {
		if name == "" {
			return ""
		}
		return server.URL + "/art/" + name + ".png"
	}
	track := func(id, title, album, albumID, artwork string) map[string]any {
		return map[string]any{"id": id, "title": title, "artist": "Velmor", "album": album, "albumId": albumID, "duration": 10,
			"artworkURL": art(artwork)}
	}
	tracks := func() []any {
		return []any{track("a1", "Amber One", "Amber", "amber", "amber"), track("a2", "Amber Two", "Amber", "amber", "amber"),
			track("b1", "Birch One", "Birch", "birch", "birch"), track("c1", "Cobalt One", "Cobalt", "cobalt", "grey"),
			track("d1", "Dune One", "Dune", "dune", "dune"), track("e1", "Echo One", "Echo", "echo", "ember")}
	}
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch path := r.URL.Path; {
		case path == "/manifest.json":
			answer(map[string]any{"id": "com.example.palette", "name": "Palette", "version": "1.0.0", "resources": []string{"search", "stream"},
				"types": []string{"track", "album", "artist"}, "catalogs": []any{}})
		case path == "/search":
			answer(map[string]any{"tracks": tracks()})
		case path == "/album/cobalt":
			answer(map[string]any{"id": "cobalt", "title": "Cobalt", "artist": "Velmor", "artworkURL": art("cobalt"),
				"tracks": []any{track("c1", "Cobalt One", "Cobalt", "cobalt", "grey")}})
		case strings.HasPrefix(path, "/art/"):
			picture, ok := images[strings.TrimSuffix(strings.TrimPrefix(path, "/art/"), ".png")]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(picture)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/manifest.json"
}

// inkAt reports whether the color at x, y of picture is ink's, give or
// take what JPEG changes.
func inkAt(picture image.Image, x, y int, ink color.RGBA) bool {
	r, g, b, _ := picture.At(x, y).RGBA()
	within := func(got uint32, want uint8) bool { return int(got>>8)-int(want) < 40 && int(want)-int(got>>8) < 40 }
	return within(r, ink.R) && within(g, ink.G) && within(b, ink.B)
}

// cacheControl asks for path with authorization, if any, and returns the
// answer's status and Cache-Control.
func cacheControl(t *testing.T, s testServer, path, authorization string) (int, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.url+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	return response.StatusCode, response.Header.Get("Cache-Control")
}

// pictureOf decodes an image the server answered.
func pictureOf(t *testing.T, body []byte) image.Image {
	t.Helper()
	picture, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("not an image: %v", err)
	}
	return picture
}

// A playlist of songs, made from a music app, shows a square image of its
// first albums' covers, each once, as Jellyfin draws its music playlists':
// four in a grid, a song giving its album's cover, once known, before its
// own, or with fewer the first alone, filling the image. Music apps that
// ask for it by the playlist's identifier alone, with their sign-in, get
// the image the user is shown, which no shared cache may keep for others;
// nobody else does. A user under parental control is shown the Playlists
// emblem, as for other generated images.
func TestMusicPlaylistsShowTheirAlbumsCovers(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	token, user, _ := listening(t, s, newCoverAddon(t))
	var found QueryResult
	s.get(t, "/Items?userId="+user+"&searchTerm=velmor&IncludeItemTypes=Audio&Recursive=true", token, &found)
	songs := map[string]string{}
	for _, item := range found.Items {
		songs[item.Name] = item.Id
		if item.Name == "Cobalt One" {
			// Its album opened reads its page, which gives its cover.
			var album BaseItemDto
			if status := s.get(t, "/Users/"+user+"/Items/"+item.AlbumId, token, &album); status != http.StatusOK || album.ImageTags["Primary"] == "" {
				t.Fatalf("Cobalt: %d %v", status, album.ImageTags)
			}
		}
	}
	ids := func(names ...string) []string {
		result := make([]string, len(names))
		for i, name := range names {
			if result[i] = songs[name]; result[i] == "" {
				t.Fatalf("no song %s among %v", name, songs)
			}
		}
		return result
	}
	drive := s.createPlaylist(t, token, map[string]any{"Name": "Drive", "UserId": user, "MediaType": "Audio", "IsPublic": true,
		"Ids": ids("Amber One", "Amber Two", "Cobalt One", "Birch One", "Dune One", "Echo One")})
	pair := s.createPlaylist(t, token, map[string]any{"Name": "Pair", "UserId": user, "MediaType": "Audio",
		"Ids": ids("Echo One", "Amber One")})
	emblem := library.ImageTag(library.EmblemImage(mosaic.EmblemPlaylists).URL())
	listed := func(token string) map[string]BaseItemDto {
		t.Helper()
		var result QueryResult
		s.get(t, "/Items?includeItemTypes=Playlist&recursive=true&mediaTypes=Audio", token, &result)
		return byName(result.Items)
	}
	lists := listed(token)
	for _, c := range []struct {
		id, name string
		check    func(image.Image) bool
	}{
		{drive, "Drive", func(p image.Image) bool {
			return inkAt(p, 250, 250, coverColors["amber"]) && inkAt(p, 750, 250, coverColors["cobalt"]) &&
				inkAt(p, 250, 750, coverColors["birch"]) && inkAt(p, 750, 750, coverColors["dune"])
		}},
		{pair, "Pair", func(p image.Image) bool {
			return inkAt(p, 20, 20, coverColors["ember"]) && inkAt(p, 500, 500, coverColors["ember"]) && inkAt(p, 980, 980, coverColors["ember"])
		}},
	} {
		list := lists[c.name]
		tag := list.ImageTags["Primary"]
		if tag == "" || tag == emblem || aspectRatio(list) != 1 {
			t.Errorf("%s: %v, aspect ratio %v; want a square image of its own", c.name, list.ImageTags, aspectRatio(list))
			continue
		}
		body := primary(t, s, c.id, tag)
		if picture := pictureOf(t, body); picture.Bounds() != image.Rect(0, 0, mosaic.CoverSize, mosaic.CoverSize) || !c.check(picture) {
			t.Errorf("%s's image: %v, not its covers", c.name, picture.Bounds())
		}
		// Asked for without its tag, as a music app asks, with the user's
		// sign-in.
		status, untagged := s.call(http.MethodGet, "/Items/"+c.id+"/Images/Primary?format=jpg&quality=90&MaxWidth=1000&MaxHeight=1000",
			app("phone", token), nil)
		if status != http.StatusOK || !bytes.Equal(untagged, body) {
			t.Errorf("%s asked for without its tag: %d", c.name, status)
		}
		if status, cache := cacheControl(t, s, "/Items/"+c.id+"/Images/Primary", app("phone", token)); status != http.StatusOK ||
			!strings.HasPrefix(cache, "private,") {
			t.Errorf("%s asked for without its tag: %d, Cache-Control %q, want private", c.name, status, cache)
		}
		if status, cache := cacheControl(t, s, "/Items/"+c.id+"/Images/Primary?tag="+tag, ""); status != http.StatusOK ||
			!strings.HasPrefix(cache, "public,") {
			t.Errorf("%s asked for by its tag: %d, Cache-Control %q, want public", c.name, status, cache)
		}
		if status, _ := s.call(http.MethodGet, "/Items/"+c.id+"/Images/Primary", "", nil); status != http.StatusNotFound {
			t.Errorf("%s asked for without its tag nor a sign-in: %d", c.name, status)
		}
	}

	// Another user sees the public playlist only.
	s.user("sam", nil)
	sam := s.signIn("sam", "phone")
	if status, _ := s.call(http.MethodGet, "/Items/"+pair+"/Images/Primary", app("phone", sam), nil); status != http.StatusNotFound {
		t.Errorf("another user's private playlist asked for without its tag: %d", status)
	}
	if status, _ := s.call(http.MethodGet, "/Items/"+drive+"/Images/Primary", app("phone", sam), nil); status != http.StatusOK {
		t.Errorf("a public playlist asked for by another user without its tag: %d", status)
	}

	// Under parental control: the emblem, wide.
	s.user("kid", func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{MaxRating: new(13)} })
	kid := s.signIn("kid", "phone")
	if got := listed(kid)["Drive"]; got.ImageTags["Primary"] != emblem || aspectRatio(got) != 16.0/9.0 {
		t.Errorf("Drive under parental control: %v %v", got.ImageTags, aspectRatio(got))
	}
	status, body := s.call(http.MethodGet, "/Items/"+drive+"/Images/Primary", app("phone", kid), nil)
	if status != http.StatusOK || pictureOf(t, body).Bounds() != image.Rect(0, 0, 1920, 1080) {
		t.Errorf("Drive under parental control, asked for without its tag: %d", status)
	}
	if status, cache := cacheControl(t, s, "/Items/"+drive+"/Images/Primary", app("phone", kid)); status != http.StatusOK ||
		!strings.HasPrefix(cache, "private,") {
		t.Errorf("Drive under parental control, asked for without its tag: %d, Cache-Control %q, want private", status, cache)
	}
}

// A Subsonic app gets a playlist's own image as its cover, the songs of a
// local music folder too, as the Jellyfin API shows it: square, of its
// first album's cover. A user under parental control, shown no generated
// image, gets its first song's artwork, as before.
func TestSubsonicPlaylistsCoverIsTheirImage(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	alexUser, alexPassword := s.listener("alex", "Car", nil)
	_, kidPassword := s.listener("kid", "Tablet", func(c *accounts.UserChanges) {
		c.Parental = &accounts.ParentalControl{MaxRating: new(13)}
	})
	alex, kid := signedIn("alex", alexPassword), signedIn("kid", kidPassword)
	ids := s.songIDs(alex)
	list := object(s.ok("createPlaylist", with(alex, "name", "Road", "songId", ids["Far Call"], "songId", ids["First Light"])), "playlist")
	id := list["id"].(string)
	s.ok("updatePlaylist", with(alex, "playlistId", id, "public", "true"))
	red := color.RGBA{R: 255, A: 255}
	cover := func(who string, me url.Values, want image.Rectangle) {
		t.Helper()
		lists := listAt(object(s.ok("getPlaylists", me), "playlists"), "playlist")
		if len(lists) != 1 || lists[0]["coverArt"] != id {
			t.Fatalf("%s's playlists: %v", who, lists)
		}
		answer := s.request(http.MethodGet, "getCoverArt", with(me, "id", id), nil)
		if answer.status != http.StatusOK {
			t.Fatalf("%s's cover: %d %s", who, answer.status, answer.body[:min(len(answer.body), 200)])
		}
		if picture := pictureOf(t, answer.body); picture.Bounds() != want || !inkAt(picture, want.Dx()/2, want.Dy()/2, red) {
			t.Errorf("%s's cover: %v", who, picture.Bounds())
		}
	}
	cover("alex", alex, image.Rect(0, 0, mosaic.CoverSize, mosaic.CoverSize))
	cover("kid", kid, image.Rect(0, 0, 256, 256))

	// The Jellyfin API shows alex the same image.
	token := s.signIn("alex", "phone")
	var shown BaseItemDto
	if status := s.get(t, "/Users/"+alexUser.ID.String()+"/Items/"+id, token, &shown); status != http.StatusOK || shown.ImageTags["Primary"] == "" ||
		aspectRatio(shown) != 1 {
		t.Errorf("the playlist through the Jellyfin API: %d %v %v", status, shown.ImageTags, aspectRatio(shown))
	}
}
