package jellyfin

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/plays"
	"github.com/moodiness/polyfin/internal/stremio"
)

func TestCatalogPlaybackEvidenceAfterResuming(t *testing.T) {
	t.Parallel()
	p := playingOn(t, newProbingServer(t, 10, "ffprobe-not-installed", func(o *Options, pool *pgxpool.Pool) {
		o.History = plays.NewHistory(pool, o.Accounts.Settings, o.Logger)
		o.Plays = plays.NewTracker(func(plays.Change) {})
		t.Cleanup(o.Plays.Close)
	}))
	now := time.Now()
	p.handler.sessions = playback.NewSessions(func() time.Time { return now })
	id := p.versions[1].ID
	info := p.playbackInfo(t, "tv", p.token, p.movie, map[string]any{
		"DeviceProfile": p.profile(t, "jellyfin-web-chrome"), "MediaSourceId": id.String(), "StartTimeTicks": ticks(time.Minute),
	})
	if info.PlaySessionId == "" {
		t.Fatal("no session")
	}
	report := func(path string, position time.Duration, paused, want bool) {
		t.Helper()
		status, _ := p.call(http.MethodPost, "/Sessions/Playing"+path, app("tv", p.token), map[string]any{
			"ItemId": p.movie, "PlaySessionId": info.PlaySessionId, "MediaSourceId": id.String(), "PlayMethod": "DirectPlay",
			"IsPaused": paused, "PositionTicks": ticks(position),
		})
		if got := p.handler.History.PlayedVersions(p.user.ID); status != http.StatusNoContent || got[id] != want {
			t.Fatalf("report %s at %s: %d, versions %v, want played %t", path, position, status, got, want)
		}
	}
	report("", time.Minute, false, false)
	report("/Progress", time.Minute, false, false)
	report("/Progress", time.Minute+time.Second, true, false)
	report("/Progress", time.Minute+time.Second, false, false)
	// A buffer stall makes the actual position trail the server's estimate.
	now = now.Add(8 * time.Second)
	report("/Progress", time.Minute+5*time.Second, false, true)
	report("/Stopped", time.Minute+5*time.Second, false, true)
}

func TestCatalogAvailabilityForEachViewer(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestServer(t, 10)
	a := newWaitingAddon(t)
	installed, err := s.addons.Install(ctx, addons.Shared(), a.url, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.addons.SetLibraries(ctx, addons.Shared(), []addons.LibraryChoice{
		{AddonID: installed.ID, CatalogType: "movie", CatalogID: "top"},
		{AddonID: installed.ID, CatalogType: "series", CatalogID: "shows"},
	}); err != nil {
		t.Fatal(err)
	}
	member := s.user("member", nil)
	child := s.user("child", func(c *accounts.UserChanges) {
		c.Parental = &accounts.ParentalControl{MaxRating: new(10)}
		c.QualityGroup = new(1080)
	})
	history := plays.NewHistory(nil, func() accounts.Settings { return accounts.Settings{PlaybackHistory: true} }, nil)
	s.handler.History = history
	query := func(u accounts.User, q CatalogQuery) CatalogPage {
		t.Helper()
		page, err := s.handler.CatalogAvailability(ctx, u, q)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(page)
		if err != nil || strings.Contains(string(data), "secret") || strings.Contains(string(data), "127.0.0.1") || strings.Contains(string(data), ".mkv") {
			t.Fatalf("private stream data in page: %s (%v)", data, err)
		}
		return page
	}
	parse := func(id string) accounts.ID {
		t.Helper()
		v, err := accounts.ParseID(id)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	libs := map[string]accounts.ID{}
	for _, l := range query(member, CatalogQuery{}).Libraries {
		libs[l.Name] = parse(l.ID)
	}
	if len(libs) != 2 || a.requests("tt7001") != 0 {
		t.Fatalf("library picker: %v", libs)
	}
	if _, err := s.handler.CatalogAvailability(ctx, member, CatalogQuery{Library: accounts.ID{8}}); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("inaccessible library: %v", err)
	}
	stream := func(name string) stremio.Stream {
		return stremio.Stream{Name: "Waiting\n" + name, URL: "http://127.0.0.1:9/" + name + "?secret=1", BehaviorHints: stremio.StreamBehavior{Filename: name + ".mkv"}}
	}
	a.setStreams("tt7001", stream("Open.Door.1080p"), stream("Open.Door.2160p.HDR"))
	a.setStreams("tt7003", stream("Tall.Tale.2160p"))
	a.setStreams("tt7005:1:1", stream("Slow.Show.S01E02.1080p"))
	movies := CatalogQuery{Library: libs["Top"]}
	rows := func(u accounts.User) map[string]CatalogTitle {
		t.Helper()
		m := map[string]CatalogTitle{}
		for _, item := range query(u, movies).Items {
			m[item.Name] = item
		}
		return m
	}
	kids := rows(child)
	open := kids["Open Door"]
	if len(kids) != 3 || open.State != "available" || open.CheckedAt == nil || len(open.Versions) != 1 || open.Versions[0].Height != 1080 || open.Versions[0].Evidence != "listed" || kids["Tall Tale"].State != "missing" || kids["Far Off"].State != "upcoming" || a.requests("tt7002") != 0 || a.requests("tt7004") != 0 {
		t.Fatalf("child results: %+v", kids)
	}
	var snapshots []CatalogPage
	movies.Progress = func(page CatalogPage) error {
		snapshots = append(snapshots, page)
		return nil
	}
	adult := rows(member)
	movies.Progress = nil
	if len(snapshots) != 4 {
		t.Fatalf("got %d updates", len(snapshots))
	}
	for i, page := range snapshots {
		count := 0
		for j, item := range page.Items {
			if item.ID != snapshots[0].Items[j].ID || item.ID != adult[item.Name].ID {
				t.Fatal("title changed position or identity")
			}
			if item.State == "checking" {
				count++
			}
		}
		if count != 4-i {
			t.Fatalf("snapshot %d: %d pending", i, count)
		}
	}
	if len(adult) != 4 || len(adult["Open Door"].Versions) != 2 || adult["Tall Tale"].State != "available" {
		t.Fatalf("member results: %+v", adult)
	}
	id := parse(adult["Open Door"].ID)
	versions, err := s.library.Versions(ctx, member, id)
	if err != nil || len(versions) != 2 {
		t.Fatalf("versions: %v %d", err, len(versions))
	}
	playbackSetup{testServer: s, user: member}.analyzed(t, versions[0], "h264-aac-mp4")
	device := accounts.ID{9}
	history.RecordSourceAttempt(plays.Attempt{Started: time.Now(), User: member.ID, Item: id, Device: device}, "played", plays.AttemptSources{Version: versions[1].ID})
	history.ReportAttempt("played", member.ID, device, id, plays.ReportAdvancing, false, nil)
	counts := map[string]int{}
	for _, v := range rows(member)["Open Door"].Versions {
		counts[v.Evidence] += v.Count
	}
	if counts["analyzed"] != 1 || counts["played"] != 1 {
		t.Fatalf("evidence: %v", counts)
	}
	for _, v := range rows(child)["Open Door"].Versions {
		if v.Evidence == "played" {
			t.Fatal("another profile's play")
		}
	}
	series := query(member, CatalogQuery{Library: libs["Shows"]})
	if len(series.Items) != 1 || series.Items[0].State != "unknown" || !series.Items[0].Numbering {
		t.Fatalf("series conflict: %+v", series)
	}
	show := parse(series.Items[0].ID)
	grid := query(member, CatalogQuery{Series: show})
	if !slices.Equal(grid.Seasons, []int{1}) || len(grid.Items) != 1 || grid.Items[0].Episode != 1 || grid.Items[0].State != "unknown" || !grid.Items[0].Numbering || len(grid.Items[0].Versions) > 0 {
		t.Fatalf("mismatched episode: %+v", grid)
	}
	_, check, err := s.handler.FindRequest(ctx, member, accounts.RequestMatch{ItemID: show.String(), Season: 1, First: 1, Last: 1})
	if err != nil || check.State != accounts.RequestUnknown {
		t.Fatalf("wrong episode fulfilled request: %+v, %v", check, err)
	}
}

func TestCatalogPageFollowsDisplayedOrderAndKeepsCopies(t *testing.T) {
	t.Parallel()
	episodes := []library.Item{{ID: accounts.ID{100}, Kind: library.KindEpisode, IndexNumber: 1}}
	for i := episodePageSize + 1; i > 0; i-- {
		episodes = append(episodes, library.Item{ID: accounts.ID{byte(i)}, Kind: library.KindEpisode, ParentIndexNumber: 4, IndexNumber: i + 3, Shown: &library.Place{Season: 2, Episode: i}})
	}
	var page CatalogPage
	outlines := library.Outlines(episodes)
	first := page.episodePage(outlines, CatalogQuery{})
	if !page.More || page.Season != 2 || !slices.Equal(page.Seasons, []int{0, 2}) || len(first) != episodePageSize || episodes[first[0]].IndexNumber != 4 {
		t.Fatalf("first: %+v", page)
	}
	page = CatalogPage{}
	rest := page.episodePage(outlines, CatalogQuery{Page: 1})
	if page.More || len(rest) != 1 || episodes[rest[0]].IndexNumber != episodePageSize+4 {
		t.Fatalf("last: %+v", page)
	}
	page = CatalogPage{}
	special := page.episodePage(outlines, CatalogQuery{Season: new(0)})
	if page.Season != 0 || len(special) != 1 || episodes[special[0]].ID != episodes[0].ID {
		t.Fatalf("specials: %+v", page)
	}
	copyOfLast := outlines[rest[0]]
	copyOfLast.ID = accounts.ID{77}
	conflicts := conflictingEpisodes(append(outlines, copyOfLast))
	if len(conflicts) != 2 || !conflicts[outlines[rest[0]].ID] || !conflicts[copyOfLast.ID] {
		t.Fatalf("conflicts: %v", conflicts)
	}
	a := library.Item{ID: accounts.ID{1}, Kind: library.KindMovie, ProviderIDs: map[string]string{"Imdb": "tt12"}}
	b := a
	b.ID = accounts.ID{2}
	groups := library.CatalogGroups([]library.Item{a, b})
	titles := groupCatalog(groups, []CatalogTitle{{ID: a.ID.String(), State: "missing"}, {ID: b.ID.String(), State: "available"}})
	if len(titles) != 1 || len(titles[0].Alternatives) != 1 || titles[0].Alternatives[0].ID != b.ID.String() || titles[0].State != "missing" {
		t.Fatalf("lost an alternative: %+v", titles)
	}
}
