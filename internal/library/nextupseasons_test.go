package library

import (
	"fmt"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

func TestNextUpVerifiesTheWholeSeason(t *testing.T) {
	t.Parallel()
	list := func(show byte, season int, names ...string) *outlinedEpisodes {
		l := &outlinedEpisodes{series: Item{ID: accounts.ID{show}}, now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
		set := &overrideSet{}
		for i, name := range names {
			v := stremio.Video{ID: fmt.Sprintf("tt%d:%d:%d", show, season, i+1), Name: name, Season: stremio.Number(season), Number: stremio.Number(i + 1), Released: "2025-11-01"}
			l.meta.Videos = append(l.meta.Videos, v)
			l.shown = l.meta
			l.listed = append(l.listed, i)
			l.aired = append(l.aired, i)
			l.outlines = append(l.outlines, l.outline(set, map[int]Place{}, i))
		}
		return l
	}
	original := list(1, 7, "La mer", "Traversée", "Au large")
	other := func() *outlinedEpisodes { return list(2, 1, "LA MER!", "TRAVERSÉE", "Au large.") }
	b := other()
	b.outlines[1].PremiereDate = new(b.outlines[1].PremiereDate.Add(47 * time.Hour))
	pairs := nextUpPairs([]*outlinedEpisodes{original, b}, nil)
	if len(pairs) != 6 || pairs[original.outlines[1].ID] != b.outlines[1].ID {
		t.Fatalf("next calendar day: %v", pairs)
	}
	for _, c := range []struct {
		name   string
		change func(*outlinedEpisodes)
	}{
		{"same series", func(l *outlinedEpisodes) { l.series.ID = original.series.ID }},
		{"missing date", func(l *outlinedEpisodes) { l.outlines[2].PremiereDate = nil }},
		{"year only", func(l *outlinedEpisodes) { l.meta.Videos[2].Released = "2025" }},
		{"two days apart", func(l *outlinedEpisodes) {
			l.outlines[2].PremiereDate = new(l.outlines[2].PremiereDate.Add(48 * time.Hour))
		}},
		{"translated name", func(l *outlinedEpisodes) { l.meta.Videos[1].Name = "Crossing" }},
		{"different order", func(l *outlinedEpisodes) {
			l.meta.Videos[0].Name, l.meta.Videos[1].Name = l.meta.Videos[1].Name, l.meta.Videos[0].Name
		}},
		{"specials", func(l *outlinedEpisodes) {
			for i := range l.outlines {
				l.outlines[i].Place.Season = 0
			}
		}},
		{"custom group", func(l *outlinedEpisodes) { l.layout = &episodeLayout{group: "dvd"} }},
		{"gap", func(l *outlinedEpisodes) { l.outlines[2].Place.Episode = 4 }},
		{"shorter", func(l *outlinedEpisodes) { l.outlines = l.outlines[:2] }},
		{"missing title", func(l *outlinedEpisodes) { l.meta.Videos[0].Name = "" }},
		{"repeated episode ID", func(l *outlinedEpisodes) { l.outlines[2].ID = l.outlines[1].ID }},
		{"overlapping IDs", func(l *outlinedEpisodes) { l.outlines[2].ID = original.outlines[0].ID }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			l := other()
			c.change(l)
			if got := nextUpPairs([]*outlinedEpisodes{original, l}, nil); len(got) != 0 {
				t.Errorf("paired %v", got)
			}
		})
	}
	if got := nextUpPairs([]*outlinedEpisodes{original, other(), list(3, 1, "La mer", "Traversée", "Au large")}, nil); len(got) != 0 {
		t.Error("ambiguous seasons paired")
	}
	for _, names := range [][]string{
		{"Only one"}, {"Pilot", "Pilot"}, {"Episode 1", "Episode 2"}, {"Épisode 1", "Épisode 2"}, {"Folge 1", "Folge 2"},
		{"S01E01", "S01E02"}, {"Season 1 Episode 1", "Season 1 Episode 2"}, {"1", "2"},
		{"第1話", "第2話"}, {"Episodio número 1", "Episodio número 2"}, {"Episode #1 (HD)", "Episode #2 (HD)"},
	} {
		if keys := list(1, 1, names...).seasonKeys(); len(keys) != 0 {
			t.Errorf("weak titles %q received a key", names)
		}
	}
}
