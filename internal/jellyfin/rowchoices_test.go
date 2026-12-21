package jellyfin

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/playback"
)

func TestHomeRowChoicesAreRecentAndPersonal(t *testing.T) {
	t.Parallel()
	now := time.Now()
	h := &Handler{now: func() time.Time { return now }}
	h.visits = newHomeVisits(h.now)
	user, other := accounts.ID{1}, accounts.ID{2}
	titles := []accounts.ID{{1}, {2}, {3}, {4}}
	original := slices.Clone(titles)
	check := func(user accounts.ID, kind homeRowKind, want ...int) {
		t.Helper()
		if got := h.visitRow(user, kind, titles); !slices.Equal(got, want) {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
	check(user, continueRow, 0, 1, 2, 3)
	h.pickedFromRow(user, titles[3])
	h.pickedFromRow(user, titles[3])
	check(user, continueRow, 0, 1, 2, 3)
	now = now.Add(rowVisitLife)
	h.pickedFromRow(user, titles[3])
	check(user, continueRow, 0, 1, 2, 3)
	h.pickedFromRow(user, titles[3])
	check(user, continueRow, 3, 0, 1, 2)
	check(other, continueRow, 0, 1, 2, 3)
	check(user, nextUpRow, 0, 1, 2, 3)
	if !slices.Equal(titles, original) {
		t.Fatalf("changed the visible row: %v", titles)
	}
	titles[3] = accounts.ID{7}
	check(user, continueRow, 3, 0, 1, 2)
	now = now.Add(rowChoiceLife)
	check(user, continueRow, 0, 1, 2, 3)
}

func TestHomeRowPreparesThePlacesActuallyPlayed(t *testing.T) {
	t.Parallel()
	rs := rowsOn(t, false)
	rs.setting(t, func(s *accounts.Settings) { s.PrepareAhead = true })
	var mu sync.Mutex
	var prepared []accounts.ID
	h := rs.handler
	h.listings = newListings(func(_ context.Context, _ accounts.User, id accounts.ID, prepare bool) {
		if prepare {
			mu.Lock()
			prepared = append(prepared, id)
			mu.Unlock()
		}
	})
	// The two available slots must follow the same preference on a small
	// server. The app still sees every title, in its usual order.
	h.listings.perRow = 2
	for visit := range 3 {
		var page QueryResult
		rs.get(t, "/UserItems/Resume", rs.token, &page)
		rs.listedAhead(t)
		if len(page.Items) != rowTitles {
			t.Fatalf("row has %d titles", len(page.Items))
		}
		pick := page.Items[4].Id
		id, _ := accounts.ParseID(pick)
		mu.Lock()
		got := prepared
		prepared = nil
		mu.Unlock()
		if len(got) != homeRowPrepared || slices.Contains(got, id) != (visit == 2) {
			t.Fatalf("visit %d prepared %v, fifth title %v", visit, got, id)
		}
		if visit == 2 {
			break
		}
		for _, path := range []string{"/Sessions/Playing", "/Sessions/Playing/Stopped"} {
			if code, b := rs.call(http.MethodPost, path, app("tv", rs.token), map[string]any{"ItemId": pick, "PositionTicks": ticks(10 * time.Minute), "PlayMethod": "DirectPlay"}); code != http.StatusNoContent {
				t.Fatalf("%s: %d %s", path, code, b)
			}
		}
	}
}

func TestQueuedHomeRowsGiveWayToPlayback(t *testing.T) {
	t.Parallel()
	rs := rowsOn(t, true)
	rs.setting(t, func(s *accounts.Settings) { s.PrepareAhead = true })
	h := rs.handler
	h.startingPlays.Add(1)
	rs.row(t, "/UserItems/Resume")
	rs.listedAhead(t)
	if got := rs.addon.requests(); len(got) != 0 {
		t.Fatalf("while starting: %v", got)
	}
	h.startingPlays.Add(-1)
	rs.row(t, "/Shows/NextUp")
	eventually(t, "two lists in flight", func() bool { return rs.addon.inFlight.Load() == maxListing })
	device := accounts.ID{4}
	h.sessions.Start(device, rs.member.ID, playback.PlayState{Item: accounts.ID{3}, Paused: true})
	rs.addon.answer()
	rs.listedAhead(t)
	if got := rs.addon.requests(); len(got) != maxListing {
		t.Fatalf("queued titles were requested while paused: %v", got)
	}
	h.sessions.Stop(device)
	rs.row(t, "/Shows/NextUp")
	rs.listedAhead(t)
	if got := rs.addon.requests(); len(got) != homeRowTitles {
		t.Fatalf("after stopping: %v", got)
	}
}

func TestHomeRowQueueHoldsOnlyItsBudget(t *testing.T) {
	t.Parallel()
	l := newListings(nil)
	l.running = maxListing
	l.capacity = 2
	for _, id := range []accounts.ID{{1}, {2}, {3}} {
		l.add(t.Context(), accounts.User{}, id, false)
	}
	l.add(t.Context(), accounts.User{}, accounts.ID{2}, true)
	if len(l.queue) != 2 || len(l.waiting) != 2 || !l.queue[1].prepare {
		t.Fatalf("held %d titles, waiting %d", len(l.queue), len(l.waiting))
	}
}
