package jellyfin

import (
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/userdata"
)

func TestWatchingWindowClampsBeforeAddingTheOffset(t *testing.T) {
	t.Parallel()
	values := []int{1, 2, 3}
	for _, start := range []int{1, 2, math.MaxInt} {
		want := values[min(start, len(values)):]
		if got := window(values, start, math.MaxInt); !slices.Equal(got, want) {
			t.Errorf("page from %d: %v, want %v", start, got, want)
		}
	}
}

// A client asking for a single card may have to pass many episodes to
// find a movie, an episode in a particular series or a matching title.
func TestShortResumePagesReadSkippedItemsTogether(t *testing.T) {
	t.Parallel()
	const shows, episodes = 12, 16
	x := newAddonShows(t, shows, episodes)
	var history []userdata.Item
	var last []string
	for i := range shows {
		var page QueryResult
		id := x.series[fmt.Sprintf("Show %d", i)]
		if status := x.get(t, "/Shows/"+id+"/Episodes", x.token, &page); status != http.StatusOK || len(page.Items) != episodes {
			t.Fatalf("show %d: status %d, %d episodes", i, status, len(page.Items))
		}
		last = itemIDs(page.Items)
		for _, ep := range page.Items {
			history = append(history, userdata.Item{ID: mustID(t, ep.Id), Series: mustID(t, ep.SeriesId), Season: mustID(t, ep.SeasonId)})
		}
	}
	now := time.Now().UTC()
	if _, err := x.handler.UserData.ChangeEach(t.Context(), x.member.ID, history, func(_ userdata.Item, d *userdata.Data) {
		date := now
		now = now.Add(-time.Minute)
		d.Position, d.Runtime, d.LastPlayed = 10*time.Minute, 45*time.Minute, &date
	}); err != nil {
		t.Fatal(err)
	}
	counter := &statementCounter{}
	s := x.restartedCounting(t, counter)
	check := func(query string, want []string, total, budget int) {
		t.Helper()
		counter.reset()
		var page QueryResult
		status := s.get(t, "/UserItems/Resume?"+query, x.token, &page)
		if status != http.StatusOK || page.TotalRecordCount != total || !slices.Equal(itemIDs(page.Items), want) {
			t.Errorf("%s: status %d, items %v, total %d", query, status, itemIDs(page.Items), page.TotalRecordCount)
		}
		if n := counter.matching("SELECT id, key, data FROM items WHERE id = ANY"); n > budget {
			t.Errorf("%s: %d item reads for %d positions, want at most %d", query, n, len(history), budget)
		}
	}
	const short = "EnableTotalRecordCount=false&"
	check(short+"Limit=1&IncludeItemTypes=Movie", nil, 0, 0)
	check(short+"Limit=1&SearchTerm=missing", nil, 0, 22)
	parent := "ParentId=" + x.series["Show 11"]
	check(short+"StartIndex=1&Limit=3&"+parent, last[1:4], 3, 2)
	check("StartIndex=1&Limit=3&"+parent, last[1:4], episodes, 2)
	check(short+"StartIndex=1&Limit=2147483647&"+parent, last[1:], episodes-1, 2)
	check(short+"Limit=1", []string{history[0].ID.String()}, 1, 2)
	check(short+"StartIndex=8&Limit=0", nil, 0, 0)
	check(short+"StartIndex=-1&Limit=1", []string{history[0].ID.String()}, 1, 2)
}

// A user can lose access to a series after its next episode was saved.
// Paging should count the episodes the user can see.
func TestWatchingPagesSkipBlockedSeriesBeforeTheOffset(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	var series []stremio.Meta
	for i, name := range []string{"Blocked", "First", "Second", "Third", "Also blocked"} {
		id := fmt.Sprintf("tt7%03d", i)
		show := stremio.Meta{ID: id, Type: "series", Name: name}
		if i == 0 || i == 4 {
			show.Genres = []string{"Drama"}
		}
		for n := 1; n <= 2; n++ {
			show.Videos = append(show.Videos, stremio.Video{ID: fmt.Sprintf("%s:1:%d", id, n), Title: fmt.Sprintf("Episode %d", n), Season: 1, Episode: stremio.Number(n), Released: "2020-01-01T00:00:00Z"})
		}
		series = append(series, show)
	}
	ctx := t.Context()
	manifest := manySeriesAddon(t, "paging", "Shows", []string{"tt"}, series...)
	if _, err := s.addons.Install(ctx, addons.Shared(), manifest, false); err != nil {
		t.Fatal(err)
	}
	x := listedShows(t, s, len(series), func(token string) string { return s.viewIDs(t, token)["Shows"] })
	now := time.Now().UTC()
	for i, show := range series {
		x.played(t, show.Name, "S1E1", now.Add(-time.Duration(i)*time.Hour))
	}
	const next = "/Shows/NextUp"
	if got, _ := x.list(t, next); len(got) != len(series) {
		t.Fatalf("before restricting access: %v", got)
	}
	if _, err := s.store.UpdateUser(ctx, x.member.ID, accounts.UserChanges{BlockedGenres: &[]string{"drama"}}, nil); err != nil {
		t.Fatal(err)
	}
	if got, total := x.list(t, "/Items?IsPlayed=true&Recursive=true&IncludeItemTypes=Episode&ParentId="+x.series["Blocked"]); len(got) != 0 || total != 0 {
		t.Errorf("blocked series history: %v, total %d", got, total)
	}
	want := []string{"First S1E2", "Second S1E2", "Third S1E2"}
	for _, path := range []string{next, "/UserItems/Resume"} {
		if path != next {
			// A paused episode should keep its place between the two suggestions.
			x.started(t, "Second", "S1E2", now.Add(-2*time.Hour))
			if _, err := s.store.UpdateUser(ctx, x.member.ID, accounts.UserChanges{WatchingApps: new("combined")}, nil); err != nil {
				t.Fatal(err)
			}
		}
		if got, total := x.list(t, path); !slices.Equal(got, want) || total != len(want) {
			t.Fatalf("%s: visible %v, total %d", path, got, total)
		}
		if got, total := x.list(t, path+"?Limit=0"); len(got) != 0 || total != len(want) {
			t.Errorf("%s count only: %v, total %d", path, got, total)
		}
		for i := 0; i <= len(want); i++ {
			page := path + "?StartIndex=" + strconv.Itoa(i) + "&Limit=1"
			got, total := x.list(t, page)
			expected := want[i:min(i+1, len(want))]
			if !slices.Equal(got, expected) || total != len(want) {
				t.Errorf("%s: %v, total %d, want %v of %d", page, got, total, expected, len(want))
			}
			got, total = x.list(t, page+"&EnableTotalRecordCount=false")
			wantCount := 0
			if path != next {
				wantCount = len(expected)
			}
			if !slices.Equal(got, expected) || total != wantCount {
				t.Errorf("%s without a total: %v, count %d, want %v and %d", page, got, total, expected, wantCount)
			}
		}
	}
}
