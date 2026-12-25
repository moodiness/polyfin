package jellyfin

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/stremio"
)

func TestExactChannelNumberOnTheFirstPageOfMixedSearch(t *testing.T) {
	t.Parallel()
	items := []library.Item{
		{Kind: library.KindMovie, Name: "5 Days"},
		{Kind: library.KindSeries, Name: "5 Nights"},
		{Kind: library.KindChannel, Number: "5.1"},
		{Kind: library.KindChannel, Number: "5.10"},
	}
	prioritizeChannelNumber(items, 2, "5")
	if items[0].Name != "5 Days" {
		t.Fatal("a partial match moved ahead of movies")
	}
	prioritizeChannelNumber(items, 2, "5.1")
	if items[0].Number != "5.1" || items[1].Name != "5 Days" || items[2].Name != "5 Nights" || items[3].Number != "5.10" {
		t.Fatal("an exact channel number should come first, with the other matches in order")
	}
}

func TestSearchChannelsByDisplayedNumber(t *testing.T) {
	t.Parallel()
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, _ := s.viewer(t, "alice", nil)
	token := s.signIn("alice", "tv")
	// The group places channel 50 before 5. Even the shortest page
	// should include the exact match, in a search and as the user types.
	if _, err := s.iptv.CreateChannelGroup(t.Context(), iptv.GroupDraft{Name: "Little Ones", FirstNumber: new(50), Rules: []iptv.Rule{
		{Field: iptv.FieldGroup, Match: iptv.MatchEquals, Value: "Kids"}}}); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/Items?Recursive=true&IncludeItemTypes=LiveTvChannel", "/Users/" + alice.ID.String() + "/Items?IncludeItemTypes=TvChannel,Movie", "/LiveTv/Channels?AddCurrentProgram=true"} {
		for term, want := range map[string]string{"5": "5", "50": "50", "órbe": "50"} {
			var page QueryResult
			s.get(t, route+"&SearchTerm="+url.QueryEscape(term)+"&Limit=1", token, &page)
			if len(page.Items) != 1 || page.Items[0].Number != want || page.Items[0].ChannelNumber != want {
				t.Errorf("%s term %q got %v, want channel %s", route, term, programNames(page), want)
			}
		}
	}
	var hints struct {
		SearchHints []struct{ Name, ChannelNumber string }
	}
	s.get(t, "/Search/Hints?SearchTerm=5&Limit=1", token, &hints)
	if len(hints.SearchHints) != 1 || hints.SearchHints[0].Name != `Zeb "One"` || hints.SearchHints[0].ChannelNumber != "5" {
		t.Errorf("number hints %+v", hints)
	}
	var page QueryResult
	s.get(t, "/LiveTv/Channels?SearchTerm=5&StartIndex=1&Limit=1", token, &page)
	if page.TotalRecordCount != 2 || page.StartIndex != 1 || len(page.Items) != 1 || page.Items[0].Number != "50" {
		t.Fatalf("second page of 5: %d %v", page.TotalRecordCount, programNames(page))
	}
	if code, _ := s.call(http.MethodPost, "/UserFavoriteItems/"+page.Items[0].Id, app("tv", token), nil); code != http.StatusOK {
		t.Fatalf("mark favorite: %d", code)
	}
	for _, route := range []string{"/Items?IncludeItemTypes=TvChannel", "/Items?IncludeItemTypes=TvChannel,Movie", "/LiveTv/Channels?AddCurrentProgram=false"} {
		s.get(t, route+"&SearchTerm=5&IsFavorite=true&Limit=1", token, &page)
		if page.TotalRecordCount != 1 || len(page.Items) != 1 || page.Items[0].Number != "50" || !page.Items[0].UserData.IsFavorite {
			t.Errorf("%s favorite matches: %d %v", route, page.TotalRecordCount, programNames(page))
		}
	}
}

func TestChannelFiltersFromOptionalSections(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	s.user("member", nil)
	token := s.signIn("member", "tv")
	manifest := stremio.Manifest{ID: "tv", Name: "TV", Version: "1", Types: []string{"tv"},
		Resources: []stremio.Resource{{Name: "catalog"}, {Name: "stream"}},
		Catalogs: []stremio.Catalog{{Type: "tv", ID: "channels", Name: "Channels",
			Extra: []stremio.Extra{{Name: "genre", Options: []string{"News", "Sport"}}}}}}
	installServed(t, s, manifest, func(w http.ResponseWriter, r *http.Request) {
		channels := []stremio.Meta{{ID: "tv:one", Type: "tv", Name: "One"}, {ID: "tv:two", Type: "tv", Name: "Two"}}
		switch r.URL.Path {
		case "/catalog/tv/channels.json":
		case "/catalog/tv/channels/genre=News.json":
			channels = channels[:1]
		case "/catalog/tv/channels/genre=Sport.json":
			channels = channels[1:]
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"metas": channels})
	})
	var menu struct{ Genres []NameGuidPair }
	s.get(t, "/Items/Filters2?IncludeItemTypes=LiveTvChannel", token, &menu)
	if len(menu.Genres) != 2 || menu.Genres[0].Name != "News" || menu.Genres[1].Name != "Sport" {
		t.Fatalf("filters: %v", menu.Genres)
	}
	filter := "GenreIds=" + menu.Genres[1].Id
	var page QueryResult
	s.get(t, "/LiveTv/Channels?Fields=Genres&"+filter, token, &page)
	if len(page.Items) != 1 || page.Items[0].Name != "Two" || page.Items[0].Genres == nil || !slices.Equal(*page.Items[0].Genres, []string{"Sport"}) {
		t.Fatalf("filtered channels: %v", page.Items)
	}
	var ids []string
	s.get(t, "/Polyfin/LiveTv/ChannelIds?"+filter, token, &ids)
	if !slices.Equal(ids, []string{page.Items[0].Id}) {
		t.Fatalf("web player matches: %v", ids)
	}
}

func TestChannelFiltersRespectTheVisibleLineup(t *testing.T) {
	t.Parallel()
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, _ := s.viewer(t, "alice", nil)
	token := s.signIn("alice", "tv")
	// The group list covers all allowed pages, including when a filter
	// matches nothing. It never gives away a category the viewer cannot see.
	groups := func(as string) []string {
		t.Helper()
		var menu videoFilters
		s.get(t, "/Items/Filters?IncludeItemTypes=LiveTvChannel", as, &menu)
		return menu.Genres
	}
	read := func(as, q string) QueryResult {
		t.Helper()
		var p QueryResult
		s.get(t, "/LiveTv/Channels?"+q, as, &p)
		return p
	}
	p := read(token, "SearchTerm=jun&Limit=1")
	if !slices.Equal(groups(token), []string{"Kids", "News"}) || p.TotalRecordCount != 1 || !slices.Equal(programNames(p), []string{"Orbe Junior"}) {
		t.Errorf("search %v %v", groups(token), programNames(p))
	}
	p = read(token, "Genres=news&SearchTerm=jun")
	if p.TotalRecordCount != 0 || len(p.Items) != 0 || len(groups(token)) != 2 {
		t.Errorf("empty page %v %v", groups(token), programNames(p))
	}
	channels, err := s.library.Channels(t.Context(), alice)
	if err != nil || len(channels) != 2 {
		t.Fatal(len(channels), err)
	}
	if err = s.library.SaveOverrides(t.Context(), channels[0], library.Overrides{Name: new("Télésport"), Genres: []string{"Local | Sports, HD", "Music"}}); err != nil {
		t.Fatal(err)
	}
	var menu struct{ Genres []NameGuidPair }
	s.get(t, "/Items/Filters2?IncludeItemTypes=TvChannel", token, &menu)
	if len(menu.Genres) != 3 || menu.Genres[1].Name != "Local | Sports, HD" {
		t.Fatalf("filters: %v", menu.Genres)
	}
	group := "GenreIds=" + menu.Genres[1].Id
	p = read(token, group+"&SearchTerm=tele&Fields=Genres")
	if len(p.Items) != 1 || p.Items[0].Name != "Télésport" || p.Items[0].Genres == nil || p.Items[0].CurrentProgram == nil {
		t.Errorf("renamed %v", programNames(p))
	}
	var ids []string
	s.get(t, "/Polyfin/LiveTv/ChannelIds?"+group+"&SearchTerm=tele", token, &ids)
	if !slices.Equal(ids, []string{channels[0].ID.String()}) {
		t.Errorf("web player matches %v", ids)
	}
	var menuPage QueryResult
	s.get(t, "/Genres?ParentId="+liveTvViewID.String(), token, &menuPage)
	if !slices.Equal(programNames(menuPage), []string{"Kids", "Local | Sports, HD", "Music"}) {
		t.Errorf("genres: %v", programNames(menuPage))
	}
	for _, route := range []string{"/Items?IncludeItemTypes=TvChannel&", "/Items?ParentId=" + liveTvViewID.String() + "&IncludeItemTypes=LiveTvChannel&"} {
		var channels QueryResult
		s.get(t, route+group, token, &channels)
		if !slices.Equal(programNames(channels), []string{"Télésport"}) {
			t.Errorf("by genre id %s %v", route, programNames(channels))
		}
	}
	p = read(token, "ChannelIds="+channels[1].ID.String()+"&AddCurrentProgram=false")
	if len(p.Items) != 1 || p.Items[0].Name != "Orbe Junior" || p.Items[0].CurrentProgram != nil {
		t.Errorf("by id: %v", programNames(p))
	}
	member := s.user("member", func(c *accounts.UserChanges) { c.UseSharedAddons = new(true) })
	kids := channelChoice(t, s.testServer, true, "Kids")
	s.limit(t, member, func(c *accounts.UserChanges) {
		c.LiveTvChannels = &accounts.ChannelRule{Mode: accounts.ChannelsExcept, Groups: []string{kids}}
	})
	restricted := s.signIn("member", "tv")
	for _, filter := range []string{"SearchTerm=2", "Genres=Kids", "ChannelIds=" + channels[1].ID.String()} {
		s.get(t, "/Polyfin/LiveTv/ChannelIds?"+filter, restricted, &ids)
		if len(ids) != 0 {
			t.Errorf("restricted web player matches %v", ids)
		}
		p = read(restricted, filter)
		if p.TotalRecordCount != 0 || len(p.Items) != 0 || !slices.Equal(groups(restricted), []string{"Local | Sports, HD", "Music"}) {
			t.Errorf("restricted %s: %v %v", filter, groups(restricted), programNames(p))
		}
	}
	s.limit(t, member, func(c *accounts.UserChanges) { c.LiveTv = new(false) })
	if code, _ := s.call(http.MethodGet, "/Polyfin/LiveTv/ChannelIds?SearchTerm=5", app("tv", restricted), nil); code != http.StatusForbidden {
		t.Errorf("Live TV off: %d", code)
	}
}

func TestOnNowIncludesTheChannelAndTimes(t *testing.T) {
	t.Parallel()
	s, token, _ := guidedTV(t)
	airingNow(t, s, token, "Now", "Talk Show")
	for _, fields := range []string{"", "&EnableImages=false&EnableUserData=false", "&Fields=ChannelInfo,PrimaryImageAspectRatio"} {
		var page QueryResult
		s.get(t, "/LiveTv/Programs/Recommended?IsAiring=true"+fields, token, &page)
		if len(page.Items) != 2 {
			t.Fatalf("expected two channels, got %v", programNames(page))
		}
		for _, item := range page.Items {
			if item.ChannelName == "" || item.ChannelNumber == "" || item.StartDate == nil || item.EndDate == nil || item.ChannelId == nil {
				t.Errorf("%s: %s missing times or channel: %s %s", fields, item.Name, item.ChannelName, item.ChannelNumber)
			}
		}
	}
}
