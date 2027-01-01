package library

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/userdata"
)

// RefreshNextUp starts another round immediately while UpdateNextUp
// reports progress. An unreadable account must not keep it spinning.
func TestNextUpWaitsWhenAnAccountCannotBeRead(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.exec([]any{`INSERT INTO next_up_series (user_id, series_id, watched_at)
		VALUES ($1, gen_random_uuid(), now()), ($2, gen_random_uuid(), NULL)`, e.member.ID, e.admin.ID})
	unavailable := errors.New("account read failed")
	e.service.UseUsers(func(ctx context.Context, id accounts.ID) (accounts.User, error) {
		if id == e.member.ID {
			return accounts.User{}, unavailable
		}
		return e.users.User(ctx, id)
	})
	if n, err := e.service.UpdateNextUp(ctx); n != 1 || !errors.Is(err, unavailable) {
		t.Fatalf("mixed batch: %d rows, %v", n, err)
	}
	if n, err := e.service.UpdateNextUp(ctx); n != 0 || !errors.Is(err, unavailable) {
		t.Fatalf("unreadable account: %d rows, %v", n, err)
	}
	e.service.UseUsers(e.users.User)
	if n, err := e.service.UpdateNextUp(ctx); n != 1 || err != nil {
		t.Fatalf("account available again: %d rows, %v", n, err)
	}
}

// Routine checks wait for the modified series, even when only one
// change remains. A deferred retry must not block a routine check.
func TestNextUpPicksPendingChangesBeforeRoutineChecks(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.service.UseUsers(e.users.User)
	e.exec([]any{`INSERT INTO next_up_series (user_id, series_id, watched_at)
			SELECT $1, gen_random_uuid(), now() - i * interval '1 minute' FROM generate_series(1, $2::int) i`, e.member.ID, nextUpBatch + 1},
		[]any{`INSERT INTO next_up_series (user_id, series_id, stale, check_at) VALUES
			($1, gen_random_uuid(), false, now() - interval '1 day'),
			($1, gen_random_uuid(), true, now() + interval '1 day')`, e.member.ID})
	for i, want := range []int{nextUpBatch, 1, 1, 0} {
		if n, err := e.service.UpdateNextUp(t.Context()); err != nil || n != want {
			t.Fatalf("round %d: %d rows, %v, want %d", i, n, err, want)
		}
		if i < 2 && e.count("SELECT count(*) FROM next_up_series WHERE NOT stale") != 1 {
			t.Fatalf("routine check ran in round %d", i)
		}
	}
	if e.count("SELECT count(*) FROM next_up_series WHERE stale AND check_at > now()") != 1 {
		t.Fatal("retried a series before it was due")
	}
}

// A row worked out from a series' episodes and the user's data of them:
// the next episode, specials left out, whatever its resume point; the one
// coming once out; when the series came back; its latest release; the
// rewatch's next episode; and the episodes aired from the day before on.
func TestNextUpOfASeries(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	day := func(d int) *time.Time { return new(now.AddDate(0, 0, d)) }
	id := func(n int) accounts.ID { return accounts.ID{byte(n)} }
	outline := func(n, season int, out *time.Time) EpisodeOutline {
		return EpisodeOutline{ID: id(n), Place: Place{Season: season, Episode: n}, Available: out == nil || !out.After(now),
			PremiereDate: out, OutAt: out}
	}
	episodes := []EpisodeOutline{
		outline(1, 0, day(-40)), // a special
		outline(2, 1, day(-30)),
		outline(3, 1, day(-20)),
		outline(4, 1, day(-5)),
		outline(5, 1, day(3)),
		outline(6, 0, day(4)), // a coming special
	}
	played := func(n int, at *time.Time) userdata.Entry {
		return userdata.Entry{Item: id(n), Data: userdata.Data{Played: true, PlayCount: 1, LastPlayed: at}}
	}
	for _, c := range []struct {
		name    string
		entries []userdata.Entry
		check   func(t *testing.T, n NextUpSeries)
	}{
		{"a special played only", []userdata.Entry{played(1, day(-35))}, func(t *testing.T, n NextUpSeries) {
			if n.Next == nil || *n.Next != id(2) || n.NextDate != nil || n.Back != nil || !n.Played || !n.Watched.Equal(*day(-35)) {
				t.Errorf("%+v", n)
			}
		}},
		{"under way", []userdata.Entry{played(2, day(-15))}, func(t *testing.T, n NextUpSeries) {
			if n.Next == nil || *n.Next != id(3) || !n.NextDate.Equal(*day(-15)) || n.Back != nil || n.Coming != nil {
				t.Errorf("%+v", n)
			}
		}},
		{"a new episode out since", []userdata.Entry{played(2, day(-25)), played(3, day(-10))}, func(t *testing.T, n NextUpSeries) {
			if n.Next == nil || *n.Next != id(4) || n.Back == nil || !n.Back.Equal(*day(-5)) {
				t.Errorf("%+v", n)
			}
		}},
		{"watched to the end", []userdata.Entry{played(2, day(-25)), played(3, day(-10)), played(4, day(-1))}, func(t *testing.T, n NextUpSeries) {
			if n.Next != nil || n.Coming == nil || *n.Coming != id(5) || !n.ComingAt.Equal(*day(3)) || !n.Released.Equal(*day(-5)) {
				t.Errorf("%+v", n)
			}
			// Once out, it comes next, back as of its release.
			later := n.asOf(now.AddDate(0, 0, 4))
			if later.Next == nil || *later.Next != id(5) || !later.Back.Equal(*day(3)) || !later.ReleasedSince(*day(2)) || later.Coming != nil {
				t.Errorf("as of its release: %+v", later)
			}
			if early := n.asOf(now.AddDate(0, 0, 2)); early.Next != nil || early.ReleasedSince(*day(-4)) {
				t.Errorf("before its release: %+v", early)
			}
		}},
		{"a rewatch", []userdata.Entry{played(2, day(-25)), played(3, day(-20)), played(4, day(-10)), played(2, day(-1))},
			func(t *testing.T, n NextUpSeries) {
				if n.Rewatch == nil || *n.Rewatch != id(3) || !n.RewatchDate.Equal(*day(-1)) {
					t.Errorf("%+v", n)
				}
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			// The last entry of an episode wins, as its row would.
			data := map[accounts.ID]userdata.Entry{}
			for _, e := range c.entries {
				data[e.Item] = e
			}
			var entries []userdata.Entry
			for _, e := range data {
				entries = append(entries, e)
			}
			n := nextUpOf(id(9), episodes, entries, now)
			c.check(t, n)
			// The coming episodes, specials included, from the day before.
			if len(n.Upcoming) != 2 || n.Upcoming[0].ID != id(5) || n.Upcoming[1].ID != id(6) {
				t.Errorf("upcoming: %+v", n.Upcoming)
			}
		})
	}
}

// A row marked again while it is worked out, as when an episode is played
// meanwhile, stays stale without a check date: the next read works it out
// again and offers the episode after the one just played, rather than the
// refresh waiting for its check date.
func TestARowMarkedWhileWorkedOutIsWorkedOutAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.service.userData = userdata.New(e.service.db)
	show := stremio.Meta{ID: "tt200", Type: "series", Name: "Show", Videos: []stremio.Video{
		{ID: "tt200:1:1", Title: "One", Season: 1, Episode: 1, Released: "2020-01-01T00:00:00Z"},
		{ID: "tt200:1:2", Title: "Two", Season: 1, Episode: 2, Released: "2020-01-08T00:00:00Z"},
		{ID: "tt200:1:3", Title: "Three", Season: 1, Episode: 3, Released: "2020-01-15T00:00:00Z"},
	}}
	preview := show
	preview.Videos = nil
	e.install(addons.Shared(), &fakeAddon{
		manifest: stremio.Manifest{ID: "a", Name: "A", Version: "1", Types: []string{"series"},
			Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta", Types: []string{"series"}, IDPrefixes: []string{"tt"}}},
			Catalogs:  []stremio.Catalog{{Type: "series", ID: "top", Name: "Top"}}},
		catalogs: map[string][]stremio.Meta{"series/top": {preview}},
		metas:    map[string]stremio.Meta{"series/tt200": show},
	})
	page, err := e.service.Children(ctx, e.member, e.library(e.member, "Top").ID, 0, 10, "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("the series: %+v %v", page, err)
	}
	series := page.Items[0].ID
	episodes, err := e.service.Episodes(ctx, e.member, series, nil)
	if err != nil || len(episodes) != 3 {
		t.Fatalf("the episodes: %+v %v", episodes, err)
	}
	play := func(episode Item) {
		t.Helper()
		if _, err := e.service.userData.Change(ctx, e.member.ID, []userdata.Item{{ID: episode.ID, Series: series}}, func(d *userdata.Data) {
			d.Played, d.LastPlayed = true, new(time.Now())
		}); err != nil {
			t.Fatal(err)
		}
	}
	play(episodes[0])
	rows, err := e.service.nextUpRows(ctx, e.member.ID)
	if err != nil || len(rows) != 1 || !rows[0].stale {
		t.Fatalf("the rows: %+v %v", rows, err)
	}
	// The second episode is played after the rows were read.
	play(episodes[1])
	if err := e.service.workOut(ctx, e.member, rows, false); err != nil {
		t.Fatal(err)
	}
	var stale, unchecked bool
	if err := e.service.db.QueryRow(ctx, `SELECT stale, check_at IS NULL FROM next_up_series WHERE user_id = $1 AND series_id = $2`,
		e.member.ID, series).Scan(&stale, &unchecked); err != nil {
		t.Fatal(err)
	}
	if !stale || !unchecked {
		t.Fatalf("the row marked meanwhile: stale %v, without a check date %v", stale, unchecked)
	}
	states, err := e.service.NextUp(ctx, e.member)
	if err != nil || len(states) != 1 || states[0].Next == nil || *states[0].Next != episodes[2].ID {
		t.Errorf("Next Up: %+v %v, want the third episode", states, err)
	}
}

// The rows worked out together come due apart: up to a tenth of their
// interval sooner, at random.
func TestNextUpRowsComeDueApart(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	seen := map[time.Time]bool{}
	for range 100 {
		at := nextUpCheck(NextUpSeries{}, true, now)
		if at.After(now.Add(nextUpLate)) || at.Before(now.Add(nextUpLate-nextUpLate/10)) {
			t.Fatalf("due at %v, %v after", at, at.Sub(now))
		}
		seen[at] = true
	}
	if len(seen) < 90 {
		t.Errorf("%d dates for 100 rows", len(seen))
	}
}

// The refresh's requests to a server keep to its window for descriptions,
// the requests users made counted in it: once 12 were sent within 5
// seconds, those under way included, the next waits for the oldest to
// leave the window, or for one under way to end.
func TestTheRefreshOfNextUpKeepsToTheServersWindow(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	p := newPacing(func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	})
	waits := make(chan time.Duration, 1)
	fire := make(chan time.Time)
	p.after = func(d time.Duration) (<-chan time.Time, func() bool) {
		waits <- d
		return fire, func() bool { return true }
	}
	ctx := t.Context()
	const host = "addon.example"
	place := func() func() {
		t.Helper()
		release, err := p.lane(ctx, host, laneNextUp, nextUpAtOnce)
		if err != nil {
			t.Fatal(err)
		}
		return release
	}
	waiting := func() chan error {
		done := make(chan error, 1)
		go func() {
			release, err := p.lane(ctx, host, laneNextUp, nextUpAtOnce)
			if err == nil {
				release()
			}
			done <- err
		}()
		select {
		case d := <-waits:
			if d != 5*time.Second {
				t.Errorf("waits %v", d)
			}
		case err := <-done:
			t.Fatalf("went at once: %v", err)
		}
		return done
	}
	// 9 sent, users' and the refresh's, and 3 under way not sent yet.
	for range 9 {
		p.sent(host, paceMetas)
	}
	under := []func(){place(), place(), place()}
	done := waiting()
	under[0]()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// The other two are sent: 12 in the window.
	for _, release := range under[1:] {
		p.sent(host, paceMetas)
		release()
	}
	p.sent(host, paceMetas)
	done = waiting()
	mu.Lock()
	now = now.Add(5 * time.Second)
	mu.Unlock()
	fire <- now
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
