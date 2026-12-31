package jellyfin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/stremio"
)

// Three catalogs give different IDs for one movie. A TV can ask for as
// little as one result and still needs both versions on that item.
func TestSearchOpensOneMovieWithBothStreamAddons(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	for i, fields := range []map[string]any{
		{"id": "tt423"},
		{"id": "tmdb:17"},
		{"id": "shelf:22", "imdb_id": "tt423", "tmdb_id": 17},
	} {
		id := [...]string{"first", "second", "last"}[i]
		fields["type"], fields["name"], fields["year"] = "movie", "Summit", 2009
		installServed(t, s, stremio.Manifest{ID: id, Name: id, Version: "1", Types: []string{"movie"},
			Resources: []stremio.Resource{{Name: "catalog"}}, Catalogs: []stremio.Catalog{searchCatalog("movie", id)}},
			func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"metas": []any{fields}})
			})
	}
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("movie"))
	}))
	t.Cleanup(files.Close)
	for _, source := range []struct{ name, prefix, id string }{{"First", "tt", "tt423"}, {"Second", "tmdb:", "tmdb:17"}} {
		installServed(t, s, stremio.Manifest{ID: source.name, Name: source.name, Version: "1", Types: []string{"movie"},
			Resources: []stremio.Resource{{Name: "stream", IDPrefixes: []string{source.prefix}}}},
			func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/stream/movie/"+source.id+".json" {
					http.NotFound(w, r)
					return
				}
				stream := stremio.Stream{Name: source.name, URL: files.URL + "/" + source.name + ".mp4", BehaviorHints: stremio.StreamBehavior{Filename: source.name + ".mp4"}}
				_ = json.NewEncoder(w).Encode(map[string]any{"streams": []stremio.Stream{stream}})
			})
	}
	p := playbackSetup{testServer: s, user: s.user("viewer", nil)}
	token := s.signIn("viewer", "tv")
	var found QueryResult
	s.get(t, "/Items?Recursive=true&IncludeItemTypes=Movie&SearchTerm=Summit&Limit=1", token, &found)
	if len(found.Items) != 1 || found.Items[0].Name != "Summit" {
		t.Fatalf("results %v", itemNames(found.Items))
	}
	// The test server runs without ffprobe. Use the same recorded
	// analysis for both files so the TV can play either one.
	for _, version := range p.versionsOf(t, found.Items[0].Id) {
		p.analyzed(t, version, "h264-aac-mp4")
	}
	answer := s.playbackInfo(t, "tv", token, found.Items[0].Id, nil)
	if len(answer.MediaSources) != 2 || answer.MediaSources[0].Id == answer.MediaSources[1].Id {
		t.Fatalf("PlaybackInfo returned %d sources, error %q", len(answer.MediaSources), answer.ErrorCode)
	}
	names := hintNames(hints(t, s, token, "SearchTerm=Summit&IncludeItemTypes=Movie"))
	if !slices.Equal(names, []string{"Movie Summit"}) {
		t.Fatalf("hints %v", names)
	}
}
