package jellyfin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/userdata"
)

// A season of 150 episodes, the first 60 played, narrowed to those not
// played: every page lists them on to the season's last episode, out of
// the same total, whatever its limit.
func TestASeasonPastAPageListsItsUnplayedEpisodes(t *testing.T) {
	t.Parallel()
	show := stremio.Meta{ID: "tt0200", Type: "series", Name: "Long Show", ReleaseInfo: "2010"}
	for e := 1; e <= 150; e++ {
		show.Videos = append(show.Videos, stremio.Video{ID: fmt.Sprintf("tt0200:1:%d", e), Title: fmt.Sprintf("Episode %03d", e), Season: 1,
			Episode: stremio.Number(e), Released: "2010-06-16T00:00:00.000Z"})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.EscapedPath(); {
		case path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "long", Name: "Long", Version: "1", Types: []string{"series"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}}, Catalogs: []stremio.Catalog{{Type: "series", ID: "shows", Name: "Shows"}}})
		case strings.HasPrefix(path, "/catalog/series/shows"):
			preview := show
			preview.Videos = nil
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": []stremio.Meta{preview}})
		case path == "/meta/series/tt0200.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": show})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	s := newTestServer(t, 10)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), server.URL+"/manifest.json", false); err != nil {
		t.Fatal(err)
	}
	member := s.user("member", nil)
	token := s.signIn("member", "tv")
	var shows, seasons, episodes QueryResult
	if status := s.get(t, "/Items?ParentId="+s.viewIDs(t, token)["Shows"], token, &shows); status != http.StatusOK || len(shows.Items) != 1 {
		t.Fatalf("shows: %d %v", status, itemNames(shows.Items))
	}
	if status := s.get(t, "/Items?ParentId="+shows.Items[0].Id, token, &seasons); status != http.StatusOK || len(seasons.Items) != 1 {
		t.Fatalf("seasons: %d %v", status, itemNames(seasons.Items))
	}
	season := seasons.Items[0].Id
	if status := s.get(t, "/Items?ParentId="+season+"&Limit=200", token, &episodes); status != http.StatusOK || len(episodes.Items) != 150 {
		t.Fatalf("episodes: %d, %d", status, len(episodes.Items))
	}
	seriesID, _ := accounts.ParseID(shows.Items[0].Id)
	seasonID, _ := accounts.ParseID(season)
	var played []userdata.Item
	for _, e := range episodes.Items[:60] {
		id, _ := accounts.ParseID(e.Id)
		played = append(played, userdata.Item{ID: id, Series: seriesID, Season: seasonID})
	}
	if _, err := userdata.New(s.pool).Change(t.Context(), member.ID, played, func(d *userdata.Data) { d.Played, d.PlayCount = true, 1 }); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{50, 100} {
		var listed []string
		for start := 0; start < 150; start += limit {
			var page QueryResult
			query := fmt.Sprintf("/Items?ParentId=%s&Filters=IsUnplayed&StartIndex=%d&Limit=%d", season, start, limit)
			if status := s.get(t, query, token, &page); status != http.StatusOK || page.TotalRecordCount != 90 {
				t.Fatalf("%s: %d, %d titles out of %d", query, status, len(page.Items), page.TotalRecordCount)
			}
			listed = append(listed, itemNames(page.Items)...)
		}
		if len(listed) != 90 || listed[0] != "Episode 061" || listed[89] != "Episode 150" {
			t.Errorf("by %d: %d episodes, %v", limit, len(listed), listed[:min(3, len(listed))])
		}
	}
}
