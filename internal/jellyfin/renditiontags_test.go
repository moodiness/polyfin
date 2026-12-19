package jellyfin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/library"
)

// An app keeps a song's cover by its address, which names its tag, and
// some ask by its tag whether it changed. Copies resized by a Polyfin
// whose resizes were since changed are not kept for good: every image has
// a tag of its own renditions, not the one those versions gave it. An app
// listing the song again asks for the cover at a new address, and one
// asking whether the copy it kept changed gets the new copy.
func TestCopiesResizedBeforeTheRenditionsChangedAreFetchedAgain(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	cover := jpegOf(t, 800, 800)
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch r.URL.Path {
		case "/manifest.json":
			answer(map[string]any{"id": "com.example.covers", "name": "Covers", "version": "1.0.0", "resources": []string{"search", "stream"},
				"types": []string{"track"}, "catalogs": []any{}})
		case "/search":
			answer(map[string]any{"tracks": []any{map[string]any{"id": "t1", "title": "Quiet Lantern", "artist": "Lumen Drift",
				"duration": 10, "artworkURL": "http://" + r.Host + "/art/cover.jpg"}}})
		case "/art/cover.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(cover)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(addon.Close)
	token, user, _ := listening(t, s, addon.URL+"/manifest.json")
	var found QueryResult
	s.get(t, "/Items?userId="+user+"&searchTerm=lantern&IncludeItemTypes=Audio&Recursive=true", token, &found)
	song, ok := byName(found.Items)["Quiet Lantern"]
	if !ok || song.ImageTags["Primary"] == "" {
		t.Fatalf("the song: %+v", found.Items)
	}
	tag := song.ImageTags["Primary"]
	// The tag Polyfin gave the cover up to 0.119.0.
	sum := sha256.Sum256([]byte(addon.URL + "/art/cover.jpg"))
	before := hex.EncodeToString(sum[:16])
	if tag == before {
		t.Errorf("the cover's tag is the one of the copies resized before: %s", tag)
	}
	ask := func(query, etag string) (int, string, []byte) {
		t.Helper()
		request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.url+"/Items/"+song.Id+"/Images/Primary?"+query, nil)
		request.Header.Set("If-None-Match", `"`+etag+`"`)
		response, err := testClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var body bytes.Buffer
		_, _ = body.ReadFrom(response.Body)
		return response.StatusCode, response.Header.Get("ETag"), body.Bytes()
	}
	// An app asking without the tag, whether the copy it kept changed.
	status, etag, body := ask("format=jpg&quality=90&MaxWidth=168&MaxHeight=168", before)
	config, err := jpeg.DecodeConfig(bytes.NewReader(body))
	if status != http.StatusOK || etag != `"`+tag+`"` || err != nil || config.Width != 240 {
		t.Errorf("the copy kept before, asked again: %d, ETag %s, %dx%d %v; want 200, ETag %q, 240 wide", status, etag, config.Width, config.Height, err, tag)
	}
	// The copy it now keeps is answered unchanged.
	if status, _, _ := ask("format=jpg&quality=90&MaxWidth=168&MaxHeight=168", tag); status != http.StatusNotModified {
		t.Errorf("the copy kept now, asked again: %d, want 304", status)
	}
	if status, _, _ := ask("maxWidth=250&maxHeight=250&quality=100&tag="+url.QueryEscape(tag), tag); status != http.StatusNotModified {
		t.Errorf("the copy kept now by its tag, asked again: %d, want 304", status)
	}
}

// rendition is what Polyfin decides to answer a request for an image: the
// original, untouched, or a copy of width by height, of contentType, a
// JPEG's at quality.
type rendition struct {
	width, height int
	contentType   string
	quality       int
	original      bool
}

// The copies apps get of artwork are those of library.ImageRenditions,
// which every image tag folds in: an app keeps an image by its address and
// tag, so that copies resized otherwise would never reach it under the
// same tags. This test pins what Polyfin decides for typical requests,
// the size, format and quality of each answer, or the original: a change
// of them fails it, and goes with a raise of library.ImageRenditions and
// the new decisions recorded under the new version. It cannot see a
// change of the scaler or of the encoders' settings, which must raise the
// version too.
func TestResizedCopiesAreThoseTheirTagsName(t *testing.T) {
	t.Parallel()
	const jpg, pngType = "image/jpeg", "image/png"
	renditions := map[string]map[string]rendition{"2": {
		"cover?fillHeight=207&fillWidth=207&quality=96":            {240, 240, jpg, 96, false},
		"cover?fillHeight=414&fillWidth=414&quality=96":            {480, 480, jpg, 96, false},
		"cover?format=jpg&quality=90&MaxWidth=168&MaxHeight=168":   {240, 240, jpg, 90, false},
		"cover?maxWidth=85&maxHeight=85&quality=90&format=Webp":    {120, 120, jpg, 90, false},
		"cover?maxWidth=250&maxHeight=250&quality=100&format=Webp": {320, 320, jpg, 100, false},
		"cover?maxWidth=300&maxHeight=300":                         {320, 320, jpg, 90, false},
		"cover?maxWidth=1050&maxHeight=1050":                       {800, 800, jpg, 0, true},
		"cover?":                                                   {800, 800, jpg, 0, true},
		"still?fillHeight=207&fillWidth=207&quality=96":            {400, 225, jpg, 96, false},
		"still?maxWidth=400&quality=90":                            {400, 225, jpg, 90, false},
		"poster?fillHeight=360&fillWidth=240&quality=96":           {240, 360, jpg, 96, false},
		"poster?maxHeight=300":                                     {240, 360, jpg, 90, false},
		"logo?maxWidth=300":                                        {320, 107, pngType, 0, false},
		"logo?fillWidth=480&fillHeight=160":                        {480, 160, pngType, 0, false},
	}}
	h := imageHandler("")
	encode := func(width, height int, contentType string) artwork {
		var out bytes.Buffer
		picture := image.NewRGBA(image.Rect(0, 0, width, height))
		var err error
		if contentType == pngType {
			err = png.Encode(&out, picture)
		} else {
			err = jpeg.Encode(&out, picture, &jpeg.Options{Quality: 95})
		}
		if err != nil {
			t.Fatal(err)
		}
		return artwork{body: out.Bytes(), contentType: contentType}
	}
	originals := []struct {
		name          string
		width, height int
		contentType   string
		queries       []string
	}{
		// A square cover, as music apps and the web player ask for it.
		{"cover", 800, 800, jpg, []string{"fillHeight=207&fillWidth=207&quality=96", "fillHeight=414&fillWidth=414&quality=96",
			"format=jpg&quality=90&MaxWidth=168&MaxHeight=168", "maxWidth=85&maxHeight=85&quality=90&format=Webp",
			"maxWidth=250&maxHeight=250&quality=100&format=Webp", "maxWidth=300&maxHeight=300", "maxWidth=1050&maxHeight=1050", ""}},
		// A wide still, cropped to a square card.
		{"still", 1280, 720, jpg, []string{"fillHeight=207&fillWidth=207&quality=96", "maxWidth=400&quality=90"}},
		// A poster, and a transparent logo.
		{"poster", 1000, 1500, jpg, []string{"fillHeight=360&fillWidth=240&quality=96", "maxHeight=300"}},
		{"logo", 900, 300, pngType, []string{"maxWidth=300", "fillWidth=480&fillHeight=160"}},
	}
	got := map[string]rendition{}
	for _, o := range originals {
		original := encode(o.width, o.height, o.contentType)
		for _, raw := range o.queries {
			name := o.name + "?" + raw
			query, _ := url.ParseQuery(raw)
			// What the code decides: the width, and a JPEG's quality.
			width, quality := resizedWidth(query, o.width, o.height), resizedQuality(query)
			answer := original
			if width > 0 {
				resized, err := h.resize(original, width, quality)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				answer = resized
			}
			// What the answer is: its size and format, read from its
			// header, and its type.
			config, format, err := image.DecodeConfig(bytes.NewReader(answer.body))
			if err != nil || "image/"+format != answer.contentType {
				t.Fatalf("%s: a %s answer, decoded as %s, %v", name, answer.contentType, format, err)
			}
			r := rendition{width: config.Width, height: config.Height, contentType: answer.contentType, original: width == 0}
			if !r.original && r.contentType == jpg {
				r.quality = quality
			}
			got[name] = r
		}
	}
	want := renditions[library.ImageRenditions]
	if !maps.Equal(got, want) {
		var differ []string
		for _, name := range slices.Sorted(maps.Keys(got)) {
			if got[name] != want[name] {
				differ = append(differ, fmt.Sprintf("%s: %+v, recorded %+v", name, got[name], want[name]))
			}
		}
		t.Errorf("the copies resized differ from those of renditions %s:\n%s\nRaise library.ImageRenditions, which gives every "+
			"image a new tag, and record these copies under it.", library.ImageRenditions, strings.Join(differ, "\n"))
	}
}
