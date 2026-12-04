package library

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

// A shared genre weighs more the rarer it is among the candidates: of two
// titles that share as many genres with a music comedy-drama, the one that
// shares its music ranks above the one that shares its comedy, which many
// candidates have. A genre every candidate shares weighs Jellyfin's 10, a
// rare one at most 30, below a shared director.
func TestSimilarWeighsSharedGenresByRarity(t *testing.T) {
	t.Parallel()
	title := Item{Name: "Title", Genres: []string{"Drama", "Comedy", "Music"}, ProductionYear: 2010}
	candidates := []Item{
		{Name: "Comedy", Genres: []string{"Drama", "comedy"}, ProductionYear: 2010},
		{Name: "Music", Genres: []string{"Drama", "Music"}, ProductionYear: 2010},
	}
	for i := range 10 {
		genres := []string{"Drama"}
		if i%2 == 0 {
			genres = append(genres, "Comedy")
		}
		candidates = append(candidates, Item{Name: fmt.Sprint("Other ", i), Genres: genres, ProductionYear: 1990})
	}
	scores := genreScores(title, len(candidates), func(i int) []string { return candidates[i].Genres })
	comedy, music := similarity(title, candidates[0], scores[0]), similarity(title, candidates[1], scores[1])
	if music <= comedy {
		t.Errorf("sharing music %.1f, sharing comedy %.1f: want music first", music, comedy)
	}
	// Drama is every candidate's: 10. Music is 1 of 12's: 10 × (1 + ln 12)
	// is 34.8, held to 30.
	if drama := scores[len(scores)-1]; math.Abs(drama-genreWeight) > 1e-9 {
		t.Errorf("a genre every candidate shares weighs %.2f", drama)
	}
	if got := scores[1] - genreWeight; math.Abs(got-maxGenreWeight) > 1e-9 {
		t.Errorf("a rare genre weighs %.2f", got)
	}
}

// similarPool is a candidate pool as a title's catalogs give it: two
// catalogs of 100 titles each narrowed to Drama, their other genres about
// as often as in a metadata addon's top Drama catalogs, credited.
func similarPool() (Item, []Item) {
	spread := []struct {
		genre string
		every int
	}{{"Comedy", 3}, {"Crime", 5}, {"Action", 6}, {"Romance", 6}, {"Adventure", 8}, {"Biography", 8}, {"Thriller", 9},
		{"History", 10}, {"Mystery", 10}, {"Fantasy", 14}, {"Horror", 21}, {"Music", 21}, {"Sci-Fi", 28}, {"Family", 42}, {"War", 84}}
	candidates := make([]Item, 200)
	for i := range candidates {
		genres := []string{"Drama"}
		// 13 shares no factor with any of the spreads: a genre falls on
		// one candidate in s.every.
		for _, s := range spread {
			if (i*13+len(s.genre))%s.every == 0 {
				genres = append(genres, s.genre)
			}
		}
		candidates[i] = Item{Name: fmt.Sprint("Candidate ", i), Genres: genres, ProductionYear: 1960 + i%60,
			People: []Person{{ID: accounts.ID{1, byte(i % 50)}, Type: "Director"}, {ID: accounts.ID{2, byte(i % 90)}, Type: "Actor"}}}
	}
	title := Item{Name: "Title", Genres: []string{"Drama", "Comedy", "Music"}, ProductionYear: 2001,
		People: []Person{{ID: accounts.ID{1, 7}, Type: "Director"}, {ID: accounts.ID{2, 11}, Type: "Actor"}}}
	return title, candidates
}

// BenchmarkSimilarRanking ranks a pool of 200 candidates, as a title's
// page asks once its catalog pages are read.
func BenchmarkSimilarRanking(b *testing.B) {
	title, candidates := similarPool()
	scores := make([]float64, len(candidates))
	order := make([]int, len(candidates))
	for b.Loop() {
		genres := genreScores(title, len(candidates), func(i int) []string { return candidates[i].Genres })
		for i := range candidates {
			scores[i] = similarity(title, candidates[i], genres[i])
			order[i] = i
		}
		slices.SortStableFunc(order, func(a, c int) int { return cmp.Compare(scores[c], scores[a]) })
	}
}
