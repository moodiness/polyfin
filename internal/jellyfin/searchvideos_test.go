package jellyfin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/moodiness/polyfin/internal/stremio"
)

// The web player makes a separate request for Videos. A catalog of
// downloads lists folders and videos together. Only the descriptions
// tell the player which of them play directly.
func TestSearchFindsAVideoAfterAFolder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		limit      int
		separate   bool
		videoFirst bool
	}{
		{name: "web search with a later catalog", limit: 100, separate: true},
		{name: "one result from the same catalog", limit: 1},
		{name: "one video already fits", limit: 1, videoFirst: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newTestServer(t, 10)
			catalog := searchCatalog("other", "downloads")
			a := stremio.Manifest{ID: "downloads", Name: "Downloads", Version: "1", Types: []string{"other"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}}, Catalogs: []stremio.Catalog{catalog}}
			if tc.separate {
				a.Catalogs = append(a.Catalogs, searchCatalog("other", "clips"))
			}
			folder := stremio.Meta{ID: "album", Type: "other", Name: "Lantern"}
			video := stremio.Meta{ID: "clip", Type: "other", Name: "Lantern clips"}
			if tc.videoFirst {
				folder.Name, video.Name = video.Name, folder.Name
			}
			described := make(chan struct{})
			release := sync.OnceFunc(func() { close(described) })
			var requests, folders atomic.Int32
			installServed(t, s, a, func(w http.ResponseWriter, r *http.Request) {
				path := r.URL.Path
				switch {
				case strings.HasPrefix(path, "/catalog/other/downloads/"):
					list := []stremio.Meta{folder}
					if tc.videoFirst {
						list = []stremio.Meta{video, folder}
					} else if !tc.separate {
						list = append(list, video)
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"metas": list})
				case strings.HasPrefix(path, "/catalog/other/clips/"):
					requests.Add(1)
					// The first page has already ended the catalog wait when
					// the server asks whether its only result is a folder.
					select {
					case <-described:
					case <-r.Context().Done():
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{video}})
				case path == "/meta/other/album.json":
					folders.Add(1)
					release()
					m := folder
					m.Videos = []stremio.Video{{ID: "part", Title: "Part one"}}
					_ = json.NewEncoder(w).Encode(map[string]any{"meta": m})
				case path == "/meta/other/clip.json":
					_ = json.NewEncoder(w).Encode(map[string]any{"meta": video})
				default:
					http.NotFound(w, r)
				}
			})
			t.Cleanup(release)
			s.user("viewer", nil)
			token := s.signIn("viewer", "web")
			q := fmt.Sprintf("/Items?recursive=true&searchTerm=lantern&excludeItemTypes=Movie&excludeItemTypes=Episode&excludeItemTypes=TvChannel&mediaTypes=Video&limit=%d", tc.limit)
			var got QueryResult
			if status := s.get(t, q, token, &got); status != http.StatusOK || len(got.Items) != 1 || got.Items[0].Type != "Video" || got.Items[0].Name != video.Name {
				t.Fatalf("first search returned %d and %v", status, itemNames(got.Items))
			}
			if tc.videoFirst && folders.Load() != 0 {
				t.Error("search described a folder beyond the requested page")
			}
			if tc.separate && requests.Load() != 1 {
				t.Errorf("the second catalog was asked %d times", requests.Load())
			}
		})
	}
}
