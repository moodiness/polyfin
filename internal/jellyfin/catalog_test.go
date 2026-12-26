package jellyfin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/metrics"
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
	// Even when other requests hold every turn, a known release date
	// can be sent immediately. Disconnect before any turn is granted.
	blocked := movies
	blocked.TakeCheck = func(ctx context.Context) (func(), error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	frames := 0
	blocked.Progress = func(page CatalogPage) error {
		frames++
		if frames == 1 {
			return nil
		}
		if item := page.Items[3]; item.Name != "Far Off" || item.State != "upcoming" || item.CheckedAt == nil {
			t.Errorf("first result: %+v", page.Items)
		}
		return context.Canceled
	}
	if _, err := s.handler.CatalogAvailability(ctx, member, blocked); !errors.Is(err, context.Canceled) || frames != 2 {
		t.Fatalf("reader disconnected after %d frames: %v", frames, err)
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

func sampleCatalog(t *testing.T, count int) (testServer, *waitingAddon, accounts.User, CatalogQuery) {
	t.Helper()
	shows, details := sampleSeries(count)
	return seriesCatalog(t, shows, details)
}

func sampleSeries(count int) ([]stremio.Meta, map[string]stremio.Meta) {
	var shows []stremio.Meta
	details := map[string]stremio.Meta{}
	for i := range count {
		id := fmt.Sprintf("tt8%03d", i)
		show := stremio.Meta{ID: id, Type: "series", Name: fmt.Sprintf("Series %d", i)}
		shows = append(shows, show)
		for n := 1; n <= seriesSample+1; n++ {
			show.Videos = append(show.Videos, stremio.Video{ID: fmt.Sprintf("%s:1:%d", id, n),
				Season: 1, Episode: stremio.Number(n), Released: "2010-01-01T00:00:00.000Z"})
		}
		details[id] = show
	}
	return shows, details
}

func seriesCatalog(t *testing.T, shows []stremio.Meta, details map[string]stremio.Meta) (testServer, *waitingAddon, accounts.User, CatalogQuery) {
	t.Helper()
	s := newTestServer(t, 10)
	a := newWaitingAddon(t)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), a.url, false); err != nil {
		t.Fatal(err)
	}
	s.withLibrary(t, addons.Shared(), libraryAddon(t, "Shows", "series", shows, details), "series")
	user := s.user("member", nil)
	ctx := t.Context()
	libs, err := s.library.MovieCatalogs(ctx, user)
	if err != nil || len(libs) != 1 {
		t.Fatalf("libraries: %v, %v", libs, err)
	}
	return s, a, user, CatalogQuery{Library: libs[0].ID}
}

// Admit the first batch together, so no worker can get a second
// turn while another worker is still starting.
func firstCatalogChecks(q *CatalogQuery) *atomic.Int32 {
	var turns atomic.Int32
	ready := make(chan struct{})
	q.TakeCheck = func(ctx context.Context) (func(), error) {
		n := turns.Add(1)
		if n > CatalogCheckLimit {
			return nil, context.DeadlineExceeded
		}
		if n == CatalogCheckLimit {
			close(ready)
		}
		select {
		case <-ready:
			return func() {}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return &turns
}

// A movie and a series whose episodes we already know can both
// make progress while the first two series wait for descriptions.
func TestCatalogStartsACheckAlongsideSeriesDescriptions(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"movie", "series"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			shows, details := sampleSeries(4)
			last := "tt8003:1:1"
			if kind == "movie" {
				shows[3].Type, last = "movie", "tt8003"
			}
			s, a, user, q := seriesCatalog(t, shows, details)
			ctx := t.Context()
			page, err := s.library.AvailabilityTitles(ctx, user, "", q.Library, 0, 4)
			if err != nil || len(page.Items) != 4 {
				t.Fatalf("titles: %+v, %v", page, err)
			}
			if kind == "series" {
				if _, err := s.library.CatalogEpisodes(ctx, user, page.Items[3].ID, func([]library.EpisodeOutline) []int { return nil }); err != nil {
					t.Fatal(err)
				}
			}
			for _, id := range []string{"tt8000:1:1", "tt8001:1:1", "tt8002:1:1", last} {
				a.setStreams(id, stremio.Stream{Name: "1080p", URL: "http://127.0.0.1:9/file"})
			}
			firstCatalogChecks(&q)
			q.Progress = func(p CatalogPage) error {
				for i, item := range p.Items {
					if item.Name != page.Items[i].Name {
						t.Errorf("title moved at %d: %s", i, item.Name)
					}
				}
				return nil
			}
			got, err := s.handler.CatalogAvailability(ctx, user, q)
			if err != nil || len(got.Items) != 4 || got.Items[2].State != accounts.RequestUnknown || got.Items[3].State != accounts.RequestAvailable {
				t.Fatalf("first checks: %+v, %v", got, err)
			}
			if a.requests("tt8002:1:1") != 0 || a.requests(last) != 1 {
				t.Fatal("expected the fourth title to get the third turn")
			}
		})
	}
}

func TestCatalogCanRetryASkippedSeriesDescription(t *testing.T) {
	t.Parallel()
	s, a, user, q := sampleCatalog(t, 2)
	var elapsed atomic.Int64
	start := time.Now()
	s.library.SetClock(func() time.Time { return start.Add(time.Duration(elapsed.Load())) })
	s.library.SetPacing(1, 15*time.Second)
	for _, id := range []string{"tt8000:1:1", "tt8001:1:1"} {
		a.setStreams(id, stremio.Stream{Name: "1080p", URL: "http://127.0.0.1:9/file"})
	}
	for _, wait := range []time.Duration{0, time.Second, 16 * time.Second} {
		elapsed.Store(int64(wait))
		page, err := s.handler.CatalogAvailability(t.Context(), user, q)
		if err != nil || len(page.Items) != 2 {
			t.Fatalf("page: %+v, %v", page, err)
		}
		want := 1
		if wait > 15*time.Second {
			want = 2
		}
		available := 0
		for _, item := range page.Items {
			if item.State == accounts.RequestAvailable {
				available++
			} else if item.State != accounts.RequestUnknown {
				t.Fatalf("unverified series: %+v", item)
			}
		}
		requests := a.requests("tt8000:1:1") + a.requests("tt8001:1:1")
		if page.Limited != (want == 1) || available != want || requests != want {
			t.Fatalf("at %v: limited %v, %d available, %d requests", wait, page.Limited, available, requests)
		}
	}
}

// A page has eight titles, enough for one request each under the usual
// stream limit. Three series without matches used to spend all eight
// requests on their own before the rest of the page got a turn.
func TestCatalogSharesStreamRequestsAcrossSeries(t *testing.T) {
	t.Parallel()
	s, a, user, q := sampleCatalog(t, catalogPageSize)
	page, err := s.handler.CatalogAvailability(t.Context(), user, q)
	if err != nil || len(page.Items) != catalogPageSize || !page.Limited {
		t.Fatalf("page: %v, %v", page, err)
	}
	first, total := 0, 0
	for i, title := range page.Items {
		id := fmt.Sprintf("tt8%03d", i)
		first += a.requests(id + ":1:1")
		for n := 1; n <= seriesSample+1; n++ {
			total += a.requests(fmt.Sprintf("%s:1:%d", id, n))
		}
		if title.Name != fmt.Sprintf("Series %d", i) || title.State != accounts.RequestUnknown || a.requests(id+":1:4") != 0 {
			t.Fatalf("incomplete sample at %d: %+v", i, title)
		}
	}
	// The other workers can still be fetching their series descriptions
	// when a worker starts the second episode of an earlier series.
	if total != 8 || first < catalogPageSize-(CatalogCheckLimit-1) {
		t.Fatalf("checked %d distinct series in %d stream requests", first, total)
	}
}

// Two descriptions can claim the same video. If another listing moves
// it during the preview, its streams no longer answer for this series.
func TestCatalogDoesNotCreditAnEpisodeThatMovedToAnotherSeries(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	const video = "tt8000:1:1"
	shows := []stremio.Meta{{ID: "tt8000", Type: "series", Name: "One"}, {ID: "tt8001", Type: "series", Name: "Two"}}
	details := map[string]stremio.Meta{}
	for _, show := range shows {
		show.Videos = []stremio.Video{{ID: video, Season: 1, Episode: 1, Released: "2010-01-01T00:00:00Z"}}
		details[show.ID] = show
	}
	s, a, user, libraryPage := seriesCatalog(t, shows, details)
	a.setStreams(video, stremio.Stream{Name: "1080p", URL: "http://127.0.0.1:9/file"})
	page, err := s.library.AvailabilityTitles(ctx, user, "", libraryPage.Library, 0, 2)
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("series: %+v, %v", page, err)
	}
	q := CatalogQuery{Series: page.Items[0].ID, Progress: func(CatalogPage) error {
		_, err := s.library.CatalogEpisodes(ctx, user, page.Items[1].ID, func([]library.EpisodeOutline) []int { return []int{0} })
		return err
	}}
	got, err := s.handler.CatalogAvailability(ctx, user, q)
	if err != nil || len(got.Items) != 1 || got.Items[0].State != accounts.RequestUnknown || a.requests(video) != 0 {
		t.Fatalf("moved episode: %+v, %v, stream requests %d", got, err, a.requests(video))
	}
	id, err := accounts.ParseID(got.Items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if versions, ok, err := s.library.WatchlistVersions(ctx, user, id, q.Series); err != nil || ok || len(versions) != 0 || a.requests(video) != 0 {
		t.Fatalf("watchlist credited the old series: %d versions, complete %v, %v", len(versions), ok, err)
	}
	if versions, ok, err := s.library.WatchlistVersions(ctx, user, id, page.Items[1].ID); err != nil || !ok || len(versions) != 1 {
		t.Fatalf("new series lost its episode: %d versions, complete %v, %v", len(versions), ok, err)
	}
}

// All three workers would be busy waiting for the earlier episodes if
// the fourth had to wait in page order. Give only the first batch turns.
func TestCatalogChecksAFreshEpisodeBeforeWaitingForTheOthers(t *testing.T) {
	t.Parallel()
	s, a, user, q := sampleCatalog(t, 1)
	ctx := t.Context()
	page, err := s.library.AvailabilityTitles(ctx, user, "", q.Library, 0, 1)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("series: %+v, %v", page, err)
	}
	series := page.Items[0].ID
	episodes, err := s.library.CatalogEpisodes(ctx, user, series, func([]library.EpisodeOutline) []int { return []int{3} })
	if err != nil || len(episodes) != 1 {
		t.Fatalf("episode: %+v, %v", episodes, err)
	}
	const last = "tt8000:1:4"
	a.setStreams(last, stremio.Stream{Name: "1080p", URL: "http://127.0.0.1:9/file"})
	if versions, ok, err := s.library.CatalogVersions(ctx, user, episodes[0].ID, series, nil); err != nil || !ok || len(versions) != 1 {
		t.Fatalf("priming the last episode: %d versions, complete %v, %v", len(versions), ok, err)
	}
	q = CatalogQuery{Series: series}
	turns := firstCatalogChecks(&q)
	q.Progress = func(p CatalogPage) error {
		for i, item := range p.Items {
			if item.Episode != i+1 {
				t.Errorf("progress changed the episode order: %+v", p.Items)
			}
		}
		return nil
	}
	got, err := s.handler.CatalogAvailability(ctx, user, q)
	if err != nil || len(got.Items) != 4 || got.Items[3].State != accounts.RequestAvailable || got.Items[2].State != accounts.RequestUnknown {
		t.Fatalf("first batch: %+v, %v", got, err)
	}
	if turns.Load() != 4 || a.requests(last) != 1 || a.requests("tt8000:1:3") != 0 {
		t.Fatalf("turns %d, requests to last episode %d", turns.Load(), a.requests(last))
	}
}

//nolint:paralleltest // reads process-wide histogram counts before and after each request
func TestCatalogReturnsTheFirstMatchingEpisodeAndCountsEachStageOnce(t *testing.T) {
	s, a, user, q := sampleCatalog(t, 2)
	stream := stremio.Stream{Name: "1080p", URL: "http://127.0.0.1:9/file"}
	a.setStreams("tt8000:1:2", stream)
	a.setStreams("tt8001:1:1", stream)
	var turns, released atomic.Int32
	q.TakeCheck = func(context.Context) (func(), error) {
		turns.Add(1)
		return func() { released.Add(1) }, nil
	}
	counts := func() [3]float64 {
		var n [3]float64
		for i, stage := range []string{"titles", "first_available", "complete"} {
			n[i] = metrics.Value("polyfin_catalog_availability_duration_seconds", map[string]string{"view": "library", "stage": stage})
		}
		return n
	}
	before := counts()
	page, err := s.handler.CatalogAvailability(t.Context(), user, q)
	if err != nil || len(page.Items) != 2 || page.Items[0].Episode != 2 || page.Items[1].Episode != 1 {
		t.Fatalf("episodes: %+v, %v", page, err)
	}
	if turns.Load() != 3 || released.Load() != 3 || a.requests("tt8000:1:3")+a.requests("tt8001:1:2") != 0 {
		t.Fatalf("turns taken %d, released %d", turns.Load(), released.Load())
	}
	if got := counts(); got != [3]float64{before[0] + 1, before[1] + 1, before[2] + 1} {
		t.Fatalf("stage counts before %v, after %v", before, got)
	}
	// A reader that leaves after the first frame has seen only titles.
	q.Progress = func(CatalogPage) error { return context.Canceled }
	if _, err := s.handler.CatalogAvailability(t.Context(), user, q); !errors.Is(err, context.Canceled) || turns.Load() != 3 {
		t.Fatalf("after disconnect: %v, %d turns", err, turns.Load())
	}
	if got := counts(); got != [3]float64{before[0] + 2, before[1] + 1, before[2] + 1} {
		t.Fatalf("stage counts after disconnect: %v", got)
	}
}

// Even a whole page of series may read the series and cached descriptions
// together. Only the sampled episodes need their own item lookups.
func TestCatalogReadsThePageAfterItsPreview(t *testing.T) {
	t.Parallel()
	s, a, user, q := sampleCatalog(t, catalogPageSize)
	for i := range catalogPageSize {
		a.setStreams(fmt.Sprintf("tt8%03d:1:1", i), stremio.Stream{Name: "1080p", URL: fmt.Sprintf("http://127.0.0.1:9/file-%d", i)})
	}
	db, counter := countedPool(t, s.pool)
	opt := s.handler.Options
	opt.Library = library.New(db, s.addons, opt.Stremio, opt.Logger, s.store.Settings)
	opt.Library.SetFollowUps()
	handler := New(opt)
	for visit := range 2 {
		previews := 0
		q.Progress = func(page CatalogPage) error {
			if previews == 0 {
				counter.reset()
				for _, item := range page.Items {
					if item.State != "checking" {
						t.Fatalf("preview: %s", item.State)
					}
				}
			}
			previews++
			return nil
		}
		page, err := handler.CatalogAvailability(t.Context(), user, q)
		if err != nil || len(page.Items) != catalogPageSize || previews != catalogPageSize {
			t.Fatalf("%d results, %d updates: %v", len(page.Items), previews, err)
		}
		for i, item := range page.Items {
			if item.State != accounts.RequestAvailable || a.requests(fmt.Sprintf("tt8%03d:1:1", i)) != 1 {
				t.Fatalf("series %d: %s", i, item.State)
			}
		}
		if reads := counter.matching("SELECT key, data FROM items WHERE id ="); reads > catalogPageSize || visit > 0 && reads > 0 {
			t.Errorf("%d individual reads for %d series on visit %d", reads, catalogPageSize, visit+1)
		}
		if reads := counter.matching("SELECT meta, fetched_at FROM metas WHERE"); reads > 0 {
			t.Errorf("%d individual metadata reads", reads)
		}
	}
}

// The second source cannot answer until the client sees the first
// permitted version. No sleeps or assumptions about worker order.
func TestCatalogShowsAnAllowedMatchWhileAnotherSourceIsPending(t *testing.T) {
	t.Parallel()
	slow, fast := newHeldAddon(t, "Slow", false), newHeldAddon(t, "Fast", false)
	fast.answer()
	defer slow.answer()
	h := heldOn(t, newTestServer(t, 10), slow.url, fast.url)
	ctx := t.Context()
	libs, err := h.library.MovieCatalogs(ctx, h.user)
	if err != nil || len(libs) != 1 {
		t.Fatalf("libraries: %v, %v", libs, err)
	}
	limited := h.user
	limited.QualityGroup = 720
	var snapshots []CatalogTitle
	q := CatalogQuery{Library: libs[0].ID, Progress: func(p CatalogPage) error {
		if len(p.Items) != 1 {
			return fmt.Errorf("got %d titles", len(p.Items))
		}
		item := p.Items[0]
		snapshots = append(snapshots, item)
		if item.State == accounts.RequestAvailable {
			slow.answer()
		}
		return nil
	}}
	check := func(row CatalogTitle, want int, partial bool) {
		t.Helper()
		if row.State != accounts.RequestAvailable || row.CheckedAt == nil || row.Incomplete != partial || len(row.Versions) != 1 || row.Versions[0].Height != 720 || row.Versions[0].Count != want {
			t.Fatalf("want %d permitted versions, partial %v, got %+v", want, partial, row)
		}
		if b, err := json.Marshal(row); err != nil || strings.Contains(string(b), "127.0.0.1") || strings.Contains(string(b), ".mkv") {
			t.Fatal("exposed a private link")
		}
	}
	p, err := h.handler.CatalogAvailability(ctx, limited, q)
	if err != nil || p.Limited || len(p.Items) != 1 || len(snapshots) != 2 || snapshots[0].State != "checking" {
		t.Fatalf("catalog: %v, frames %+v, %v", p, snapshots, err)
	}
	check(snapshots[1], 1, true)
	check(p.Items[0], 2, false)
	q.Progress = nil
	p, err = h.handler.CatalogAvailability(ctx, limited, q)
	if err != nil || len(p.Items) != 1 {
		t.Fatalf("repeat: %+v, %v", p, err)
	}
	check(p.Items[0], 2, false)
	p, err = h.handler.CatalogAvailability(ctx, h.user, q)
	if err != nil || len(p.Items) != 1 || len(p.Items[0].Versions) != 2 || p.Items[0].Incomplete || slow.asked.Load() != 1 || fast.asked.Load() != 1 {
		t.Fatalf("unrestricted: %+v, %v, calls %d %d", p, err, slow.asked.Load(), fast.asked.Load())
	}
}

func TestCatalogDisconnectAfterAMatchKeepsTheSharedLookup(t *testing.T) {
	t.Parallel()
	slow, fast := newHeldAddon(t, "Slow", false), newHeldAddon(t, "Fast", false)
	fast.answer()
	defer slow.answer()
	h := heldOn(t, newTestServer(t, 10), fast.url, slow.url)
	ctx := t.Context()
	libs, err := h.library.MovieCatalogs(ctx, h.user)
	if err != nil || len(libs) != 1 {
		t.Fatalf("libraries: %v, %v", libs, err)
	}
	q := CatalogQuery{Library: libs[0].ID}
	q.Progress = func(page CatalogPage) error {
		if page.Items[0].Incomplete {
			return context.Canceled
		}
		return nil
	}
	if _, err := h.handler.CatalogAvailability(ctx, h.user, q); !errors.Is(err, context.Canceled) {
		t.Fatalf("client left: %v", err)
	}
	slow.answer()
	q.Progress = nil
	p, err := h.handler.CatalogAvailability(ctx, h.user, q)
	if err != nil || len(p.Items) != 1 || len(p.Items[0].Versions) != 2 || p.Items[0].Incomplete || slow.asked.Load() != 1 || fast.asked.Load() != 1 {
		t.Fatalf("reopened: %+v, %v, calls %d %d", p, err, slow.asked.Load(), fast.asked.Load())
	}
}

// Expire the page when its first match arrives, without spending the
// whole page budget in a test. The browser itself is still connected.
type catalogDeadline struct{ context.Context }

func (c catalogDeadline) Err() error {
	if c.Context.Err() != nil {
		return context.DeadlineExceeded
	}
	return nil
}

func TestCatalogDeadlineKeepsTheMatchFromThisCheck(t *testing.T) {
	t.Parallel()
	slow, fast := newHeldAddon(t, "Slow", false), newHeldAddon(t, "Fast", false)
	fast.answer()
	defer slow.answer()
	h := heldOn(t, newTestServer(t, 10), fast.url, slow.url)
	ctx, expire := context.WithCancel(t.Context())
	defer expire()
	id, _ := accounts.ParseID(h.movie)
	item := library.Item{ID: id, Kind: library.KindMovie, Name: "Movie"}
	job := &catalogJob{title: catalogIdentity(item), pending: []library.Item{item}, complete: true}
	var seen CatalogTitle
	more := h.handler.checkCatalogItem(catalogDeadline{ctx}, h.user, job, versionMatch{}, nil, func(title CatalogTitle) {
		seen = title
		expire()
	})
	if more || seen.CheckedAt == nil || !job.title.Incomplete || job.title.CheckedAt != seen.CheckedAt || job.title.State != accounts.RequestAvailable || len(job.title.Versions) != 2 {
		t.Fatalf("after deadline: %+v, more %v", job.title, more)
	}
}
