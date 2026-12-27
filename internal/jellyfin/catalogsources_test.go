package jellyfin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/stremio"
)

func TestCatalogReportsUnavailableSourcesAndRecovers(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	start := time.Now()
	var elapsed atomic.Int64
	s.library.SetClock(func() time.Time { return start.Add(time.Duration(elapsed.Load())) })
	var calls atomic.Int32
	var available atomic.Bool
	installServed(t, s, stremio.Manifest{ID: "first", Name: "First", Version: "1", Types: []string{"movie"},
		Resources: []stremio.Resource{{Name: "catalog"}}, Catalogs: []stremio.Catalog{searchCatalog("movie", "search")}},
		func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			switch {
			case strings.Contains(r.URL.Path, "Empty"):
				fmt.Fprint(w, `{"metas":[]}`)
			case !available.Load():
				fmt.Fprint(w, `{"error":"private provider message"}`)
			default:
				fmt.Fprint(w, `{"metas":[{"id":"tt123658","name":"Harbor","type":"movie"}]}`)
			}
		})
	user := s.user("member", nil)
	check := func(term string, incomplete bool, items int, requests int32) {
		t.Helper()
		page, err := s.handler.CatalogAvailability(t.Context(), user, CatalogQuery{Search: term})
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(page)
		if err != nil || strings.Contains(string(data), "private provider") || strings.Contains(string(data), "127.0.0.1") {
			t.Fatalf("unsafe page %s, %v", data, err)
		}
		if len(page.Items) != items || page.SourcesIncomplete != incomplete || calls.Load() != requests {
			t.Fatalf("%s: %s (%d calls), want %d items, incomplete %t and %d calls", term, data, calls.Load(), items, incomplete, requests)
		}
	}
	check("Harbor", true, 0, 1)
	available.Store(true)
	for range 8 {
		check("Harbor", true, 0, 1)
	}
	check("Empty", false, 0, 2)
	elapsed.Add(int64(5 * time.Second))
	check("Harbor", false, 1, 3)
	check("Harbor", false, 1, 3)
	check("Empty", false, 0, 3)
}
