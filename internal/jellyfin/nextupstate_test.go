package jellyfin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/userdata"
)

// refreshNextUp runs the refresh of Next Up until no row is left to work
// out now (see library.Service.UpdateNextUp).
func (s testServer) refreshNextUp(t *testing.T) {
	t.Helper()
	s.library.UseUsers(s.store.User)
	for range 100 {
		n, err := s.library.UpdateNextUp(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
	t.Fatal("the refresh of Next Up does not end")
}

// followedShows is an addon of series "Show N" whose episodes a test sets
// and changes, with their genres, which counts the requests for their
// descriptions, those under way at once, and can hold them or refuse them
// for its rate, or answer with a chosen HTTP status.
type followedShows struct {
	mu       sync.Mutex
	episodes map[int][]stremio.Video
	genres   []string
	metas    atomic.Int32
	running  atomic.Int32
	most     atomic.Int32
	refuse   atomic.Bool
	status   atomic.Int32
	// gate, when set, holds each request for a description until closed.
	gate chan struct{}
}

func (f *followedShows) set(show int, videos ...stremio.Video) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.episodes[show] = videos
}

// hold has the requests for descriptions wait until release is called.
func (f *followedShows) hold() (release func()) {
	gate := make(chan struct{})
	f.mu.Lock()
	f.gate = gate
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		f.gate = nil
		f.mu.Unlock()
		close(gate)
	}
}

// episode is the video of a show's episode, out at released.
func episode(show, number int, released time.Time) stremio.Video {
	id := fmt.Sprintf("tt7%03d", show)
	return stremio.Video{ID: fmt.Sprintf("%s:1:%d", id, number), Title: fmt.Sprintf("Episode %d", number), Season: 1,
		Episode: stremio.Number(number), Released: released.UTC().Format(time.RFC3339)}
}

// newFollowedShows serves count series from a followedShows, signed in as
// a member, on a server whose library and handler run on clock.
func newFollowedShows(t *testing.T, count int, clock func() time.Time, setup func(*followedShows)) (shows, *followedShows) {
	t.Helper()
	f := &followedShows{episodes: map[int][]stremio.Video{}}
	if setup != nil {
		setup(f)
	}
	show := func(i int, videos bool) stremio.Meta {
		meta := stremio.Meta{ID: fmt.Sprintf("tt7%03d", i), Type: "series", Name: fmt.Sprintf("Show %d", i), Genres: f.genres}
		if videos {
			f.mu.Lock()
			meta.Videos = slices.Clone(f.episodes[i])
			f.mu.Unlock()
		}
		return meta
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.EscapedPath(); {
		case path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "followed", Name: "Followed", Version: "1", Types: []string{"series"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}},
				Catalogs:  []stremio.Catalog{{Type: "series", ID: "shows", Name: "Shows"}}})
		case strings.HasPrefix(path, "/catalog/series/shows"):
			metas := make([]stremio.Meta, count)
			for i := range metas {
				metas[i] = show(i, false)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": metas})
		case strings.HasPrefix(path, "/meta/series/tt7"):
			f.metas.Add(1)
			running := f.running.Add(1)
			defer f.running.Add(-1)
			for most := f.most.Load(); running > most && !f.most.CompareAndSwap(most, running); most = f.most.Load() {
			}
			f.mu.Lock()
			gate := f.gate
			f.mu.Unlock()
			if gate != nil {
				<-gate
			}
			if f.refuse.Load() {
				w.Header().Set("Retry-After", "120")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			if status := f.status.Load(); status != 0 {
				w.WriteHeader(int(status))
				return
			}
			i, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(path, "/meta/series/tt7"), ".json"))
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": show(i, true)})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	s := newTestServer(t, 10)
	s.library.SetClock(clock)
	s.handler.now = clock
	addon, err := s.addons.Install(t.Context(), addons.Shared(), server.URL+"/manifest.json", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.addons.SetLibraries(t.Context(), addons.Shared(), []addons.LibraryChoice{
		{AddonID: addon.ID, CatalogType: "series", CatalogID: "shows"}}); err != nil {
		t.Fatal(err)
	}
	return listedShows(t, s, count, func(token string) string { return s.viewIDs(t, token)["Shows"] }), f
}

// A clock a test moves forward.
type testClock struct{ offset atomic.Int64 }

func (c *testClock) now() time.Time        { return time.Now().Add(time.Duration(c.offset.Load())) }
func (c *testClock) move(by time.Duration) { c.offset.Add(int64(by)) }

// upgraded leaves s's Next Up as the upgrade from 0.102.0, or the restore
// of an older backup, does (see 0307_next_up_series.sql): no row, the fill
// pending for the next start.
func upgraded(t *testing.T, s testServer) {
	t.Helper()
	for _, statement := range []string{`DELETE FROM next_up_series`, `INSERT INTO next_up_fill VALUES (true) ON CONFLICT DO NOTHING`} {
		if _, err := s.pool.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
}

// A release can bring a series back to Next Up, but the combined row
// ranks that episode at the play it follows, even across a page boundary.
func TestCombinedWatchingUsesPlayNotRelease(t *testing.T) {
	t.Parallel()
	clock := &testClock{}
	now := clock.now().UTC().Truncate(time.Second)
	day := 24 * time.Hour
	x, _ := newFollowedShows(t, 4, clock.now, func(f *followedShows) {
		for i := range 4 {
			f.episodes[i] = []stremio.Video{episode(i, 1, now.Add(-30*day)), episode(i, 2, now.Add(-20*day))}
		}
		f.episodes[0][1] = episode(0, 2, now.Add(-time.Hour))
	})
	x.played(t, "Show 0", "S1E1", now.Add(-4*day))
	x.started(t, "Show 1", "S1E1", now.Add(-3*day))
	x.played(t, "Show 2", "S1E1", now.Add(-2*day))
	x.started(t, "Show 3", "S1E1", now.Add(-day))
	if got, _ := x.list(t, "/Shows/NextUp?limit=1"); !slices.Equal(got, []string{"Show 0 S1E2"}) {
		t.Fatalf("standalone Next Up: %v", got)
	}
	if _, err := x.store.UpdateUser(t.Context(), x.member.ID, accounts.UserChanges{WatchingApps: new("combined")}, nil); err != nil {
		t.Fatal(err)
	}
	const resume = "/UserItems/Resume"
	want := []string{"Show 3 S1E1", "Show 2 S1E2", "Show 1 S1E1", "Show 0 S1E2"}
	if got, total := x.list(t, resume); total != len(want) || !slices.Equal(got, want) {
		t.Errorf("combined: %v total %d", got, total)
	}
	for i := range want {
		path := resume + "?enableTotalRecordCount=false&limit=1&startIndex=" + strconv.Itoa(i)
		if got, total := x.list(t, path); total != 1 || !slices.Equal(got, want[i:i+1]) {
			t.Errorf("%s: %v total %d", path, got, total)
		}
	}
	var page QueryResult
	if status := x.get(t, resume+"?nextUpDateCutoff="+now.Add(-2*time.Hour).Format(time.RFC3339), x.token, &page); status != http.StatusOK || len(page.Items) != 3 {
		t.Fatalf("recent release: %d %v", status, itemIDs(page.Items))
	}
	if date := page.Items[2].UserData.LastPlayedDate; date == nil || !time.Time(*date).Equal(now.Add(-4*day)) {
		t.Errorf("recent release used the wrong date: %v", date)
	}
}

// A series watched to its last episode out comes back to Next Up once a
// new episode is out, placed at its release, while that release is within
// the 60 days after it, or after the app's nextUpDateCutoff when it sends
// one. Next Up asks the addon nothing to tell it. Episodes released the
// same day by a date alone came out together: a series started on that
// day is under way, and shows however old its plays.
func TestASeriesWatchedToItsEndComesBackWithANewEpisode(t *testing.T) {
	t.Parallel()
	clock := &testClock{}
	start := clock.now()
	released := start.Add(-100 * 24 * time.Hour).UTC().Truncate(24 * time.Hour)
	x, f := newFollowedShows(t, 3, clock.now, func(f *followedShows) {
		f.episodes[0] = []stremio.Video{episode(0, 1, start.Add(-20*24*time.Hour)), episode(0, 2, start.Add(-10*24*time.Hour)),
			episode(0, 3, start.Add(2*24*time.Hour))}
		// Show 1 is under way: its next episode came out long ago.
		f.episodes[1] = []stremio.Video{episode(1, 1, start.Add(-400*24*time.Hour)), episode(1, 2, start.Add(-399*24*time.Hour))}
		// Show 2's season came out whole, by its date alone.
		for n := range 4 {
			video := episode(2, n+1, released)
			video.Released = released.Format(time.DateOnly)
			f.episodes[2] = append(f.episodes[2], video)
		}
	})
	x.played(t, "Show 0", "S1E1", start.Add(-2*time.Hour))
	x.played(t, "Show 0", "S1E2", start.Add(-time.Hour))
	x.played(t, "Show 1", "S1E1", start.Add(-3*time.Hour))
	x.played(t, "Show 2", "S1E1", released.Add(20*time.Hour))
	x.played(t, "Show 2", "S1E2", released.Add(21*time.Hour))
	check := func(path string, want ...string) {
		t.Helper()
		if got, _ := x.list(t, path); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	check("/Shows/NextUp", "Show 1 S1E2", "Show 2 S1E3")
	asked := f.metas.Load()

	// Episode 3 is out: Show 0 comes back, first, placed at its release.
	clock.move(3 * 24 * time.Hour)
	check("/Shows/NextUp", "Show 0 S1E3", "Show 1 S1E2", "Show 2 S1E3")
	out := start.Add(2 * 24 * time.Hour)
	check("/Shows/NextUp?nextUpDateCutoff="+out.Add(-time.Hour).UTC().Format(time.RFC3339), "Show 0 S1E3")
	check("/Shows/NextUp?nextUpDateCutoff=" + out.Add(time.Hour).UTC().Format(time.RFC3339))

	// 61 days after its release, it is off again, unless the app's date
	// is earlier.
	clock.move(60 * 24 * time.Hour)
	check("/Shows/NextUp", "Show 1 S1E2", "Show 2 S1E3")
	check("/Shows/NextUp?nextUpDateCutoff="+start.Add(-30*24*time.Hour).UTC().Format(time.RFC3339), "Show 0 S1E3", "Show 1 S1E2")
	if n := f.metas.Load(); n != asked {
		t.Errorf("Next Up asked the addon for %d descriptions", n-asked)
	}

	// Playing it takes it off.
	x.played(t, "Show 0", "S1E3", clock.now())
	check("/Shows/NextUp", "Show 1 S1E2", "Show 2 S1E3")
}

// The refresh reads again the episodes of the series watched whose rows
// are due, the descriptions kept being old: a new episode the addon lists
// brings a series watched to its end back. Its requests go 4 at a time to
// the addon's server; once the server refuses one for its rate, it sends
// none until the pause ends, and tries those rows again later.
func TestTheRefreshReadsNewEpisodesInItsLane(t *testing.T) {
	t.Parallel()
	const count = 10
	clock := &testClock{}
	start := clock.now()
	x, f := newFollowedShows(t, count, clock.now, func(f *followedShows) {
		for i := range count {
			f.episodes[i] = []stremio.Video{episode(i, 1, start.Add(-30*24*time.Hour)), episode(i, 2, start.Add(-24*time.Hour))}
		}
	})
	for i := range count {
		x.played(t, fmt.Sprintf("Show %d", i), "S1E1", start.Add(-2*time.Hour))
		x.played(t, fmt.Sprintf("Show %d", i), "S1E2", start.Add(-time.Hour+time.Duration(i)*time.Minute))
	}
	if got, _ := x.list(t, "/Shows/NextUp"); len(got) != 0 {
		t.Fatalf("Next Up of series watched to their end: %q", got)
	}
	x.refreshNextUp(t)
	for i := range count {
		f.set(i, episode(i, 1, start.Add(-30*24*time.Hour)), episode(i, 2, start.Add(-24*time.Hour)), episode(i, 3, start.Add(13*time.Hour)))
	}
	// The read knows nothing of episode 3 before the refresh.
	clock.move(14 * time.Hour)
	asked := f.metas.Load()
	if got, _ := x.list(t, "/Shows/NextUp"); len(got) != 0 || f.metas.Load() != asked {
		t.Fatalf("Next Up before the refresh: %q, %d descriptions asked", got, f.metas.Load()-asked)
	}

	release := f.hold()
	done := make(chan error, 1)
	x.testServer.library.UseUsers(x.store.User)
	go func() {
		_, err := x.testServer.library.UpdateNextUp(t.Context())
		done <- err
	}()
	for deadline := time.Now().Add(10 * time.Second); f.running.Load() < 4 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if most := f.most.Load(); most != 4 {
		t.Errorf("%d descriptions asked at once, want 4", most)
	}
	if n := f.metas.Load() - asked; n != count {
		t.Errorf("%d descriptions asked for %d series", n, count)
	}
	var want []string
	for i := count - 1; i >= 0; i-- {
		want = append(want, fmt.Sprintf("Show %d S1E3", i))
	}
	asked = f.metas.Load()
	if got, _ := x.list(t, "/Shows/NextUp"); !slices.Equal(got, want) || f.metas.Load() != asked {
		t.Errorf("Next Up after the refresh: %q, %d descriptions asked; want %q", got, f.metas.Load()-asked, want)
	}

	// The server refuses: the refresh sends nothing more to it, and tries
	// again once the pause ended.
	for i := range count {
		x.played(t, fmt.Sprintf("Show %d", i), "S1E3", clock.now())
	}
	x.refreshNextUp(t)
	for i := range count {
		f.set(i, episode(i, 1, start.Add(-30*24*time.Hour)), episode(i, 2, start.Add(-24*time.Hour)), episode(i, 3, start.Add(13*time.Hour)),
			episode(i, 4, start.Add(20*time.Hour)))
	}
	clock.move(13 * time.Hour)
	f.refuse.Store(true)
	asked = f.metas.Load()
	x.refreshNextUp(t)
	if n := f.metas.Load() - asked; n == 0 || n > 4 {
		t.Errorf("%d descriptions asked of a server that refuses, want 1 to 4", n)
	}
	asked = f.metas.Load()
	x.refreshNextUp(t)
	if n := f.metas.Load() - asked; n != 0 {
		t.Errorf("%d descriptions asked during the pause", n)
	}
	f.refuse.Store(false)
	clock.move(11 * time.Minute)
	x.refreshNextUp(t)
	if n := f.metas.Load() - asked; n != count {
		t.Errorf("%d descriptions asked after the pause, want %d", n, count)
	}
	want = want[:0]
	for i := count - 1; i >= 0; i-- {
		want = append(want, fmt.Sprintf("Show %d S1E4", i))
	}
	if got, _ := x.list(t, "/Shows/NextUp"); !slices.Equal(got, want) {
		t.Errorf("Next Up after the pause: %q, want %q", got, want)
	}
}

// A temporary outage must not postpone a new episode for the full
// refresh interval, even for a favorite with no description yet.
func TestNextUpRetriesAfterAnAddonOutage(t *testing.T) {
	t.Parallel()
	clock := &testClock{}
	start := clock.now()
	first := episode(0, 1, start.Add(-24*time.Hour))
	x, f := newFollowedShows(t, 2, clock.now, func(f *followedShows) {
		f.set(0, first)
		f.set(1, episode(1, 1, start.Add(36*time.Hour)))
	})
	x.played(t, "Show 0", "S1E1", start.Add(-time.Hour))
	x.refreshNextUp(t)
	f.set(0, first, episode(0, 2, start.Add(3*time.Hour)))
	clock.move(13 * time.Hour)
	if _, err := x.handler.Options.UserData.Change(t.Context(), x.member.ID, []userdata.Item{{ID: mustID(t, x.series["Show 1"])}},
		func(d *userdata.Data) { d.Favorite = true }); err != nil {
		t.Fatal(err)
	}
	f.status.Store(http.StatusServiceUnavailable)
	asked := f.metas.Load()
	x.refreshNextUp(t)
	if n := f.metas.Load() - asked; n != 2 {
		t.Fatalf("outage: %d requests, want one per series", n)
	}
	f.status.Store(0)
	clock.move(9 * time.Minute)
	x.refreshNextUp(t)
	if f.metas.Load() != asked+2 {
		t.Fatal("retried the unavailable addon too soon")
	}
	clock.move(2 * time.Minute)
	x.refreshNextUp(t)
	if n := f.metas.Load() - asked; n != 4 {
		t.Fatalf("after recovery: %d requests, want one retry per series", n)
	}
	if got, _ := x.list(t, "/Shows/NextUp"); !slices.Equal(got, []string{"Show 0 S1E2"}) {
		t.Errorf("after recovery: Next Up %q, want the new episode", got)
	}
	if got, _ := x.list(t, "/Shows/Upcoming"); !slices.Contains(got, "Show 1 S1E1") {
		t.Errorf("after recovery: Upcoming %q, want the new favorite", got)
	}
}

// A definitive "not found" answer must not turn a routine check into
// another request every ten minutes.
func TestNextUpDoesNotRetryNotFoundEarly(t *testing.T) {
	t.Parallel()
	clock := &testClock{}
	start := clock.now()
	x, f := newFollowedShows(t, 1, clock.now, func(f *followedShows) {
		f.set(0, episode(0, 1, start.Add(-24*time.Hour)))
	})
	x.played(t, "Show 0", "S1E1", start.Add(-time.Hour))
	x.refreshNextUp(t)
	f.status.Store(http.StatusNotFound)
	asked := f.metas.Load()
	clock.move(13 * time.Hour)
	x.refreshNextUp(t)
	if f.metas.Load() != asked+1 {
		t.Fatal("expected a routine check")
	}
	clock.move(11 * time.Minute)
	x.refreshNextUp(t)
	if f.metas.Load() != asked+1 {
		t.Fatal("retried a missing title as though the server were down")
	}
}

// The rows of the histories recorded before Polyfin kept Next Up, made at
// start after the upgrade, stale and never worked out, are worked out: the
// latest 64 by a read, the others by the refresh, Upcoming's too.
func TestNextUpOfHistoriesRecordedBeforeTheRowsWereKept(t *testing.T) {
	t.Parallel()
	const count = 70
	clock := &testClock{}
	start := clock.now()
	x, _ := newFollowedShows(t, count, clock.now, func(f *followedShows) {
		for i := range count {
			f.episodes[i] = []stremio.Video{episode(i, 1, start.Add(-30*24*time.Hour)), episode(i, 2, start.Add(-29*24*time.Hour)),
				episode(i, 3, start.Add(48*time.Hour+time.Duration(i)*time.Minute))}
		}
	})
	for i := range count {
		x.played(t, fmt.Sprintf("Show %d", i), "S1E1", start.Add(-100*time.Hour+time.Duration(i)*time.Minute))
	}
	upgraded(t, x.testServer)
	if made, err := x.testServer.library.FillNextUp(t.Context()); err != nil || made != count {
		t.Fatalf("%d rows made: %v", made, err)
	}
	var next, upcoming []string
	for i := count - 1; i >= 0; i-- {
		next = append(next, fmt.Sprintf("Show %d S1E2", i))
	}
	for i := range count {
		upcoming = append(upcoming, fmt.Sprintf("Show %d S1E3", i))
	}
	if got, total := x.list(t, "/Shows/NextUp"); !slices.Equal(got, next[:64]) || total != 64 {
		t.Errorf("Next Up before the refresh: %q, total %d", got, total)
	}
	x.refreshNextUp(t)
	if got, total := x.list(t, "/Shows/NextUp"); !slices.Equal(got, next) || total != count {
		t.Errorf("Next Up: %q, total %d", got, total)
	}
	if got, _ := x.list(t, "/Shows/Upcoming"); !slices.Equal(got, upcoming) {
		t.Errorf("Upcoming: %q\nwant %q", got, upcoming)
	}
}

// The rows missing at the first start after the upgrade from 0.102.0 are
// made from each user's data: one for each series played, dated with its
// latest play, or only started, and one for each series marked favorite;
// none for a series whose episode is only rated. Next Up then answers as
// before the upgrade, disableFirstEpisode keeping a series whose furthest
// episode was played without a date. A start stopped before the fill
// committed leaves it to the next; once done, later starts read nothing.
func TestTheRowsMissingAreMadeAtStart(t *testing.T) {
	t.Parallel()
	clock := &testClock{}
	start := clock.now()
	x, _ := newFollowedShows(t, 5, clock.now, func(f *followedShows) {
		for i := range 5 {
			f.episodes[i] = []stremio.Video{episode(i, 1, start.Add(-30*24*time.Hour)), episode(i, 2, start.Add(-29*24*time.Hour)),
				episode(i, 3, start.Add(-28*24*time.Hour))}
		}
	})
	ctx := t.Context()
	played := start.Add(-2 * time.Hour).UTC().Truncate(time.Second)
	x.played(t, "Show 0", "S1E1", played)
	x.started(t, "Show 1", "S1E1", start.Add(-time.Hour))
	if _, err := x.handler.Options.UserData.Change(ctx, x.member.ID, []userdata.Item{{ID: mustID(t, x.series["Show 2"])}},
		func(d *userdata.Data) { d.Favorite = true }); err != nil {
		t.Fatal(err)
	}
	x.set(t, "Show 3", "S1E1", func(d *userdata.Data) { d.Rating = new(8.0) })
	// Imported: the furthest episode played has no date.
	x.played(t, "Show 4", "S1E1", start.Add(-3*time.Hour))
	x.set(t, "Show 4", "S1E2", func(d *userdata.Data) { d.Played, d.PlayCount = true, 1 })

	upgraded(t, x.testServer)
	// A start that fails midway makes nothing, and leaves the fill pending.
	for _, statement := range []string{
		`CREATE FUNCTION next_up_fill_fails() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'stopped'; END $$`,
		`CREATE TRIGGER next_up_fill_fails BEFORE INSERT ON next_up_series FOR EACH ROW EXECUTE FUNCTION next_up_fill_fails()`,
	} {
		if _, err := x.pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if made, err := x.testServer.library.FillNextUp(ctx); err == nil {
		t.Fatalf("%d rows made through the failure", made)
	}
	var pending, rows int
	if err := x.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM next_up_fill), (SELECT count(*) FROM next_up_series)`).
		Scan(&pending, &rows); err != nil || pending != 1 || rows != 0 {
		t.Fatalf("after a failed start: %d pending, %d rows, %v", pending, rows, err)
	}
	if _, err := x.pool.Exec(ctx, `DROP TRIGGER next_up_fill_fails ON next_up_series`); err != nil {
		t.Fatal(err)
	}
	if made, err := x.testServer.library.FillNextUp(ctx); err != nil || made != 4 {
		t.Fatalf("%d rows made: %v", made, err)
	}
	type kept struct {
		Series  accounts.ID
		Watched *time.Time
		Played  bool
		Stale   bool
	}
	listed, _ := x.pool.Query(ctx, `SELECT series_id, watched_at, played, stale AND check_at IS NULL FROM next_up_series
		WHERE user_id = $1`, x.member.ID)
	got, err := pgx.CollectRows(listed, pgx.RowToStructByPos[kept])
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]kept{}
	for name, id := range x.series {
		for _, row := range got {
			if row.Series == mustID(t, id) {
				byName[name] = row
			}
		}
	}
	if _, rated := byName["Show 3"]; len(got) != 4 || len(byName) != 4 || rated {
		t.Fatalf("rows: %+v", byName)
	}
	if r := byName["Show 0"]; !r.Played || !r.Stale || r.Watched == nil || !r.Watched.Equal(played) {
		t.Errorf("Show 0: %+v", r)
	}
	if r := byName["Show 1"]; r.Played || r.Watched == nil {
		t.Errorf("Show 1, started: %+v", r)
	}
	if r := byName["Show 2"]; r.Played || r.Watched != nil {
		t.Errorf("Show 2, a favorite: %+v", r)
	}
	if got, _ := x.list(t, "/Shows/NextUp"); !slices.Equal(got, []string{"Show 0 S1E2", "Show 1 S1E1", "Show 4 S1E3"}) {
		t.Errorf("Next Up: %q", got)
	}
	if got, _ := x.list(t, "/Shows/NextUp?disableFirstEpisode=true"); !slices.Equal(got, []string{"Show 0 S1E2", "Show 4 S1E3"}) {
		t.Errorf("Next Up without first episodes: %q", got)
	}
	// A later start reads nothing: a row missing stays so.
	if _, err := x.pool.Exec(ctx, `DELETE FROM next_up_series WHERE series_id = $1`, mustID(t, x.series["Show 1"])); err != nil {
		t.Fatal(err)
	}
	if made, err := x.testServer.library.FillNextUp(ctx); err != nil || made != 0 {
		t.Errorf("%d rows made at a later start: %v", made, err)
	}
	if err := x.pool.QueryRow(ctx, `SELECT count(*) FROM next_up_series`).Scan(&rows); err != nil || rows != 3 {
		t.Errorf("%d rows after a later start: %v", rows, err)
	}
}

// The favorites of a library of other videos shown as movies and shows
// get their rows at start too, a title recorded as a movie, as before its
// videos were known, included, as a change of the favorite would make
// them; a favorite movie gets none.
func TestTheRowsOfFavoriteTitlesShownAsSeriesAreMadeAtStart(t *testing.T) {
	t.Parallel()
	p := newVaultLibrary(t, addons.ShowAsMoviesAndShows)
	ctx := t.Context()
	titles := p.titles(t)
	show, loose := titles["Ridge Show"], titles["Loose Files"]
	if show.Type != "Series" || loose.Type != "Series" {
		t.Fatalf("the titles: %+v", titles)
	}
	for _, id := range []string{show.Id, loose.Id} {
		p.mark(t, http.MethodPost, "/UserFavoriteItems/"+id)
	}
	movie := accounts.ID{0xfa, 0x01}
	if _, err := p.pool.Exec(ctx, `UPDATE items SET kind = 'movie' WHERE id = $1`, mustID(t, show.Id)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.pool.Exec(ctx, `INSERT INTO items (id, key, kind, data) VALUES ($1, 'test:movie', 'movie', '{"meta": {"id": "tt9", "type": "movie"}}')`,
		movie); err != nil {
		t.Fatal(err)
	}
	if _, err := p.pool.Exec(ctx, `INSERT INTO user_data (user_id, item_id, favorite) VALUES ($1, $2, true)`, mustID(t, p.user), movie); err != nil {
		t.Fatal(err)
	}
	upgraded(t, p.testServer)
	if _, err := p.testServer.library.FillNextUp(ctx); err != nil {
		t.Fatal(err)
	}
	rows, _ := p.pool.Query(ctx, `SELECT series_id FROM next_up_series WHERE user_id = $1`, mustID(t, p.user))
	got, err := pgx.CollectRows(rows, pgx.RowTo[accounts.ID])
	if err != nil || !slices.Contains(got, mustID(t, show.Id)) || !slices.Contains(got, mustID(t, loose.Id)) || slices.Contains(got, movie) {
		t.Errorf("the rows made: %v %v, want the show's (%s) and the files' (%s), not the movie's", got, err, show.Id, loose.Id)
	}
}

// A change of the addons that describe series works the rows out again:
// turned off, the addon no longer lists the series, which leaves Next Up.
// A change that describes nothing otherwise, as a new name, or an addon
// of streams only installed, leaves the rows as they were.
func TestAnAddonChangeWorksTheRowsOutAgain(t *testing.T) {
	t.Parallel()
	clock := &testClock{}
	start := clock.now()
	x, _ := newFollowedShows(t, 1, clock.now, func(f *followedShows) {
		f.episodes[0] = []stremio.Video{episode(0, 1, start.Add(-30*24*time.Hour)), episode(0, 2, start.Add(-29*24*time.Hour))}
	})
	ctx := t.Context()
	x.played(t, "Show 0", "S1E1", start.Add(-time.Hour))
	x.refreshNextUp(t)
	row := func() (changes int64, listed bool) {
		t.Helper()
		if err := x.pool.QueryRow(ctx, `SELECT changes, listed FROM next_up_series WHERE user_id = $1`, x.member.ID).
			Scan(&changes, &listed); err != nil {
			t.Fatal(err)
		}
		return changes, listed
	}
	before, listed := row()
	if !listed {
		t.Fatal("the series was not listed")
	}
	installed, err := x.addons.Addons(ctx, addons.Shared())
	if err != nil || len(installed) != 1 {
		t.Fatalf("the addons: %+v %v", installed, err)
	}
	addon := installed[0].ID
	if _, err := x.addons.SetName(ctx, addons.Shared(), addon, "Other name"); err != nil {
		t.Fatal(err)
	}
	x.refreshNextUp(t)
	if changes, _ := row(); changes != before {
		t.Errorf("a new name marked the row %d times", changes-before)
	}
	streams := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/manifest.json" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "streams", Name: "Streams", Version: "1", Types: []string{"series"},
			Resources: []stremio.Resource{{Name: "stream", Types: []string{"series"}, IDPrefixes: []string{"tt"}}}})
	}))
	t.Cleanup(streams.Close)
	if _, err := x.addons.Install(ctx, addons.Shared(), streams.URL+"/manifest.json", false); err != nil {
		t.Fatal(err)
	}
	x.refreshNextUp(t)
	if changes, _ := row(); changes != before {
		t.Errorf("an addon of streams marked the row %d times", changes-before)
	}
	if _, err := x.addons.SetEnabled(ctx, addons.Shared(), addon, false); err != nil {
		t.Fatal(err)
	}
	x.refreshNextUp(t)
	if changes, listed := row(); changes == before || listed {
		t.Errorf("the row once the addon is off: %d changes, listed %v", changes-before, listed)
	}
	if got, _ := x.list(t, "/Shows/NextUp"); len(got) != 0 {
		t.Errorf("Next Up once the addon is off: %q", got)
	}
}

// Next Up honors disableFirstEpisode, leaving out the series with nothing
// played, and the item options of its items: images, their types and how
// many of each, and the user's data.
func TestNextUpHonorsTheAppsOptions(t *testing.T) {
	t.Parallel()
	clock := &testClock{}
	start := clock.now()
	x, _ := newFollowedShows(t, 2, clock.now, func(f *followedShows) {
		for i := range 2 {
			f.episodes[i] = []stremio.Video{episode(i, 1, start.Add(-30*24*time.Hour)), episode(i, 2, start.Add(-29*24*time.Hour))}
			f.episodes[i][0].Thumbnail = fmt.Sprintf("https://images.invalid/%d-1.jpg", i)
			f.episodes[i][1].Thumbnail = fmt.Sprintf("https://images.invalid/%d-2.jpg", i)
		}
	})
	x.played(t, "Show 0", "S1E1", start.Add(-2*time.Hour))
	x.started(t, "Show 1", "S1E1", start.Add(-time.Hour))
	if got, _ := x.list(t, "/Shows/NextUp"); !slices.Equal(got, []string{"Show 0 S1E2", "Show 1 S1E1"}) {
		t.Errorf("Next Up: %q", got)
	}
	if got, _ := x.list(t, "/Shows/NextUp?disableFirstEpisode=true"); !slices.Equal(got, []string{"Show 0 S1E2"}) {
		t.Errorf("Next Up without first episodes: %q", got)
	}
	read := func(query string) map[string]any {
		t.Helper()
		var page struct{ Items []map[string]any }
		if status := x.get(t, "/Shows/NextUp?limit=1&"+query, x.token, &page); status != http.StatusOK || len(page.Items) != 1 {
			t.Fatalf("%s: %d, %d items", query, status, len(page.Items))
		}
		return page.Items[0]
	}
	tags := func(item map[string]any) []string {
		var types []string
		for imageType := range item["ImageTags"].(map[string]any) {
			types = append(types, imageType)
		}
		slices.Sort(types)
		return types
	}
	if got := tags(read("")); !slices.Contains(got, "Primary") {
		t.Errorf("image tags: %q", got)
	}
	if item := read("enableImages=false"); len(tags(item)) != 0 || item["SeriesPrimaryImageTag"] != nil {
		t.Errorf("without images: %v", item)
	}
	if got := tags(read("enableImageTypes=Backdrop&enableImageTypes=Thumb")); slices.Contains(got, "Primary") {
		t.Errorf("image tags of backdrops and thumbs: %q", got)
	}
	if item := read("imageTypeLimit=0"); len(tags(item)) != 0 {
		t.Errorf("image tags without any of a type: %q", tags(item))
	}
	if item := read(""); item["UserData"] == nil {
		t.Error("no user data")
	}
	if item := read("enableUserData=false"); item["UserData"] != nil {
		t.Errorf("user data without enableUserData: %v", item["UserData"])
	}
}

// Next Up and Upcoming describe their episodes under the user's parental
// control and blocked genres as they answer: a series blocked shows no
// episode, and shows again once unblocked, its row unchanged.
func TestNextUpFollowsTheUsersLimitsAsItAnswers(t *testing.T) {
	t.Parallel()
	clock := &testClock{}
	start := clock.now()
	x, _ := newFollowedShows(t, 1, clock.now, func(f *followedShows) {
		f.genres = []string{"Horror"}
		f.episodes[0] = []stremio.Video{episode(0, 1, start.Add(-30*24*time.Hour)), episode(0, 2, start.Add(-29*24*time.Hour)),
			episode(0, 3, start.Add(48*time.Hour))}
	})
	x.played(t, "Show 0", "S1E1", start.Add(-time.Hour))
	block := func(genres []string) {
		t.Helper()
		if _, err := x.store.UpdateUser(t.Context(), x.member.ID, accounts.UserChanges{BlockedGenres: &genres}, nil); err != nil {
			t.Fatal(err)
		}
	}
	block([]string{"Horror"})
	if got, total := x.list(t, "/Shows/NextUp"); len(got) != 0 || total != 0 {
		t.Errorf("Next Up of a blocked series: %q, total %d", got, total)
	}
	if got, _ := x.list(t, "/Shows/Upcoming"); len(got) != 0 {
		t.Errorf("Upcoming of a blocked series: %q", got)
	}
	block([]string{})
	if got, _ := x.list(t, "/Shows/NextUp"); !slices.Equal(got, []string{"Show 0 S1E2"}) {
		t.Errorf("Next Up once unblocked: %q", got)
	}
	if got, _ := x.list(t, "/Shows/Upcoming"); !slices.Equal(got, []string{"Show 0 S1E3"}) {
		t.Errorf("Upcoming once unblocked: %q", got)
	}
}
