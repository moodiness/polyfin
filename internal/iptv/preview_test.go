package iptv

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

func TestM3UPreviewCountsMatchTheImport(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, scope := t.Context(), addons.Shared()
	list := newPlaylistServer(t, "#EXTM3U\n"+
		entry("FR| News", "DE: Channel", "1.ts")+
		entry("Mixed", "DE: Sport", "2.ts")+
		entry("Mixed", "News", "3.ts")+
		entry("Séries", "FR - Orbé Show (2020) S01E01", "series/u/p/5.mkv")+
		entry("Bonus", "ORBE SHOW S01E02", "series/u/p/6.mkv")+
		entry("Kids", "Mir Sea S01E01", "series/u/p/7.mkv")+
		entry("Bonus", "FR - Orbé Show (2020) S01E03", "series/u/p/8.mkv")+
		entry("Film", "Two Movies", "movie/u/p/9.mp4")+
		entry("Film", "Two Movies", "movie/u/p/9.mp4"))
	account := Account{Kind: addons.KindM3U, URL: list.url}
	want := []PreviewCategory{{Key: "series:Séries", Name: "Séries", Channels: 1}, {Key: "series:Kids", Name: "Kids", Channels: 1}}
	if total, got := must2(e.service.PreviewAccount(ctx, account, PreviewSeries, "", false)); total != 2 || !slices.Equal(got, want) {
		t.Fatalf("new account series: %d %+v", total, got)
	}
	movies := []PreviewCategory{{Key: "movie:Film", Name: "Film", Channels: 2}}
	if total, got := must2(e.service.PreviewAccount(ctx, account, PreviewMovies, "", false)); total != 2 || !slices.Equal(got, movies) {
		t.Fatalf("new account movies: %d %+v", total, got)
	}
	addon := must(e.service.Add(ctx, scope, NewSource{Name: "TV", Account: account, Options: &OptionsPatch{
		Movies: new(true), Series: new(true), VODExcluded: &[]string{"series:Séries", "movie:Film"},
	}}, false))
	want[0].Excluded, movies[0].Excluded = true, true
	if total, got := must2(e.service.Preview(ctx, scope, addon.ID, PreviewSeries, "series:ser")); total != 2 || !slices.Equal(got, want[:1]) {
		t.Errorf("filtered stored series: %d %+v", total, got)
	}
	if total, got := must2(e.service.Preview(ctx, scope, addon.ID, PreviewMovies, "")); total != 2 || !slices.Equal(got, movies) {
		t.Errorf("stored movies: %d %+v", total, got)
	}
	countries := []PreviewCategory{{Key: "c:DE", Name: "DE", Channels: 1}, {Key: "c:FR", Name: "FR", Channels: 1},
		{Key: "c:OTHER", Name: "OTHER", Channels: 1}}
	if total, got := must2(e.service.Preview(ctx, scope, addon.ID, PreviewCountries, "")); total != 3 || !slices.Equal(got, countries) {
		t.Errorf("live countries: %d %+v", total, got)
	}
	if n := list.downloads.Load(); n != 1 {
		t.Errorf("downloaded %d times", n)
	}
}

func TestProviderKeysKeepTheirFirstAvailableSuffix(t *testing.T) {
	t.Parallel()
	var entries []vodEntry
	for _, id := range []string{"42", "42-2", "42", "42", "42-3", "42-2", "42"} {
		entries = append(entries, vodEntry{series: "Orbé", url: "https://tv.example/series/u/p/" + id + ".mkv"})
	}
	entries[2].series = "ORBE"
	movies := m3uMovies(entries)
	entries = append(entries, vodEntry{series: "Zeb", url: entries[0].url})
	shows, episodes := m3uSeries(entries)
	if len(shows) != 2 || len(episodes) != len(entries) || episodes[len(episodes)-1].key != "42" {
		t.Fatal("episode identifiers should be unique within each series")
	}
	for i, want := range []string{"42", "42-2", "42-3", "42-4", "42-3-2", "42-2-2", "42-5"} {
		if movies[i].Key != want || episodes[i].key != want || episodes[i].episode != i+1 {
			t.Errorf("entry %d got movie %q, episode %q (#%d), want %q (#%d)", i, movies[i].Key, episodes[i].key, episodes[i].episode, want, i+1)
		}
	}
}

// BenchmarkIPTVM3U measures previews after the provider's list has been
// downloaded and parsed, then the separate import step that assigns
// series and episode identifiers. The same 10,000-entry list is used for
// each preview, including 60 series of five 20-episode seasons.
func BenchmarkIPTVM3U(b *testing.B) {
	data := newSynthetic(2000, 40).withVOD(2000, 60)
	var body strings.Builder
	body.WriteString("#EXTM3U\n")
	for _, c := range data.streams {
		body.WriteString(entry(data.groups[c.Group-1].Name, c.Name, fmt.Sprintf("live/%d.ts", c.ID)))
	}
	for _, m := range data.movies {
		body.WriteString(entry(data.vodGroups[m.Group], m.Name, fmt.Sprintf("movie/u/p/%d.%s", m.ID, m.Extension)))
	}
	for _, show := range data.series {
		for i := range 100 {
			name := fmt.Sprintf("%s S%02dE%02d FHD", show.Name, i/20+1, i%20+1)
			body.WriteString(entry(data.seriesGroups[show.Group], name, fmt.Sprintf("series/u/p/%d.mkv", show.ID*100+i)))
		}
	}
	list := newPlaylistServer(b, body.String())
	account := Account{Kind: addons.KindM3U, URL: list.url}
	s := New(nil, nil, stremio.NewClient("test"), nil, nil)
	s.pacer = NewPacer(0)
	ctx := b.Context()
	d, err := s.fetchCached(ctx, account, false, "", parts{live: true, movies: true, series: true}, true)
	if err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		by    string
		total int
	}{{PreviewGroups, 10000}, {PreviewMovies, 2000}, {PreviewSeries, 60}} {
		b.Run("preview-"+tc.by, func(b *testing.B) {
			for b.Loop() {
				total, groups, err := s.PreviewAccount(ctx, account, tc.by, "", false)
				if err != nil || total != tc.total || len(groups) == 0 {
					b.Fatalf("preview returned %d titles, %d groups, %v", total, len(groups), err)
				}
			}
		})
	}
	if n := list.downloads.Load(); n != 1 {
		b.Fatalf("downloaded %d times", n)
	}
	var episodes []vodEntry
	for _, e := range d.entries {
		if e.Kind == KindEpisode {
			episodes = append(episodes, vodEntry{key: entryKey(e), name: e.Name, series: e.Series, group: e.Group,
				url: e.URL, season: e.Season, episode: e.Episode})
		}
	}
	b.Run("import-series", func(b *testing.B) {
		for b.Loop() {
			titles, streams := m3uSeries(episodes)
			if len(titles) != 60 || len(streams) != 6000 {
				b.Fatalf("imported %d series, %d episodes", len(titles), len(streams))
			}
		}
	})
}
