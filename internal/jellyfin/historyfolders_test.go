package jellyfin

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/userdata"
)

// Looking for three episodes under one folder used to open every other
// episode, season and series in the history, including the series' cast.
func TestHistoryReadsFoldersTogether(t *testing.T) {
	t.Parallel()
	const shows, episodes = 5, 12
	s := newTestServer(t, 10)
	var series []stremio.Meta
	for i := range shows {
		id := fmt.Sprintf("tt7%03d", i)
		show := stremio.Meta{ID: id, Type: "series", Name: fmt.Sprintf("Show %d", i), Cast: stremio.Names{"Birch", "Maple"}}
		for n := 1; n <= episodes; n++ {
			season := 1 + (n-1)/(episodes/2)
			show.Videos = append(show.Videos, stremio.Video{ID: fmt.Sprintf("%s:%d:%d", id, season, n), Title: fmt.Sprintf("Episode %d", n),
				Season: stremio.Number(season), Episode: stremio.Number(n), Released: "2020-01-01T00:00:00Z"})
		}
		series = append(series, show)
	}
	ctx := t.Context()
	manifest := manySeriesAddon(t, "history", "Shows", []string{"tt"}, series...)
	if _, err := s.addons.Install(ctx, addons.Shared(), manifest, false); err != nil {
		t.Fatal(err)
	}
	x := listedShows(t, s, shows, func(token string) string { return s.viewIDs(t, token)["Shows"] })
	var history []userdata.Item
	dates := map[accounts.ID]time.Time{}
	for i := range shows {
		var page QueryResult
		if status := x.get(t, "/Shows/"+x.series[series[i].Name]+"/Episodes", x.token, &page); status != http.StatusOK || len(page.Items) != episodes {
			t.Fatalf("show %d: status %d, %d episodes", i, status, len(page.Items))
		}
		for _, ep := range page.Items {
			id := mustID(t, ep.Id)
			dates[id] = time.Date(2025, 1, 1, 0, len(history), 0, 0, time.UTC)
			history = append(history, userdata.Item{ID: id, Season: mustID(t, ep.SeasonId), Series: mustID(t, ep.SeriesId)})
		}
	}
	// A saved position may predate the current series or season order.
	history[3].Season = history[episodes-1].Season
	history[4].Series, history[4].Season = accounts.ID{}, accounts.ID{}
	history[episodes-2].Series = history[episodes].Series
	if _, err := s.handler.UserData.ChangeEach(ctx, x.member.ID, history, func(item userdata.Item, d *userdata.Data) {
		d.Played, d.PlayCount, d.LastPlayed = true, 1, new(dates[item.ID])
		d.Position, d.Runtime = 10*time.Minute, 45*time.Minute
	}); err != nil {
		t.Fatal(err)
	}

	counter := &statementCounter{}
	restarted := s.restartedCounting(t, counter)
	first := history[0]
	check := func(path string, end, total int) {
		t.Helper()
		counter.reset()
		var page QueryResult
		if status := restarted.get(t, path+"&StartIndex=1&Limit=3", x.token, &page); status != http.StatusOK || page.TotalRecordCount != total || page.StartIndex != 1 {
			t.Fatalf("%s: status %d, start %d, total %d, want %d", path, status, page.StartIndex, page.TotalRecordCount, total)
		}
		var ids []accounts.ID
		for _, item := range page.Items {
			ids = append(ids, mustID(t, item.Id))
		}
		want := []accounts.ID{history[end-2].ID, history[end-3].ID, history[end-4].ID}
		if !slices.Equal(ids, want) {
			t.Errorf("%s: %v, want %v", path, ids, want)
		}
		if counter.matching("SELECT key, data FROM items WHERE id =") > 1 || counter.matching("data ? 'sameAs'") != 0 ||
			counter.matching("SELECT id, key, data FROM items WHERE id = ANY") > 6 {
			t.Errorf("%s: repeated folder or cast lookups\n%s", path, counter.mostSent(8))
		}
	}
	const played = "/Items?IsPlayed=true&Recursive=true&IncludeItemTypes=Episode&SortBy=DatePlayed&SortOrder=Descending&ParentId="
	const resumable = "/Items?Filters=IsResumable&Recursive=true&IncludeItemTypes=Episode&SortBy=DatePlayed&SortOrder=Descending&ParentId="
	for _, path := range []string{played, resumable, "/UserItems/Resume?ParentId="} {
		check(path+first.Series.String(), episodes, episodes)
		check(path+first.Season.String(), episodes/2, episodes/2)
	}
	check("/UserItems/Resume?ParentId="+x.library, len(history), len(history))
}

func TestSeriesHistoryKeepsUsersAndPlaybackStatesSeparate(t *testing.T) {
	t.Parallel()
	x := newAddonShows(t, 2, 3)
	now := time.Now().UTC()
	x.played(t, "Show 0", "S1E1", now)
	x.started(t, "Show 0", "S1E2", now)
	x.started(t, "Show 1", "S1E1", now)
	other := x
	other.member = x.user("other", nil)
	other.token = x.signIn("other", "tv")
	other.started(t, "Show 0", "S1E3", now)
	parent := "&ParentId=" + x.series["Show 0"]
	for _, tc := range []struct {
		path, want string
	}{
		{"/Items?IsPlayed=true&Recursive=true&IncludeItemTypes=Episode", "Show 0 S1E1"},
		{"/Items?Filters=IsResumable&Recursive=true&IncludeItemTypes=Episode", "Show 0 S1E2"},
		{"/UserItems/Resume?Limit=10", "Show 0 S1E2"},
	} {
		if got, total := x.list(t, tc.path+parent); total != 1 || len(got) != 1 || got[0] != tc.want {
			t.Errorf("%s: %v, total %d, want only %s", tc.path, got, total, tc.want)
		}
	}
}
