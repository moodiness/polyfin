package library

import (
	"slices"
	"strconv"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/tmdb"
)

// An addon numbering its episodes as TMDB does names TMDB's numbers in
// their identifiers: they match the group by them, whatever the addon's
// own season and number say. The group's season 0 holds its specials,
// then the addon's it leaves out.
func TestEpisodeGroupMatchesTMDBNumbers(t *testing.T) {
	t.Parallel()
	video := func(id string, season, episode int) stremio.Video {
		return stremio.Video{ID: id, Season: stremio.Number(season), Episode: stremio.Number(episode)}
	}
	meta := stremio.Meta{ID: "tmdb:77", Videos: []stremio.Video{
		// The addon calls TMDB's S01E02 its S01E05.
		video("tmdb:77:1:2", 1, 5), video("tmdb:77:1:1", 1, 1), video("tmdb:77:0:1", 0, 1), video("tmdb:77:0:2", 0, 2),
	}}
	group := &tmdb.EpisodeGroup{ID: "g", Groups: []tmdb.EpisodeSeason{
		{Name: "Extras", Order: 0, Episodes: []tmdb.GroupEpisode{{Season: 0, Episode: 2, Order: 0}}},
		{Name: "Part 1", Order: 1, Episodes: []tmdb.GroupEpisode{{Season: 1, Episode: 2, Order: 0}, {Season: 1, Episode: 1, Order: 1},
			{Show: 99, Season: 0, Episode: 1, Order: 2}}},
	}}
	l := newLayout(meta, group, 77, SpecialsLast, vocabularyOf("en"))
	var got []string
	for _, season := range l.seasons {
		for _, id := range season.videos {
			p := l.places[id]
			got = append(got, season.name+" "+strconv.Itoa(p.Season)+"x"+strconv.Itoa(p.Episode)+" "+id)
		}
	}
	// Another series' episode in the group is not this one's special.
	want := []string{"Part 1 1x1 tmdb:77:1:2", "Part 1 1x2 tmdb:77:1:1", "Extras 0x1 tmdb:77:0:2", "Extras 0x2 tmdb:77:0:1"}
	if !slices.Equal(got, want) {
		t.Errorf("layout:\n%q\nwant\n%q", got, want)
	}
}

func TestEpisodeArrangementBySeason(t *testing.T) {
	t.Parallel()
	group, aired, special, missing := accounts.ID{1}, accounts.ID{2}, accounts.ID{3}, accounts.ID{4}
	layout := episodeLayout{
		seasons: []shownSeason{{id: group, videos: []string{"b", "a"}}, {id: accounts.ID{5}, videos: []string{"c"}}},
		hidden:  &shownSeason{id: special, videos: []string{"extra"}},
	}
	// Episodes absent from the layout stay at the end in aired order.
	videos := []string{"new", "extra", "a", "c", "b", "a", "later"}
	for _, tc := range []struct {
		season *accounts.ID
		want   []int
		found  bool
	}{
		{nil, []int{4, 2, 5, 3, 0, 6}, true},
		{&group, []int{4, 2, 5}, true},
		{&special, []int{1}, true},
		{&aired, []int{4, 2, 5, 0, 6}, true},
		{&missing, nil, false},
	} {
		order, found := layout.arrangement(len(videos), func(i int) string { return videos[i] }, func(i int) accounts.ID {
			if i == 3 {
				return accounts.ID{6}
			}
			return aired
		}, tc.season)
		if !slices.Equal(order, tc.want) || found != tc.found {
			t.Errorf("season %v: got %v, %v, want %v, %v", tc.season, order, found, tc.want, tc.found)
		}
	}
}

func BenchmarkEpisodeArrangement(b *testing.B) {
	const n = 1200
	videos := make([]string, n)
	for i := range videos {
		videos[i] = "series:1:" + strconv.Itoa(i+1)
	}
	for _, size := range []int{24, n} {
		layout := episodeLayout{}
		for i := 0; i < n; i += size {
			layout.seasons = append(layout.seasons, shownSeason{id: accounts.ID{byte(i/size + 1)}, videos: videos[i : i+size]})
		}
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			for b.Loop() {
				order, found := layout.arrangement(n, func(i int) string { return videos[i] }, nil, &layout.seasons[0].id)
				if !found || len(order) != size || order[size-1] != size-1 {
					b.Fatal("incorrect season")
				}
			}
		})
	}
}
