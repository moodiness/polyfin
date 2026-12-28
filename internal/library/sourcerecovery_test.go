package library

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
)

// Pause a reader at the cancellation check before joining a shared read.
// The other reader can finish after the cache miss, without a timer.
type delayedPageReader struct {
	context.Context
	once       sync.Once
	beforeJoin func()
}

func (c *delayedPageReader) Err() error {
	c.once.Do(c.beforeJoin)
	return c.Context.Err()
}

func TestSearchRecoverySharesTheAnswerAcrossACacheMiss(t *testing.T) {
	t.Parallel()
	for _, movies := range [][]string{{"Harbor Lights"}, {}} {
		a := searchAddon("one", "First", false, movies...)
		e := newAskingEnv(t, a)
		src := source{addon: installed{addon: e.env.addon(t), shared: true}, catalog: a.manifest.Catalogs[0], search: "Harbor"}
		ctx := context.WithValue(t.Context(), availabilityKey{}, &catalogRetry{})
		e.addon.mu.Lock()
		e.addon.failing = "search="
		e.addon.mu.Unlock()
		if _, err := e.service.readPage(ctx, src, 0); err == nil {
			t.Fatal("expected the first search to fail")
		}
		e.addon.mu.Lock()
		e.addon.failing = ""
		e.addon.mu.Unlock()
		e.wait(catalogWaitFirst)
		ask := func(c context.Context) {
			t.Helper()
			page, err := e.service.readPage(c, src, 0)
			if err != nil || len(page) != len(movies) || len(page) > 0 && page[0].Name != movies[0] {
				t.Fatalf("search for %v: %v, %v", movies, page, err)
			}
		}
		ask(&delayedPageReader{Context: ctx, beforeJoin: func() { ask(ctx) }})
		ask(ctx)
		if calls, _, _ := e.addon.counts(); calls != 2 {
			t.Errorf("search for %v: %d calls, want one failure and one retry", movies, calls)
		}
		if len(movies) == 0 {
			e.wait(emptySearchLife + time.Second)
			ask(ctx)
			if calls, _, _ := e.addon.counts(); calls != 3 {
				t.Errorf("after the empty page expired: %d calls, want 3", calls)
			}
		}
	}
}

func TestConcurrentCatalogSearchHonoursANewRetryAfter(t *testing.T) {
	t.Parallel()
	a := searchAddon("find", "Find", false, "Bay")
	e := newAskingEnv(t, a)
	src := source{addon: installed{addon: e.env.addon(t), shared: true}, catalog: a.manifest.Catalogs[0], search: "Bay"}
	ctx := context.WithValue(t.Context(), availabilityKey{}, &catalogRetry{})
	e.addon.mu.Lock()
	e.addon.refusing, e.addon.retryAfter = true, "60"
	e.addon.mu.Unlock()
	delayed := &delayedPageReader{Context: ctx, beforeJoin: func() {
		if _, err := e.service.readPage(ctx, src, 0); err == nil {
			t.Fatal("expected a refusal")
		}
	}}
	if _, err := e.service.readPage(delayed, src, 0); !errors.Is(err, errPageRetry) {
		t.Errorf("delayed catalog reader: %v", err)
	}
	if calls, _, _ := e.addon.counts(); calls != 1 {
		t.Errorf("during Retry-After: %d calls, want 1", calls)
	}
	e.addon.mu.Lock()
	e.addon.refusing = false
	e.addon.mu.Unlock()
	if page, err := e.service.readPage(t.Context(), src, 0); err != nil || len(page) != 1 {
		t.Fatalf("ordinary search: %v, %v", page, err)
	}
}

func TestConcurrentCatalogPageSharesThePauseAfterAFailure(t *testing.T) {
	t.Parallel()
	a := pagedAddon(30, 10)
	e := newAskingEnv(t, a)
	src := source{addon: installed{addon: e.env.addon(t), shared: true}, catalog: a.manifest.Catalogs[0]}
	ctx := context.WithValue(t.Context(), availabilityKey{}, &catalogRetry{})
	e.addon.mu.Lock()
	e.addon.failing = "skip=10"
	e.addon.mu.Unlock()
	delayed := &delayedPageReader{Context: ctx, beforeJoin: func() {
		if _, err := e.service.readPage(ctx, src, 10); err == nil {
			t.Fatal("expected a failed page")
		}
	}}
	if _, err := e.service.readPage(delayed, src, 10); !errors.Is(err, errPageRetry) {
		t.Errorf("delayed reader: %v", err)
	}
	if calls, _, _ := e.addon.counts(); calls != 1 {
		t.Errorf("%d requests during a single failure, want 1", calls)
	}
	e.addon.mu.Lock()
	e.addon.failing = ""
	e.addon.mu.Unlock()
	e.wait(catalogWaitFirst)
	if items, err := e.service.readPage(ctx, src, 10); err != nil || len(items) != 10 {
		t.Fatalf("recovered page: %d titles, %v", len(items), err)
	}
}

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

func TestAvailabilityWaitsForBothUnavailableSources(t *testing.T) {
	t.Parallel()
	e := newAskingEnv(t, searchAddon("first", "First", false, "Bay"))
	e.addon.mu.Lock()
	e.addon.refusing, e.addon.retryAfter = true, "90"
	e.addon.mu.Unlock()
	second := &askingAddon{fakeAddon: searchAddon("second", "Second", false, "Bay View"), refusing: true, retryAfter: "20"}
	server := httptest.NewServer(second)
	t.Cleanup(server.Close)
	if _, err := e.addons.Install(t.Context(), addons.Shared(), server.URL+"/manifest.json", false); err != nil {
		t.Fatal(err)
	}
	check := func() Page {
		t.Helper()
		p, err := e.service.AvailabilityTitles(t.Context(), e.member, "Bay", accounts.ID{}, 0, 8)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, seconds := range []int{90, 80} {
		p := check()
		want := time.Duration(seconds) * time.Second
		if len(p.Items) != 0 || !p.SourcesIncomplete || p.RetryAfter > want || p.RetryAfter < want-5*time.Second {
			t.Fatalf("after two refusals: %d titles, incomplete %t, retry after %v, want about %v", len(p.Items), p.SourcesIncomplete, p.RetryAfter, want)
		}
		e.wait(10 * time.Second)
	}
	for _, a := range []*askingAddon{e.addon, second} {
		if asked, _, _ := a.counts(); asked != 1 {
			t.Fatalf("got %d requests during the pause, want 1", asked)
		}
		a.mu.Lock()
		a.refusing = false
		a.mu.Unlock()
	}
	e.wait(70 * time.Second)
	if p := check(); len(p.Items) != 2 || p.SourcesIncomplete || p.RetryAfter != 0 {
		t.Fatalf("after recovery: %d titles, incomplete %t, retry after %v", len(p.Items), p.SourcesIncomplete, p.RetryAfter)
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
