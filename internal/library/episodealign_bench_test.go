package library

import (
	"strconv"
	"testing"
	"time"
)

func BenchmarkEpisodeAlignment(b *testing.B) {
	const n = 1200
	start := episodeDay("2000-01-03")
	listed := make(episodeList, n)
	aired := make([]airedEpisode, n)
	for i := range listed {
		day := start.AddDate(0, 0, i*7)
		name := "Episode " + strconv.Itoa(i+1)
		listed[i] = knownEpisode{season: i/50 + 1, number: i%50 + 1, day: day, name: name}
		aired[i] = airedEpisode{place: episodePlace{i/50 + 1, i%50 + 1}, day: day, name: name}
	}
	b.Run("Same", func(b *testing.B) {
		for b.Loop() {
			if alignEpisodes(listedEpisodes(listed), aired) != nil {
				b.Fatal("identical numbering changed")
			}
		}
	})
	for i := range aired {
		aired[i].place = episodePlace{1, i + 1}
		if i%2 == 0 {
			aired[i].day = aired[i].day.Add(24 * time.Hour)
		}
	}
	b.Run("Renumbered", func(b *testing.B) {
		for b.Loop() {
			if got := alignEpisodes(listedEpisodes(listed), aired); len(got) != n || got[n-1] != [4]int{1, n, 24, 50} {
				b.Fatalf("matched %d episodes", len(got))
			}
		}
	})
}
