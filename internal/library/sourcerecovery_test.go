package library

import (
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
)

func TestAvailabilityKeepsTheOtherSourcesDuringFailure(t *testing.T) {
	t.Parallel()
	e := newAskingEnv(t, searchAddon("one", "First", false, "Harbor Lights"))
	second := searchAddon("two", "Second", false, "Harbor Moon")
	e.install(addons.Shared(), second)
	e.addon.mu.Lock()
	e.addon.failing = "search="
	e.addon.mu.Unlock()
	check := func(incomplete bool, calls int, want ...string) {
		t.Helper()
		page, err := e.service.AvailabilityTitles(t.Context(), e.member, "Harbor", accounts.ID{}, 0, 8)
		asked, _, _ := e.addon.counts()
		if err != nil || page.SourcesIncomplete != incomplete || !slices.Equal(names(page.Items), want) || asked != calls || len(second.catalogRequests()) != 1 {
			t.Fatalf("got %v, incomplete %t, %d and %d requests, %v", names(page.Items), page.SourcesIncomplete, asked, len(second.catalogRequests()), err)
		}
	}
	check(true, 1, "Harbor Moon")
	e.addon.mu.Lock()
	e.addon.failing = ""
	e.addon.mu.Unlock()
	check(true, 1, "Harbor Moon")
	// A normal app search still reaches the addon. The catalog can use
	// that successful answer immediately, even before its retry time.
	found, _ := timedSearch(e.env, "Harbor")
	if len(found) != 2 {
		t.Fatalf("ordinary search: %v", found)
	}
	check(false, 2, "Harbor Lights", "Harbor Moon")
}

func TestAvailabilityRespectsTheSearchRetryAfter(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		after    string
		duration time.Duration
	}{{"0", 0}, {"2", 2 * time.Second}, {"60", time.Minute}} {
		t.Run(tc.after, func(t *testing.T) {
			t.Parallel()
			e := newAskingEnv(t, searchAddon("find", "Find", false, "Bay"))
			e.addon.mu.Lock()
			e.addon.refusing, e.addon.retryAfter = true, tc.after
			e.addon.mu.Unlock()
			check := func(want int, incomplete bool, calls int) {
				t.Helper()
				page, err := e.service.AvailabilityTitles(t.Context(), e.member, "Bay", accounts.ID{}, 0, 8)
				asked, _, _ := e.addon.counts()
				if err != nil || page.SourcesIncomplete != incomplete || len(page.Items) != want || asked != calls {
					t.Fatalf("got %d titles, incomplete %t, %d requests, %v", len(page.Items), page.SourcesIncomplete, asked, err)
				}
			}
			check(0, true, 1)
			e.addon.mu.Lock()
			e.addon.refusing = false
			e.addon.mu.Unlock()
			if tc.duration > 0 {
				e.wait(tc.duration - time.Second)
				check(0, true, 1)
				e.wait(time.Second)
			}
			check(1, false, 2)
		})
	}
}

func TestAvailabilityCanRetryAnInterruptedLibrary(t *testing.T) {
	t.Parallel()
	e := newAskingEnv(t, pagedAddon(30, 10))
	e.addon.mu.Lock()
	e.addon.failing = "skip=10"
	e.addon.mu.Unlock()
	id := e.library(e.member, "Top").ID
	check := func(start, count int, incomplete bool) {
		t.Helper()
		page, err := e.service.AvailabilityTitles(t.Context(), e.member, "", id, start, 20)
		if err != nil || len(page.Items) != count || page.SourcesIncomplete != incomplete {
			t.Fatalf("start %d: %d titles, incomplete %t, error %v", start, len(page.Items), page.SourcesIncomplete, err)
		}
	}
	check(0, 10, true)
	check(10, 0, true)
	e.addon.mu.Lock()
	e.addon.failing = ""
	e.addon.mu.Unlock()
	check(0, 10, true)
	e.wait(catalogWaitFirst)
	check(0, 20, false)
}

func TestAvailabilityLeavesLateCatalogUnconfirmed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.service.searchBound = 100 * time.Millisecond
	slow := searchAddon("early", "Slow", false, "Harbor")
	open := held(e, slow)
	id := e.addonID("early")
	check := func(incomplete bool, n int) {
		t.Helper()
		page, err := e.service.AvailabilityTitles(t.Context(), e.member, "Harbor", accounts.ID{}, 0, 8)
		if err != nil || page.SourcesIncomplete != incomplete || len(page.Items) != n {
			t.Fatalf("got %d titles, incomplete %t, %v", len(page.Items), page.SourcesIncomplete, err)
		}
	}
	check(true, 0)
	check(true, 0)
	open()
	eventually(t, "the late answer", func() bool { return !e.service.SearchesLeaveOut(id) })
	check(false, 1)
	if n := len(slow.catalogRequests()); n != 1 {
		t.Errorf("%d requests, want one", n)
	}
}
