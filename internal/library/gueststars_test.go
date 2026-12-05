package library

import (
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

// An episode's page lists the guest stars TMDB's answer about its season
// credits it in, at most the settings' cast limit, in billing order; the
// season is asked once for its episodes, and a guest star's page opens.
func TestAnEpisodeListsItsGuestStars(t *testing.T) {
	t.Parallel()
	e := newCreditsEnv(t, "k3y", time.Hour)
	e.service.UseTitleCredits(e.queue)
	e.setting(func(s *accounts.Settings) { s.TMDBCastLimit = 2 })
	tidewater := e.addon.metas["series/tt0882031"]
	tidewater.Videos = []stremio.Video{
		{ID: "tt0882031:1:1", Title: "Pilot", Season: 1, Episode: 1, Released: "2018-01-01T00:00:00Z"},
		{ID: "tt0882031:1:2", Title: "Low Water", Season: 1, Episode: 2, Released: "2018-01-08T00:00:00Z"},
	}
	e.addon.metas["series/tt0882031"] = tidewater
	// TMDB numbers the episodes as the addon does.
	answer := e.tmdb.answers["/tv/2031"].(map[string]any)
	answer["seasons"] = []any{map[string]any{"season_number": 1, "episode_count": 2, "air_date": "2018-01-01"}}
	answer["season/1"] = map[string]any{"episodes": []any{
		map[string]any{"season_number": 1, "episode_number": 1, "name": "Pilot", "air_date": "2018-01-01"},
		map[string]any{"season_number": 1, "episode_number": 2, "name": "Low Water", "air_date": "2018-01-08"},
	}}
	guest := func(id, order int, name, character string) map[string]any {
		return map[string]any{"id": id, "name": name, "character": character, "order": order}
	}
	e.tmdb.answers["/tv/2031/season/1"] = map[string]any{"episodes": []any{
		map[string]any{"episode_number": 1, "guest_stars": []any{guest(71, 0, "Only Pilot", "Ferryman")}},
		map[string]any{"episode_number": 2, "guest_stars": []any{guest(82, 2, "Third Guest", "Clerk"), guest(80, 0, "First Guest", "Captain"),
			guest(81, 1, "Second Guest", "Pilot")}},
	}}

	e.open(e.admin, "Tidewater")
	e.settle()
	episodes, err := e.service.Episodes(t.Context(), e.admin, e.titles["Tidewater"], nil)
	if err != nil || len(episodes) != 2 {
		t.Fatalf("episodes: %d, %v", len(episodes), err)
	}
	var got []string
	for _, p := range e.service.GuestStars(t.Context(), e.admin, episodes[1]) {
		got = append(got, p.Name+"/"+p.Role+"/"+p.Type+"/"+p.TMDB)
	}
	if want := []string{"First Guest/Captain/GuestStar/80", "Second Guest/Pilot/GuestStar/81"}; !slices.Equal(got, want) {
		t.Errorf("guest stars %v, want %v", got, want)
	}
	if guests := e.service.GuestStars(t.Context(), e.admin, episodes[0]); len(guests) != 1 || guests[0].Name != "Only Pilot" {
		t.Errorf("the pilot's guest stars %+v", guests)
	}
	if asked := e.tmdb.requests("/3/tv/2031/season/1?"); len(asked) != 1 {
		t.Errorf("TMDB was asked %v", asked)
	}
	person, err := e.service.Item(t.Context(), e.admin, creditedID("First Guest", "80"))
	if err != nil || person.Name != "First Guest" {
		t.Errorf("the guest star's page: %+v, %v", person, err)
	}
}
