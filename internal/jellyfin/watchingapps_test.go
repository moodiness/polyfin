package jellyfin

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

func (tr tracking) watchingApps(t *testing.T, choice string) accounts.User {
	t.Helper()
	id, err := accounts.ParseID(tr.user)
	if err != nil {
		t.Fatal(err)
	}
	user, err := tr.store.UpdateUser(t.Context(), id, accounts.UserChanges{WatchingApps: &choice}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func TestCombinedWatchingInApps(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		check func(*testing.T, tracking)
	}{
		{"pages and dismissal", combinedAppPages},
		{"activity before paging", combinedActivity},
		{"server default and web", appDefaultsAndWeb},
		{"Silo and DLNA", siloAndDLNAWatching},
		{"multiple saved positions", newestResumeInSeries},
		{"dismiss with or without rewatching", dismissRewatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Each server signs in from the same loopback address. Stagger
			// those sign-ins to stay within the per-client limit.
			tr := newTracking(t)
			t.Parallel()
			tc.check(t, tr)
		})
	}
}

func combinedAppPages(t *testing.T, tr tracking) {
	tr.mark(t, http.MethodPost, "/UserPlayedItems/"+tr.episodes[0])
	tr.report(t, "/Sessions/Playing", map[string]any{"ItemId": tr.movie})
	tr.report(t, "/Sessions/Playing/Stopped", map[string]any{"ItemId": tr.movie, "PositionTicks": int64(12_000_000_000)})
	tr.watchingApps(t, "combined")
	next := tr.episodes[1]
	const resume = "/UserItems/Resume"
	check := func(path string, start, total int, want ...string) {
		t.Helper()
		var page QueryResult
		if status := tr.get(t, path, tr.token, &page); status != http.StatusOK || page.Items == nil ||
			!slices.Equal(itemIDs(page.Items), want) || page.TotalRecordCount != total || page.StartIndex != start {
			t.Errorf("%s: %d %v start %d, total %d, want %v start %d, total %d", path, status, itemIDs(page.Items), page.StartIndex, page.TotalRecordCount, want, start, total)
		}
	}
	check(resume, 0, 2, tr.movie, next)
	check("/Users/"+tr.user+"/Items/Resume?MediaTypes=Video", 0, 2, tr.movie, next)
	check(resume+"?StartIndex=0&Limit=1", 0, 2, tr.movie)
	check(resume+"?StartIndex=1&Limit=1", 1, 2, next)
	check(resume+"?StartIndex=1&Limit=1&EnableTotalRecordCount=false", 1, 1, next)
	check(resume+"?Limit=0", 0, 2)
	check(resume+"?StartIndex=2", 2, 2)
	check(resume+"?includeItemTypes=Movie", 0, 1, tr.movie)
	check(resume+"?excludeItemTypes=Episode", 0, 1, tr.movie)
	check(resume+"?mediaTypes=Audio", 0, 0)
	check(resume+"?includeItemTypes=Episode", 0, 1, next)
	check(resume+"?SeriesId="+tr.series, 0, 1, tr.movie)
	check(resume+"?parentId="+tr.views["Shows"], 0, 0)
	check("/Shows/NextUp?StartIndex=2", 2, 0)
	check("/Shows/NextUp?seriesId="+tr.series, 0, 1, next)
	check("/Shows/NextUp?ParentId="+tr.views["Shows"], 0, 1, next)
	check(resume+"?nextUpDateCutoff=2099-01-01T00:00:00Z", 0, 1, tr.movie)
	// A second device should not need a local preference.
	phone := tr.signIn("member", "phone")
	var page QueryResult
	if status := tr.get(t, resume, phone, &page); status != http.StatusOK || !slices.Equal(itemIDs(page.Items), []string{tr.movie, next}) {
		t.Errorf("second device: %d %v", status, itemIDs(page.Items))
	}
	// The user can take a suggestion off this row without changing history.
	tr.mark(t, http.MethodDelete, "/Polyfin/UserItems/"+next+"/Resume")
	check(resume, 0, 1, tr.movie)
	check("/Shows/NextUp?seriesId="+tr.series, 0, 1, next)
	if !tr.userData(t, tr.episodes[0]).Played || tr.userData(t, next).Played {
		t.Error("dismissing a suggestion changed watch history")
	}
	tr.watchingApps(t, "separate")
	check("/Shows/NextUp", 0, 0)
}

func combinedActivity(t *testing.T, tr tracking) {
	tr.watchingApps(t, "combined")
	const played = "2026-03-19T21:15:12.123456Z"
	next := tr.episodes[1]
	tr.mark(t, http.MethodPost, "/UserPlayedItems/"+tr.episodes[0]+"?datePlayed="+played)
	pause := func(date any) {
		t.Helper()
		status, _ := tr.call(http.MethodPost, "/UserItems/"+tr.movie+"/UserData", app("tv", tr.token),
			map[string]any{"PlaybackPositionTicks": int64(12_000_000_000), "LastPlayedDate": date})
		if status != http.StatusOK {
			t.Fatalf("pause: %d", status)
		}
	}
	const resume = "/UserItems/Resume"
	pause(nil)
	if got := tr.list(t, resume); !slices.Equal(got, []string{next, tr.movie}) {
		t.Errorf("undated resume: %v", got)
	}
	pause("2025-12-19T21:00:00Z")
	for _, tc := range []struct {
		path  string
		want  []string
		total int
	}{
		{resume, []string{next, tr.movie}, 2},
		{"/Users/" + tr.user + "/Items/Resume?Limit=1", []string{next}, 2},
		{resume + "?Limit=1&EnableTotalRecordCount=false", []string{next}, 1},
		{resume + "?StartIndex=1&Limit=1&EnableTotalRecordCount=false", []string{tr.movie}, 1},
	} {
		var page QueryResult
		if status := tr.get(t, tc.path, tr.token, &page); status != http.StatusOK || !slices.Equal(itemIDs(page.Items), tc.want) || page.TotalRecordCount != tc.total {
			t.Errorf("%s: %d, %v total %d, want %v total %d", tc.path, status, itemIDs(page.Items), page.TotalRecordCount, tc.want, tc.total)
		}
		for _, item := range page.Items {
			d := item.UserData
			if item.Id == next && (d.LastPlayedDate == nil || time.Time(*d.LastPlayedDate).UTC().Format(time.RFC3339Nano) != played || d.Played || d.PlayCount != 0 || d.PlaybackPositionTicks != 0) {
				t.Errorf("suggestion: %+v", d)
			}
			if item.Id == tr.movie && (d.LastPlayedDate == nil || time.Time(*d.LastPlayedDate).UTC().Format(time.RFC3339Nano) != "2025-12-19T21:00:00Z") {
				t.Errorf("movie: %+v", d)
			}
		}
	}
	if d := tr.userData(t, next); d.LastPlayedDate != nil || d.Played || d.PlayCount != 0 || d.PlaybackPositionTicks != 0 {
		t.Errorf("suggestion changed stored user data: %+v", d)
	}
	for _, path := range []string{"/Shows/NextUp?seriesId=" + tr.series, "/Shows/NextUp?parentId=" + tr.views["Shows"]} {
		var page QueryResult
		if status := tr.get(t, path, tr.token, &page); status != http.StatusOK || len(page.Items) != 1 || page.Items[0].UserData.LastPlayedDate != nil {
			t.Errorf("%s: expected one undated episode, got %d %v", path, status, itemIDs(page.Items))
		}
	}
	pause(played)
	if got := tr.list(t, resume); !slices.Equal(got, []string{tr.movie, next}) {
		t.Errorf("tied dates: %v", got)
	}

}

func appDefaultsAndWeb(t *testing.T, tr tracking) {
	tr.mark(t, http.MethodPost, "/UserPlayedItems/"+tr.episodes[0])
	tr.setting(t, func(s *accounts.Settings) { s.CombineWatchingApps = true })
	tr.testServer.user("other", nil)
	other := tr.signIn("other", "tablet")
	var page QueryResult
	if status := tr.get(t, "/UserItems/Resume", other, &page); status != http.StatusOK || len(page.Items) != 0 {
		t.Errorf("other user's row: %d %v", status, itemIDs(page.Items))
	}
	check := func(combined bool) {
		t.Helper()
		var rows struct{ CombineContinueWatching bool }
		if status := tr.get(t, "/Polyfin/HomeRows", tr.token, &rows); status != http.StatusOK || rows.CombineContinueWatching != combined {
			t.Errorf("home: %d %+v", status, rows)
		}
		resume, next := tr.list(t, "/UserItems/Resume"), tr.list(t, "/Shows/NextUp")
		if combined != (len(resume) == 1) || !slices.Equal(append(resume, next...), tr.episodes[1:2]) {
			t.Errorf("combining in the app, layout %t: %v + %v", combined, resume, next)
		}
	}
	check(true)
	tr.watchingApps(t, "separate")
	check(false)
	tr.watchingApps(t, "")
	check(true)
	// The web script must keep the original lists for its menus and its
	// full Next Up link, including the player's own date and rewatch filters.
	status, body := tr.call(http.MethodPost, "/Users/AuthenticateByName", strings.Replace(app("browser", ""), "Test App", "Jellyfin Web", 1), map[string]string{"Username": "member", "Pw": "correct horse"})
	var signed AuthenticationResult
	if status != http.StatusOK || json.Unmarshal(body, &signed) != nil || signed.AccessToken == "" {
		t.Fatalf("web sign-in: %d", status)
	}
	previous := tr.userData(t, tr.episodes[0]).LastPlayedDate
	webNext := func(query string, dated bool) {
		t.Helper()
		var result QueryResult
		if status := tr.get(t, "/Shows/NextUp"+query, signed.AccessToken, &result); status != http.StatusOK || !slices.Equal(itemIDs(result.Items), tr.episodes[1:2]) {
			t.Fatalf("web Next Up %s: %d %v", query, status, itemIDs(result.Items))
		}
		item := result.Items[0]
		date := item.PolyfinPreviousPlayDate
		if item.UserData.LastPlayedDate != nil || dated != (date != nil) || dated && (previous == nil || !time.Time(*date).Equal(time.Time(*previous))) {
			t.Errorf("web Next Up %s: previous play %v, user data %+v", query, date, item.UserData)
		}
	}
	webNext("", true)
	webNext("?enableUserData=false", false)
	webNext("?seriesId="+tr.series, false)
	webNext("?parentId="+tr.views["Shows"], false)
	if status := tr.get(t, "/UserItems/Resume", signed.AccessToken, &page); status != http.StatusOK || len(page.Items) != 0 {
		t.Errorf("web resume: %d %v", status, itemIDs(page.Items))
	}
	tr.setting(t, func(s *accounts.Settings) { s.CombineWatchingApps = false })
	check(false)
	webNext("", false)
	id, err := accounts.ParseID(tr.user)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tr.store.UpdateUser(t.Context(), id, accounts.UserChanges{CombineContinueWatching: new(true)}, nil); err != nil {
		t.Fatal(err)
	}
	webNext("", true)
}

func siloAndDLNAWatching(t *testing.T, tr tracking) {
	user := tr.watchingApps(t, "combined")
	tr.mark(t, http.MethodPost, "/UserPlayedItems/"+tr.episodes[0]+"?datePlayed=2026-03-19T21:15:12Z")
	d := shareOverDLNA(t, tr.testServer)
	d.browse(t, "0", "BrowseDirectChildren", 0, 0)
	d.show(t, user)
	views, _ := parseDIDL(t, d.browse(t, "0", "BrowseDirectChildren", 0, 0).didl)
	if names := titles(views); len(names) == 0 || names[len(names)-1] != "Continue Watching" || slices.Contains(names, "Next Up") {
		t.Fatalf("DLNA root: %v", names)
	}
	_, items := parseDIDL(t, d.browse(t, views[len(views)-1].ID, "BrowseDirectChildren", 0, 0).didl)
	if len(items) != 1 {
		t.Errorf("DLNA row: %v", titles(items))
	}
	allowSilo(t, tr.testServer)
	a := servingSilo(t, tr.testServer)
	token, profile := a.signIn(t, "member")
	var home struct {
		Sections []struct {
			ID    string
			Items []siloCard
		}
	}
	a.get(t, "/api/v2/home/sections", token, profile, &home)
	if len(home.Sections) == 0 || home.Sections[0].ID != "continue_watching" || len(home.Sections[0].Items) != 1 || home.Sections[0].Items[0].ItemSource != "next_up" || home.Sections[0].Items[0].ContentID != tr.episodes[1] {
		t.Fatalf("Silo row: %+v", home.Sections)
	}
	for _, s := range home.Sections {
		if s.ID == "next_up" {
			t.Error("an empty Next Up row was sent")
		}
	}
	for _, surface := range []string{"continue_watching", "next_up"} {
		path := "/api/v2/home/dismissals/" + surface + "/" + tr.episodes[1]
		if status, body := a.do(t, http.MethodPut, path, token, profile, map[string]any{}); status != http.StatusNoContent {
			t.Fatalf("%s: %d %s", path, status, body)
		}
		if got := tr.list(t, "/UserItems/Resume"); len(got) != 0 {
			t.Errorf("%s: %v after dismissal", surface, got)
		}
		if status := tr.send(t, http.MethodPost, "/Polyfin/UserItems/"+tr.series+"/NextUp", nil); status != http.StatusNoContent {
			t.Fatalf("restore: %d", status)
		}
		if got := tr.list(t, "/UserItems/Resume"); !slices.Equal(got, tr.episodes[1:2]) {
			t.Errorf("%s: %v after restore", surface, got)
		}
	}
	// A paused movie must not displace a more recent suggestion in
	// either adapter. Silo still identifies it as an unstarted episode.
	if status, _ := tr.call(http.MethodPost, "/UserItems/"+tr.movie+"/UserData", app("tv", tr.token),
		map[string]any{"PlaybackPositionTicks": int64(12_000_000_000), "LastPlayedDate": "2025-12-19T21:00:00Z"}); status != http.StatusOK {
		t.Fatalf("pause: %d", status)
	}
	_, mixed := parseDIDL(t, d.browse(t, views[len(views)-1].ID, "BrowseDirectChildren", 0, 0).didl)
	if len(mixed) != 2 || len(items) != 1 || mixed[0].ID != items[0].ID {
		t.Errorf("DLNA order: %v, originally %v", titles(mixed), titles(items))
	}
	a.get(t, "/api/v2/home/sections", token, profile, &home)
	if len(home.Sections) == 0 || len(home.Sections[0].Items) != 2 {
		t.Fatalf("Silo mixed row: %+v", home.Sections)
	}
	cards := home.Sections[0].Items
	if cards[0].ContentID != tr.episodes[1] || cards[0].ItemSource != "next_up" || cards[0].PositionSeconds != 0 ||
		cards[0].ProgressUpdatedAt != "2026-03-19T21:15:12.000Z" || cards[1].ContentID != tr.movie || cards[1].ItemSource != "in_progress" {
		t.Errorf("Silo order or activity: %+v", cards)
	}
}

// A card can be stale by the time the app dismisses it. Verify the current
// suggestion and the saved positions, even if they were on an earlier page.
func newestResumeInSeries(t *testing.T, tr tracking) {
	user := tr.watchingApps(t, "combined")
	first, next, last := tr.episodes[0], tr.episodes[1], tr.episodes[2]
	tr.mark(t, http.MethodPost, "/UserPlayedItems/"+first)
	const resume = "/UserItems/Resume"
	takeOff := func(id string) {
		t.Helper()
		tr.mark(t, http.MethodDelete, "/Polyfin/UserItems/"+id+"/Resume")
	}
	assertRow := func(want string) {
		t.Helper()
		if got := tr.list(t, resume); !slices.Equal(got, []string{want}) {
			t.Errorf("want %s in the combined row, got %v", want, got)
		}
		if got := tr.list(t, resume+"?StartIndex=1&Limit=1&EnableTotalRecordCount=false"); len(got) != 0 {
			t.Errorf("duplicate on another page: %v", got)
		}
	}
	takeOff(last)
	assertRow(next)
	pause := func(id string) {
		t.Helper()
		tr.report(t, "/Sessions/Playing", map[string]any{"ItemId": id})
		tr.report(t, "/Sessions/Playing/Stopped", map[string]any{"ItemId": id, "PositionTicks": int64(6_000_000_000)})
	}
	pause(last)
	assertRow(last)
	takeOff(next)
	pause(next)
	assertRow(next)
	if all, err := tr.handler.ResumeItems(t.Context(), user); err != nil || len(all) != 2 {
		t.Fatalf("personal resume points: %d %v", len(all), err)
	}
	takeOff(next)
	assertRow(last)
	takeOff(last)
	assertRow(next)
	// The separate setting for clearing both rows is still effective.
	if _, err := tr.store.UpdateUser(t.Context(), user.ID, accounts.UserChanges{NextUpWithResume: new(true)}, nil); err != nil {
		t.Fatal(err)
	}
	pause(next)
	takeOff(next)
	if got := tr.list(t, resume); len(got) != 0 {
		t.Errorf("after removing from both lists: %v", got)
	}
}

func dismissRewatch(t *testing.T, tr tracking) {
	tr.watchingApps(t, "combined")
	first, second, third := tr.episodes[0], tr.episodes[1], tr.episodes[2]
	tr.mark(t, http.MethodPost, "/UserPlayedItems/"+first+"?datePlayed=2026-01-01T20:00:00Z")
	tr.mark(t, http.MethodPost, "/UserPlayedItems/"+second+"?datePlayed=2026-01-02T20:00:00Z")
	tr.mark(t, http.MethodPost, "/UserPlayedItems/"+first+"?datePlayed=2026-01-03T20:00:00Z")
	for _, tc := range []struct{ query, episode string }{{"", third}, {"?enableRewatching=true", second}} {
		row := "/UserItems/Resume" + tc.query
		var page QueryResult
		if status := tr.get(t, row, tr.token, &page); status != http.StatusOK || !slices.Equal(itemIDs(page.Items), []string{tc.episode}) {
			t.Fatalf("want %s in %s, got %d %v", tc.episode, row, status, itemIDs(page.Items))
		}
		previous := second
		if tc.episode == second {
			previous = first
		}
		date, want := page.Items[0].UserData.LastPlayedDate, tr.userData(t, previous).LastPlayedDate
		if date == nil || want == nil || !time.Time(*date).Equal(time.Time(*want)) {
			t.Errorf("%s: wrong prior date %v, want %v", row, date, want)
		}
		tr.mark(t, http.MethodDelete, "/Polyfin/UserItems/"+tc.episode+"/Resume")
		if got := tr.list(t, row); len(got) != 0 {
			t.Errorf("dismissed card is still visible in %s: %v", row, got)
		}
		if status := tr.send(t, http.MethodPost, "/Polyfin/UserItems/"+tr.series+"/NextUp", nil); status != http.StatusNoContent {
			t.Fatalf("restore: %d", status)
		}
	}
}
