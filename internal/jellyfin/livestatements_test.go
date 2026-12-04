package jellyfin

import (
	"io"
	"log/slog"
	"net/url"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/stremio"
)

// Once the guide was shown, a channel's details read its record once, its
// line-up not at all, nor which download of its guide is current, a page
// of channels and a programme search check no saved channel again, and a
// search reads the guide once, without looking for titles to fold.
func TestLiveTvRequestsRepeatNoStatement(t *testing.T) {
	t.Parallel()
	provider := newReplayProvider(t, "")
	s := newTestServer(t, 10)
	member := s.user("member", nil)
	token := s.signIn("member", "tv")
	addReplaySource(t, s, provider)
	user := member.ID.String()
	restarted, counter := restartCounting(t, s, func(lib *library.Service, pool *pgxpool.Pool) {
		channels := iptv.New(pool, s.addons, stremio.NewClient("test"), slog.New(slog.NewTextHandler(io.Discard, nil)), s.store.Settings)
		lib.UseIPTV(channels)
		channels.OnChange(lib.LineupChanged)
	})
	page := "/LiveTv/Channels?UserId=" + user + "&StartIndex=0&Limit=500&EnableFavoriteSorting=true&AddCurrentProgram=false&EnableUserData=false"
	var channels QueryResult
	restarted.get(t, page, token, &channels)
	i := slices.IndexFunc(channels.Items, func(c BaseItemDto) bool { return c.Name == "Orbe" })
	if i < 0 {
		t.Fatalf("channels: %v", itemNames(channels.Items))
	}
	search := "/Items?" + url.Values{"userId": {user}, "searchTerm": {"tomorrow"}, "IncludeItemTypes": {"LiveTvProgram"}, "Recursive": {"true"},
		"Limit": {"100"}}.Encode()
	for _, tc := range []struct {
		path string
		none []string
		once []string
	}{
		{"/Items/" + channels.Items[i].Id + "?userId=" + user, []string{"FROM iptv_lineup", "iptv_sources i JOIN addons", "xmin FROM items",
			"FROM live_guides WHERE"}, []string{"SELECT key, data FROM items WHERE id"}},
		{page, []string{"xmin FROM items", "FROM iptv_lineup"}, nil},
		{search, []string{"xmin FROM items", "search IS NULL"}, []string{"p.search LIKE"}},
	} {
		var into any
		restarted.get(t, tc.path, token, &into)
		counter.reset()
		if status := restarted.get(t, tc.path, token, &into); status != 200 {
			t.Fatalf("%s: %d", tc.path, status)
		}
		for _, part := range tc.none {
			if n := sentWith(counter, part); n != 0 {
				t.Errorf("%s: %d statements with %q:\n%s", tc.path, n, part, counter.mostSent(20))
			}
		}
		for _, part := range tc.once {
			if n := sentWith(counter, part); n != 1 {
				t.Errorf("%s: %d statements with %q, want 1:\n%s", tc.path, n, part, counter.mostSent(20))
			}
		}
	}
	// Zeb One and Quill share their guide channel.
	var found QueryResult
	if restarted.get(t, search, token, &found); !slices.Equal(itemNames(found.Items), []string{"Tomorrow", "Tomorrow"}) {
		t.Errorf("found %v", itemNames(found.Items))
	}
}

// Once a start read ahead (see cmd/polyfin), a channel's first details
// read neither its source's User-Agent nor the versions administrators
// pinned or blocked.
func TestStartReadsAheadForChannelDetails(t *testing.T) {
	t.Parallel()
	provider := newReplayProvider(t, "")
	s := newTestServer(t, 10)
	member := s.user("member", nil)
	token := s.signIn("member", "tv")
	addReplaySource(t, s, provider)
	user := member.ID.String()
	var channels *iptv.Service
	restarted, counter := restartCounting(t, s, func(lib *library.Service, pool *pgxpool.Pool) {
		channels = iptv.New(pool, s.addons, stremio.NewClient("test"), slog.New(slog.NewTextHandler(io.Discard, nil)), s.store.Settings)
		lib.UseIPTV(channels)
		channels.OnChange(lib.LineupChanged)
	})
	var page QueryResult
	restarted.get(t, "/LiveTv/Channels?UserId="+user+"&StartIndex=0&Limit=500&AddCurrentProgram=false", token, &page)
	i := slices.IndexFunc(page.Items, func(c BaseItemDto) bool { return c.Name == "Orbe" })
	if i < 0 {
		t.Fatalf("channels: %v", itemNames(page.Items))
	}
	if err := channels.ReadAgents(t.Context()); err != nil {
		t.Fatal(err)
	}
	restarted.library.ReadVersionChoices(t.Context())
	counter.reset()
	var details BaseItemDto
	if status := restarted.get(t, "/Items/"+page.Items[i].Id+"?userId="+user, token, &details); status != 200 || details.Name != "Orbe" {
		t.Fatalf("details: %d %q", status, details.Name)
	}
	for _, part := range []string{"iptv_sources i JOIN addons", "FROM version_pins", "FROM version_blocks"} {
		if n := sentWith(counter, part); n != 0 {
			t.Errorf("%d statements with %q:\n%s", n, part, counter.mostSent(20))
		}
	}
}
