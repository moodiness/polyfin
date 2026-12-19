package jellyfin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/plays"
)

// A song's PlayCount, LastPlayedDate and Played come from its listens;
// the songs a user played list by the date and the count of their plays,
// as the web player's rows of recently and frequently played music ask,
// for a music library or for every one, each user their own.
func TestListensMakeTheUserDataAndTheRowsOfPlayedSongs(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	addon := newFakeEclipse(t, "")
	token, user, views := listening(t, s, addon.url)
	listener, err := accounts.ParseID(user)
	if err != nil {
		t.Fatal(err)
	}
	ids := func(token, path string) map[string]string {
		t.Helper()
		var result QueryResult
		s.get(t, path, token, &result)
		found := map[string]string{}
		for _, item := range result.Items {
			found[item.Name] = item.Id
		}
		return found
	}
	albums := ids(token, "/Items?ParentId="+views["New Releases"])
	songs := ids(token, "/Items?ParentId="+albums["Sine Studies"])
	first, second := mustID(t, songs["First Light"]), mustID(t, songs["Second Wind"])
	start := time.Date(2026, 11, 2, 20, 0, 0, 0, time.UTC)
	listen := func(user, song accounts.ID, at time.Time) {
		s.handler.Listened(t.Context(), plays.Listen{User: user, Song: song, Name: "song", Started: at, Ended: at.Add(3 * time.Minute),
			Played: 3 * time.Minute})
	}
	listen(listener, second, start)
	listen(listener, second, start.Add(time.Hour))
	listen(listener, first, start.Add(2*time.Hour))
	// A listen kept late, as after a restart, dates nothing back.
	listen(listener, second, start.Add(-time.Hour))

	var data UserItemData
	s.get(t, "/UserItems/"+songs["Second Wind"]+"/UserData", token, &data)
	if !data.Played || data.PlayCount != 3 || data.LastPlayedDate == nil || !time.Time(*data.LastPlayedDate).Equal(start.Add(time.Hour)) {
		t.Errorf("the user data of a song listened to three times: %+v", data)
	}

	recent := "&IncludeItemTypes=Audio&Recursive=true&SortBy=DatePlayed&SortOrder=Descending&Filters=IsPlayed&Limit=12"
	frequent := "&IncludeItemTypes=Audio&Recursive=true&SortBy=PlayCount&SortOrder=Descending&Filters=IsPlayed&Limit=12"
	list := func(token, path string) []string {
		t.Helper()
		var result QueryResult
		s.get(t, path, token, &result)
		return itemNames(result.Items)
	}
	// A music library's, another's of the same addon, and every library's.
	for _, parent := range []string{"ParentId=" + views["New Releases"], "ParentId=" + views["Top Songs"], ""} {
		if got, want := list(token, "/Items?"+parent+recent), []string{"First Light", "Second Wind"}; !slices.Equal(got, want) {
			t.Errorf("recently played, %s: %v, want %v", parent, got, want)
		}
		if got, want := list(token, "/Items?"+parent+frequent), []string{"Second Wind", "First Light"}; !slices.Equal(got, want) {
			t.Errorf("frequently played, %s: %v, want %v", parent, got, want)
		}
	}
	var page QueryResult
	s.get(t, "/Items?ParentId="+views["New Releases"]+"&IncludeItemTypes=Audio&Recursive=true&SortBy=DatePlayed&SortOrder=Descending"+
		"&Filters=IsPlayed&Limit=1&StartIndex=1", token, &page)
	if names := itemNames(page.Items); !slices.Equal(names, []string{"Second Wind"}) || page.TotalRecordCount != 2 {
		t.Errorf("the second page of one: %v of %d", names, page.TotalRecordCount)
	}

	// While more songs follow a page, its total counts one more, and says
	// that it is partial.
	partial := func(query string) (QueryResult, bool) {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/Items?ParentId="+views["New Releases"]+
			"&IncludeItemTypes=Audio&Recursive=true&SortBy=DatePlayed&SortOrder=Descending&Filters=IsPlayed"+query, nil)
		request.Header.Set("Authorization", `MediaBrowser Token="`+token+`"`)
		recorder := httptest.NewRecorder()
		s.handler.ServeHTTP(recorder, request)
		var page QueryResult
		if recorder.Code != http.StatusOK || json.Unmarshal(recorder.Body.Bytes(), &page) != nil {
			t.Fatalf("%s: %d", query, recorder.Code)
		}
		return page, recorder.Header().Get(partialTotalHeader) == "true"
	}
	if first, more := partial("&Limit=1"); len(first.Items) != 1 || first.TotalRecordCount != 2 || !more {
		t.Errorf("the first page of one: %d songs of %d, partial %v; want 1 of 2, partial", len(first.Items), first.TotalRecordCount, more)
	}
	if last, more := partial("&Limit=1&StartIndex=1"); len(last.Items) != 1 || last.TotalRecordCount != 2 || more {
		t.Errorf("the last page of one: %d songs of %d, partial %v; want 1 of 2, whole", len(last.Items), last.TotalRecordCount, more)
	}

	// A song marked played from an app is among the songs played.
	loud := ids(token, "/Items?ParentId="+albums["Loud Songs"])
	if status, _ := s.call(http.MethodPost, "/UserPlayedItems/"+loud["Rude Words"], app("web", token), nil); status != http.StatusOK {
		t.Fatalf("marking a song played: %d", status)
	}
	if got := list(token, "/Items?ParentId="+views["New Releases"]+recent); !slices.Contains(got, "Rude Words") || len(got) != 3 {
		t.Errorf("recently played after a song is marked: %v, want it with the two listened to", got)
	}

	// Until the upgrade has marked the songs of a user's data kept before
	// (see library.Service.MarkSongs), the library lists them, as before.
	if _, err := s.pool.Exec(t.Context(), `WITH unmarked AS (UPDATE user_data SET song = false WHERE user_id = $1)
		INSERT INTO user_data_songs_unmarked (user_id) VALUES ($1)`, listener); err != nil {
		t.Fatal(err)
	}
	if got := list(token, "/Items?ParentId="+views["New Releases"]+recent); len(got) != 3 {
		t.Errorf("recently played while the songs are not marked: %v, want the three", got)
	}

	// Another user has played nothing, and sees none of the listener's.
	s.user("other", nil)
	other := s.signIn("other", "web")
	if got := list(other, "/Items?ParentId="+views["New Releases"]+recent); len(got) != 0 {
		t.Errorf("another user's recently played: %v", got)
	}
	var theirs UserItemData
	s.get(t, "/UserItems/"+songs["Second Wind"]+"/UserData", other, &theirs)
	if theirs.Played || theirs.PlayCount != 0 {
		t.Errorf("another user's data of the song: %+v", theirs)
	}
}

// Music apps' sections of recently and frequently played songs ask for a
// library's songs by DatePlayed or PlayCount without keeping to the played
// ones. The songs played come first, those the addon's library does not
// list among them too, then its other songs, as Jellyfin lists them; a
// song the user may not play stays out.
func TestMusicAppsListThePlayedSongsFirst(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	addon := newFakeEclipse(t, "")
	token, user, views := listening(t, s, addon.url)
	child := s.user("child", func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{MaxRating: new(10)} })
	childToken := s.signIn("child", "web")
	ids := func(path string) map[string]string {
		t.Helper()
		var result QueryResult
		s.get(t, path, token, &result)
		found := map[string]string{}
		for _, item := range result.Items {
			found[item.Name] = item.Id
		}
		return found
	}
	albums := ids("/Items?ParentId=" + views["New Releases"])
	songs := ids("/Items?ParentId=" + albums["Sine Studies"])
	loud := ids("/Items?ParentId=" + albums["Loud Songs"])
	start := time.Date(2026, 11, 2, 20, 0, 0, 0, time.UTC)
	listen := func(user accounts.ID, song string, at time.Time) {
		s.handler.Listened(t.Context(), plays.Listen{User: user, Song: mustID(t, song), Name: "song", Started: at, Ended: at.Add(3 * time.Minute),
			Played: 3 * time.Minute})
	}
	listener := mustID(t, user)
	listen(listener, songs["Second Wind"], start)
	listen(listener, songs["Second Wind"], start.Add(time.Hour))
	listen(listener, songs["First Light"], start.Add(2*time.Hour))
	listen(child.ID, loud["Rude Words"], start)
	listen(child.ID, songs["First Light"], start.Add(time.Hour))

	list := func(token, query string) []string {
		t.Helper()
		var result QueryResult
		s.get(t, "/Items?IncludeItemTypes=Audio&Recursive=true&SortOrder=Descending&"+query, token, &result)
		return itemNames(result.Items)
	}
	// Top Songs lists First Light and Rude Words: Second Wind was played
	// from its album.
	top := "&ParentId=" + views["Top Songs"]
	for _, c := range []struct {
		query string
		want  []string
	}{
		{"SortBy=DatePlayed&Limit=12" + top, []string{"First Light", "Second Wind", "Rude Words"}},
		{"SortBy=PlayCount,SortName&Limit=12" + top, []string{"Second Wind", "First Light", "Rude Words"}},
		{"SortBy=DatePlayed&Limit=1&StartIndex=1" + top, []string{"Second Wind"}},
		{"SortBy=DatePlayed,SortName&Limit=12", []string{"First Light", "Second Wind", "Rude Words"}},
	} {
		if got := list(token, c.query); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.query, got, c.want)
		}
	}
	// The child played an explicit song, which their limit leaves out.
	if got, want := list(childToken, "SortBy=DatePlayed&Limit=12"+top), []string{"First Light"}; !slices.Equal(got, want) {
		t.Errorf("the child's recently played: %v, want %v", got, want)
	}
}

// A podcast's episode is no listen: its start counts a play, and its end,
// past Marked played after (%), plays it, as before songs counted their
// listens.
func TestAPodcastsEpisodeCountsAsBefore(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	addon := newFakeEclipse(t, "")
	addon.content = "podcast"
	token, _, views := listening(t, s, addon.url)
	ids := func(path string) map[string]string {
		t.Helper()
		var result QueryResult
		s.get(t, path, token, &result)
		found := map[string]string{}
		for _, item := range result.Items {
			found[item.Name] = item.Id
		}
		return found
	}
	episode := ids("/Items?ParentId=" + ids("/Items?ParentId=" + views["New Releases"])["Sine Studies"])["First Light"]
	if episode == "" {
		t.Fatal("no episode listed")
	}
	report := map[string]any{"ItemId": episode, "MediaSourceId": episode, "PositionTicks": 0}
	s.call(http.MethodPost, "/Sessions/Playing", app("web", token), report)
	report["PositionTicks"] = 100_000_000
	s.call(http.MethodPost, "/Sessions/Playing/Stopped", app("web", token), report)
	var data UserItemData
	s.get(t, "/UserItems/"+episode+"/UserData", token, &data)
	if !data.Played || data.PlayCount != 1 || data.PlaybackPositionTicks != 0 {
		t.Errorf("the user data of an episode played to its end: %+v", data)
	}
}
