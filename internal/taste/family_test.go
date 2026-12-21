package taste

import (
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

func TestTogetherBalancesViewersAndLeavesOutPrivateOrVetoedTitles(t *testing.T) {
	t.Parallel()
	title := func(i byte, genre string) library.Item {
		return library.Item{ID: accounts.ID{i}, Name: genre, Genres: []string{genre}}
	}
	polar, shared, veto, private := title(1, "Race"), title(2, "Nature"), title(3, "Horror"), title(4, "Personal")
	profile := func(race float64) Profile {
		return Profile{Positive: 8, Liked: 5, Affinities: map[Facet]map[string]Affinity{FacetGenre: {"nature": {Weight: 0.5}, "race": {Weight: race}}}}
	}
	a := Viewer{Profile: profile(10), Items: []library.Item{private, polar, veto, shared, shared}}
	b := Viewer{Profile: profile(-1), Items: []library.Item{polar, shared, veto}}
	c := Viewer{Profile: Profile{Affinities: map[Facet]map[string]Affinity{FacetGenre: {"horror": {Against: 4, Weight: -3}}}}, Items: []library.Item{veto, polar, shared}}
	for _, viewers := range [][]Viewer{{a, b, c}, {c, a, b}, {b, a, c}} {
		got := Together(viewers, 12)
		if len(got) != 2 || got[0].ID != shared.ID || got[1].ID != polar.ID {
			t.Fatalf("picks: %+v", got)
		}
	}
	if got := Together([]Viewer{a}, 12); len(got) != 0 {
		t.Fatal("one viewer is not a family")
	}
	cold := []Viewer{{Items: []library.Item{polar, shared}}, {Items: []library.Item{shared, polar}}}
	if got := Together(cold, 1); len(got) != 1 || got[0].ID != polar.ID {
		t.Fatalf("catalog tie: %+v", got)
	}
	cold[1].Items = nil
	if got := Together(cold, 12); len(got) != 0 {
		t.Fatal("must not fall back to another member's titles")
	}
}
