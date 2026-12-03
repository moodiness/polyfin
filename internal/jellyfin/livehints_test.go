package jellyfin

import (
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// Search hints list the channels and programmes a search finds, as
// Jellyfin's do: a programme with its times and its channel, by
// identifier and name. The types asked for and left out, and the
// programme categories, narrow them as they narrow the item search. A
// programme's type is Program, as in its other descriptions.
func TestSearchHintsListChannelsAndProgrammes(t *testing.T) {
	t.Parallel()
	s, token, _ := guidedTV(t)
	var channels QueryResult
	if status := s.get(t, "/LiveTv/Channels", token, &channels); status != 200 {
		t.Fatal(status)
	}
	two := slices.IndexFunc(channels.Items, func(c BaseItemDto) bool { return c.Name == "Two" })
	if two < 0 {
		t.Fatalf("no channel Two among %d", len(channels.Items))
	}
	twoID := channels.Items[two].Id

	found := hints(t, s, token, "searchTerm=talk")
	i := slices.IndexFunc(found.SearchHints, func(h SearchHint) bool { return h.Type == "Program" && h.Name == "Talk Show" })
	if i < 0 {
		t.Fatalf("no programme hint: %v", hintNames(found))
	}
	program := found.SearchHints[i]
	if program.ChannelId == nil || *program.ChannelId != twoID || program.ChannelName != "Two" {
		t.Errorf("channel %v %q, want %s Two", program.ChannelId, program.ChannelName, twoID)
	}
	if program.StartDate == nil || program.EndDate == nil || !time.Time(*program.EndDate).After(time.Time(*program.StartDate)) {
		t.Errorf("times %v %v", program.StartDate, program.EndDate)
	}

	found = hints(t, s, token, "searchTerm=two")
	if i := slices.IndexFunc(found.SearchHints, func(h SearchHint) bool { return h.Type == "TvChannel" && h.Name == "Two" }); i < 0 {
		t.Fatalf("no channel hint: %v", hintNames(found))
	} else if found.SearchHints[i].ChannelId != nil || found.SearchHints[i].StartDate != nil {
		t.Errorf("a channel tells a channel or times: %+v", found.SearchHints[i])
	}

	for query, want := range map[string][]string{
		"searchTerm=talk&includeItemTypes=TvChannel":      {},
		"searchTerm=talk&excludeItemTypes=LiveTvProgram":  {},
		"searchTerm=talk&includeItemTypes=LiveTvProgram":  {"Program Talk Show"},
		"searchTerm=two&includeItemTypes=LiveTvProgram":   {},
		"searchTerm=two&excludeItemTypes=TvChannel":       {},
		"searchTerm=late&isMovie=true":                    {"Program Late Movie"},
		"searchTerm=talk&isMovie=true":                    {},
		"searchTerm=talk&includeMedia=false":              {},
		"searchTerm=talk&includeItemTypes=Movie,Series":   {},
		"searchTerm=late&includeItemTypes=LiveTvProgram":  {"Program Late Movie"},
		"searchTerm=two&includeItemTypes=TvChannel,Movie": {"TvChannel Two"},
	} {
		got := slices.DeleteFunc(hintNames(hints(t, s, token, query)), func(name string) bool {
			return name != "Program Talk Show" && name != "Program Late Movie" && name != "TvChannel Two"
		})
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", query, got, want)
		}
	}

	// A user whose channel rule hides the channels finds neither them
	// nor their programmes.
	member := s.user("limited", nil)
	s.limit(t, member, func(c *accounts.UserChanges) {
		c.LiveTvChannels = &accounts.ChannelRule{Mode: accounts.ChannelsOnly, Channels: []string{"none"}}
	})
	memberToken := s.signIn("limited", "tv")
	for _, term := range []string{"talk", "two"} {
		if names := hintNames(hints(t, s, memberToken, "searchTerm="+term)); slices.ContainsFunc(names, func(name string) bool {
			return name == "Program Talk Show" || name == "TvChannel Two"
		}) {
			t.Errorf("%s: hidden channels found: %v", term, names)
		}
	}
}
