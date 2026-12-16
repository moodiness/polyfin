package jellyfin

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"testing"
)

// quantTables returns the quantization tables of a JPEG, which tell the
// quality it was encoded at, or nil.
func quantTables(body []byte) []byte {
	for i := 2; i+4 <= len(body) && body[i] == 0xff; {
		length := int(binary.BigEndian.Uint16(body[i+2:]))
		if body[i+1] == 0xdb && i+2+length <= len(body) {
			return body[i+4 : i+2+length]
		}
		i += 2 + length
	}
	return nil
}

// tablesAt returns the quantization tables of a JPEG encoded at quality.
func tablesAt(t *testing.T, quality int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, image.NewRGBA(image.Rect(0, 0, 8, 8)), &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return quantTables(out.Bytes())
}

// Music apps get artwork at least as large as they ask for, at the
// quality they ask for. jellyfin-web asks for the image of its square
// music cards as a box to fill and crops the image to it: a wide image,
// such as a song's video still, is resized to the box's height, as on
// Jellyfin, so that the crop is as sharp as a square cover. A resize is
// encoded at the app's quality, else at Jellyfin's default.
func TestMusicArtworkIsResizedAsAppsAsk(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	pictures := map[string][]byte{"/art/still.jpg": jpegOf(t, 1280, 720), "/art/cover.jpg": jpegOf(t, 800, 800)}
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		art := "http://" + r.Host + "/art/"
		switch r.URL.Path {
		case "/manifest.json":
			answer(map[string]any{"id": "com.example.stills", "name": "Stills", "version": "1.0.0", "resources": []string{"search", "stream"},
				"types": []string{"track", "album"}, "catalogs": []any{}})
		case "/search":
			answer(map[string]any{
				"tracks": []any{map[string]any{"id": "v1", "title": "Neon Harbor Live", "artist": "Lumen Drift", "duration": 10,
					"artworkURL": art + "still.jpg"}},
				"albums": []any{map[string]any{"id": "a1", "title": "Paper Harbor", "artist": "Lumen Drift", "artworkURL": art + "cover.jpg"}}})
		default:
			picture, ok := pictures[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(picture)
		}
	}))
	t.Cleanup(addon.Close)
	token, user, _ := listening(t, s, addon.URL+"/manifest.json")
	var found QueryResult
	s.get(t, "/Items?userId="+user+"&searchTerm=harbor&IncludeItemTypes=Audio,MusicAlbum&Recursive=true", token, &found)
	items := byName(found.Items)
	song, album := items["Neon Harbor Live"], items["Paper Harbor"]
	if song.ImageTags["Primary"] == "" || album.ImageTags["Primary"] == "" {
		t.Fatalf("artwork: song %v, album %v", song.ImageTags, album.ImageTags)
	}
	ask := func(item BaseItemDto, query string) (image.Config, []byte) {
		t.Helper()
		status, body := s.call(http.MethodGet, "/Items/"+item.Id+"/Images/Primary?"+query+"&tag="+item.ImageTags["Primary"], "", nil)
		config, err := jpeg.DecodeConfig(bytes.NewReader(body))
		if status != http.StatusOK || err != nil {
			t.Fatalf("%s?%s: %d %v", item.Name, query, status, err)
		}
		return config, quantTables(body)
	}

	// jellyfin-web's square cards at 1 and 2 device pixels per pixel.
	for _, box := range []int{207, 414} {
		query := fmt.Sprintf("fillHeight=%d&fillWidth=%d&quality=96", box, box)
		config, _ := ask(song, query)
		if skew := config.Width*9 - config.Height*16; config.Height < box || config.Width < box || skew < -16 || skew > 16 {
			t.Errorf("the still for a box of %d: %dx%d, want at least %d high, 16:9", box, config.Width, config.Height, box)
		}
	}
	// The cover resized for jellyfin-web, at its quality, and for an app
	// that names no quality.
	want96, want90 := tablesAt(t, 96), tablesAt(t, defaultQuality)
	if config, tables := ask(album, "fillHeight=414&fillWidth=414&quality=96"); config.Width != 480 || !bytes.Equal(tables, want96) {
		t.Errorf("the cover for jellyfin-web: %dx%d, at quality 96 %v", config.Width, config.Height, bytes.Equal(tables, want96))
	}
	if config, tables := ask(album, "maxWidth=300&maxHeight=300"); config.Width != 320 || !bytes.Equal(tables, want90) {
		t.Errorf("the cover without a quality: %dx%d, at quality %d %v", config.Width, config.Height, defaultQuality, bytes.Equal(tables, want90))
	}
}
