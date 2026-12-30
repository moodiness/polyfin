package jellyfin

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/userdata"
)

// One catalog lists a new season under its original series and as
// season one of another series, with different episode identifiers.
func splitSeason(t *testing.T, season, count int, later bool) (shows, *followedShows) {
	t.Helper()
	now := time.Now().UTC()
	return newFollowedShows(t, 3, time.Now, func(f *followedShows) {
		add := func(show, s, n int, title string, days int) {
			v := episode(show, n, now.AddDate(0, 0, days))
			v.ID = fmt.Sprintf("tt7%03d:%d:%d", show, s, n)
			v.Season, v.Title = stremio.Number(s), title
			f.episodes[show] = append(f.episodes[show], v)
		}
		add(0, season-1, 1, "Earlier", -80)
		add(0, season-1, 2, "Departure", -70)
		names := []string{"L’arrivée", "Au revoir", "風の声", "Le phare", "À pied", "The Bridge", "La rivière", "Retrouvailles"}
		for i, title := range names[:count] {
			add(0, season, i+1, title, -6)
			add(1, 1, i+1, strings.ToUpper(title)+"!", -5)
		}
		if later {
			add(0, season+1, 1, "A new start", -2)
		}
		add(2, 1, 1, "Elsewhere", -12)
		add(2, 1, 2, "Other story", -11)
	})
}

func TestNextUpRecognizesASeasonWatchedAsASeparateSeries(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ season, count int }{{2, 8}, {7, 6}} {
		t.Run(fmt.Sprintf("season%d", c.season), func(t *testing.T) {
			t.Parallel()
			x, f := splitSeason(t, c.season, c.count, false)
			prev := fmt.Sprintf("S%dE2", c.season-1)
			first := fmt.Sprintf("S%dE1", c.season)
			x.played(t, "Show 0", prev, time.Now().Add(-30*time.Hour))
			for n := 1; n <= c.count; n++ {
				x.played(t, "Show 1", fmt.Sprintf("S1E%d", n), time.Now().Add(-time.Hour))
			}
			y := x
			y.member = x.user("another", nil)
			y.token = x.signIn("another", "phone")
			y.played(t, "Show 0", prev, time.Now())
			asked := f.metas.Load()
			// Even a series page opened before the first home read sees the plays.
			path := "/Shows/NextUp?seriesId=" + x.series["Show 0"]
			for _, p := range []string{path, "/Shows/NextUp", "/Shows/NextUp?limit=1", path} {
				if got, total := x.list(t, p); len(got) != 0 || total != 0 {
					t.Errorf("%s: %v total %d", p, got, total)
				}
			}
			if got, _ := y.list(t, "/Shows/NextUp"); !slices.Equal(got, []string{"Show 0 " + first}) {
				t.Errorf("another viewer: %v", got)
			}
			if n := f.metas.Load() - asked; n != 0 {
				t.Errorf("Next Up made %d metadata requests", n)
			}
			if d := x.episode(t, "Show 0", first).UserData; d.Played || d.PlayCount != 0 {
				t.Errorf("copied the play: %+v", d)
			}
			if d := x.episode(t, "Show 1", "S1E1").UserData; !d.Played || d.PlayCount != 1 {
				t.Errorf("changed the original play: %+v", d)
			}
			// An older episode unmarked on the other series must come
			// back even though its later episodes are still played.
			x.set(t, "Show 1", "S1E2", func(d *userdata.Data) { *d = userdata.Data{} })
			want := fmt.Sprintf("Show 0 S%dE2", c.season)
			if got, _ := x.list(t, "/Shows/NextUp"); !slices.Equal(got, []string{want}) {
				t.Errorf("hole in the history: %v, want %s", got, want)
			}
		})
	}
}

func TestNextUpPairsBeforePagingAndKeepsResumePoints(t *testing.T) {
	t.Parallel()
	x, _ := splitSeason(t, 2, 6, true)
	now := time.Now()
	x.played(t, "Show 0", "S1E2", now.Add(-4*time.Hour))
	x.played(t, "Show 2", "S1E1", now.Add(-5*time.Hour))
	for i := 1; i <= 3; i++ {
		x.played(t, "Show 1", fmt.Sprintf("S1E%d", i), now.Add(-time.Hour))
	}
	check := func(query string, n int, want ...string) {
		t.Helper()
		got, total := x.list(t, "/Shows/NextUp"+query)
		if !slices.Equal(got, want) || total != n {
			t.Errorf("%s: %q total %d, want %q total %d", query, got, total, want, n)
		}
	}
	series := "?seriesId=" + x.series["Show 0"]
	check("", 2, "Show 1 S1E4", "Show 2 S1E2")
	check("?limit=1&startIndex=1", 2, "Show 2 S1E2")
	check(series, 1, "Show 0 S2E4")
	x.started(t, "Show 0", "S2E4", now.Add(-2*time.Hour))
	check("", 2, "Show 0 S2E4", "Show 2 S1E2")
	check("?enableResumable=false", 1, "Show 2 S1E2")
	check(series+"&enableResumable=false", 0)
	for i := 4; i <= 6; i++ {
		x.played(t, "Show 1", fmt.Sprintf("S1E%d", i), now.Add(-time.Minute))
	}
	check("", 2, "Show 0 S2E4", "Show 2 S1E2")
	if got, _ := x.list(t, "/UserItems/Resume"); !slices.Equal(got, []string{"Show 0 S2E4"}) {
		t.Errorf("resume: %q", got)
	}
	x.played(t, "Show 0", "S2E4", now)
	check("", 2, "Show 0 S3E1", "Show 2 S1E2")
	check(series, 1, "Show 0 S3E1")
	x.played(t, "Show 1", "S1E1", now.Add(time.Minute))
	check("?enableRewatching=true", 3, "Show 1 S1E2", "Show 0 S3E1", "Show 2 S1E2")
}

// Finishing a season through its separate listing makes the next
// season follow the last play there, without copying any played marks.
func TestCombinedWatchingFollowsThePlayOnTheOtherListing(t *testing.T) {
	t.Parallel()
	x, _ := splitSeason(t, 2, 6, true)
	now := time.Now().UTC().Truncate(time.Second)
	x.played(t, "Show 0", "S1E2", now.Add(-96*time.Hour))
	x.played(t, "Show 2", "S1E1", now.Add(-24*time.Hour))
	for i := 1; i <= 6; i++ {
		x.played(t, "Show 1", fmt.Sprintf("S1E%d", i), now.Add(time.Duration(i-7)*time.Hour))
	}
	if got, _ := x.list(t, "/Shows/NextUp"); !slices.Equal(got, []string{"Show 2 S1E2", "Show 0 S3E1"}) {
		t.Fatalf("standalone Next Up: %v", got)
	}
	if _, err := x.store.UpdateUser(t.Context(), x.member.ID, accounts.UserChanges{WatchingApps: new("combined")}, nil); err != nil {
		t.Fatal(err)
	}
	var row QueryResult
	if status := x.get(t, "/UserItems/Resume?limit=1", x.token, &row); status != http.StatusOK || len(row.Items) != 1 || row.TotalRecordCount != 2 {
		t.Fatalf("combined: %d %v total %d", status, itemIDs(row.Items), row.TotalRecordCount)
	}
	first := row.Items[0]
	date := first.UserData.LastPlayedDate
	if first.Id != x.episode(t, "Show 0", "S3E1").Id || date == nil || !time.Time(*date).Equal(now.Add(-time.Hour)) {
		t.Errorf("first card: %s %v, want Show 0 S3E1 at %v", first.SeriesName, date, now.Add(-time.Hour))
	}
	if data := x.episode(t, "Show 0", "S2E6").UserData; data.Played || data.LastPlayedDate != nil {
		t.Errorf("copied the play: %+v", data)
	}
}

// The two longer series share a season with each other and a different
// season with a third series. Only the former has an unambiguous match.
func TestNextUpKeepsAmbiguousSeasonsWhenAnotherPairMatches(t *testing.T) {
	t.Parallel()
	now := time.Now()
	x, _ := newFollowedShows(t, 3, time.Now, func(f *followedShows) {
		add := func(show, season int, names ...string) {
			for i, name := range names {
				v := episode(show, i+1, now.Add(-80*time.Hour))
				v.ID = fmt.Sprintf("tt7%03d:%d:%d", show, season, i+1)
				v.Title, v.Season = name, stremio.Number(season)
				f.episodes[show] = append(f.episodes[show], v)
			}
		}
		add(0, 1, "The prelude")
		for i, s := range []int{2, 1, 1} {
			add(i, s, "The storm", "Safe harbor")
		}
		add(0, 3, "The visitor", "The island")
		add(1, 2, "The visitor", "The island")
	})
	x.played(t, "Show 0", "S1E1", now.Add(-3*time.Hour))
	x.played(t, "Show 1", "S1E1", now.Add(-2*time.Hour))
	x.played(t, "Show 2", "S1E1", now.Add(-time.Hour))
	got, n := x.list(t, "/Shows/NextUp")
	if n != 3 || !slices.Equal(got, []string{"Show 2 S1E2", "Show 1 S1E2", "Show 0 S2E1"}) {
		t.Fatalf("first season has three candidates: %v total %d", got, n)
	}
}
