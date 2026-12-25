package library

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

// A caller can leave before the shared request ends. A new page must
// still count that request against the host's concurrency limit.
func TestLeavingACatalogPageKeepsTheTurnUntilTheAddonAnswers(t *testing.T) {
	t.Parallel()
	e := newFollowEnv(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, err := e.service.CatalogVersions(ctx, e.member, e.movie, accounts.ID{})
		done <- err
	}()
	e.eventually("the addon to receive the check", func() bool { return e.asked("stream") == 1 })
	cancel()
	if err := next(t, done, "the reader to leave"); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled check returned %v", err)
	}
	running := func() (int, int) {
		p := e.service.pace
		p.mu.Lock()
		defer p.mu.Unlock()
		var total, catalog int
		for _, h := range p.hosts {
			k := h.kinds[paceStreams]
			total += k.running
			catalog += k.catalog
		}
		return total, catalog
	}
	if total, catalog := running(); total != 1 || catalog != 1 {
		t.Errorf("while the addon still worked, %d active requests, %d for the catalog", total, catalog)
	}
	e.replies <- 1
	e.eventually("the turn to end", func() bool {
		total, catalog := running()
		return total == 0 && catalog == 0
	})
	versions, complete, err := e.service.WatchlistVersions(t.Context(), e.member, e.movie, accounts.ID{})
	if err != nil || !complete || len(versions) != 1 || e.asked("stream") != 1 {
		t.Fatalf("reused %d versions, complete %v, %d requests, %v", len(versions), complete, e.asked("stream"), err)
	}
}

// A quota that outlasts this page leaves the result unknown. It must
// neither send a request nor cache an empty answer for the next page.
func TestWatchlistChecksCanRetryAfterThePageDeadline(t *testing.T) {
	t.Parallel()
	e := repliedEnv(t, func(w http.ResponseWriter, _ *http.Request, resource string) {
		answerNumbered(w, resource, []int{1})
	})
	e.service.SetPacing(1, time.Minute)
	target, v, err := e.service.target(t.Context(), e.member, e.movie)
	if err != nil {
		t.Fatal(err)
	}
	source := e.service.streamServing(t.Context(), v, target)[0]
	e.service.pace.sent(stremio.HostOf(source.addon.ManifestURL), paceStreams)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	found, done, err := e.service.WatchlistVersions(ctx, e.member, e.movie, accounts.ID{})
	if err != nil || done || len(found) != 0 || e.asked("stream") != 0 || ctx.Err() != nil {
		t.Fatalf("during quota: %d versions, complete %v, %d requests, %v", len(found), done, e.asked("stream"), err)
	}
	e.wait(time.Minute + time.Second)
	found, done, err = e.service.WatchlistVersions(t.Context(), e.member, e.movie, accounts.ID{})
	if err != nil || !done || len(found) != 1 || e.asked("stream") != 1 {
		t.Fatalf("after quota: %d versions, complete %v, %d requests, %v", len(found), done, e.asked("stream"), err)
	}
}

// The watchlist checks keep within the addons' wait rules: an addon that
// answers its streams "too many requests" is not asked again until the
// wait it asks for ends, and its title counts as not settled meanwhile,
// as it does after a failure, which starts no wait.
func TestWatchlistChecksAskNoAddonThatAskedToWait(t *testing.T) {
	t.Parallel()
	// 0 answers one stream, 1 a refusal asking to wait a minute, 2 a
	// failure.
	var mode atomic.Int32
	e := repliedEnv(t, func(w http.ResponseWriter, r *http.Request, resource string) {
		switch mode.Load() {
		case 1:
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			http.Error(w, "unavailable", http.StatusInternalServerError)
		default:
			answerNumbered(w, resource, []int{1})
		}
	})
	check := func(what string, versions, asked int, complete bool) {
		t.Helper()
		found, done, err := e.service.WatchlistVersions(t.Context(), e.member, e.movie, accounts.ID{})
		if err != nil || len(found) != versions || done != complete || e.asked("stream") != asked {
			t.Errorf("%s: %d versions, complete %v, %d requests, %v; want %d, %v, %d", what, len(found), done, e.asked("stream"), err,
				versions, complete, asked)
		}
	}
	mode.Store(2)
	check("a failure", 0, 1, false)
	check("after a failure", 0, 2, false)
	mode.Store(1)
	check("a refusal", 0, 3, false)
	mode.Store(0)
	check("during the wait", 0, 3, false)
	e.wait(61 * time.Second)
	check("after the wait", 1, 4, true)
}

// An addon's answer of notices alone that refuse nothing, such as its
// summary of the streams its own filters left out, settles a watchlist
// check: with nothing to play, or with the list it gave before. The
// checks within the hour after it get it again without asking the addon.
// Notices refusing the request for its rate leave the title unsettled, as
// a failure does.
func TestWatchlistChecksSettleOnNoticesThatRefuseNothing(t *testing.T) {
	t.Parallel()
	// 0 answers a summary, 1 a refusal for the rate, 2 one stream.
	var mode atomic.Int32
	e := repliedEnv(t, func(w http.ResponseWriter, r *http.Request, resource string) {
		switch {
		case resource != "stream":
			answerNumbered(w, resource, nil)
		case mode.Load() == 1:
			answerNumbered(w, resource, []int{0})
		case mode.Load() == 2:
			answerNumbered(w, resource, []int{1})
		default:
			_, _ = w.Write([]byte(`{"streams":[{"name":"Summary","description":"12 results filtered out"}]}`))
		}
	})
	check := func(what string, versions, asked int, complete bool) {
		t.Helper()
		found, done, err := e.service.WatchlistVersions(t.Context(), e.member, e.movie, accounts.ID{})
		if err != nil || len(found) != versions || done != complete || e.asked("stream") != asked {
			t.Errorf("%s: %d versions, complete %v, %d requests, %v; want %d, %v, %d", what, len(found), done, e.asked("stream"), err,
				versions, complete, asked)
		}
	}
	check("a summary", 0, 1, true)
	e.wait(noticeLife + time.Second)
	check("the summary within the hour", 0, 1, true)
	e.wait(nothingFirst)
	mode.Store(1)
	check("a refusal", 0, 2, false)
	e.wait(paceWait + time.Second)
	mode.Store(2)
	check("a stream", 1, 3, true)
	e.wait(time.Hour)
	mode.Store(0)
	check("a summary after a list", 1, 4, true)
	e.wait(time.Hour)
	mode.Store(1)
	check("a refusal after a list", 0, 5, false)
}

func TestAHostWaitKeepsFreshVersionsOfOtherTitles(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	e := repliedEnv(t, func(w http.ResponseWriter, _ *http.Request, resource string) { answerNumbered(w, resource, []int{1}) })
	check := func(want int, complete bool) {
		t.Helper()
		versions, done, err := e.service.WatchlistVersions(ctx, e.member, e.movie, accounts.ID{})
		if err != nil || len(versions) != want || done != complete || e.asked("stream") != 1 {
			t.Fatalf("versions %d, complete %v, requests %d (%v)", len(versions), done, e.asked("stream"), err)
		}
	}
	check(1, true)
	target, v, err := e.service.target(ctx, e.member, e.movie)
	if err != nil {
		t.Fatal(err)
	}
	host := stremio.HostOf(e.service.streamServing(ctx, v, target)[0].addon.ManifestURL)
	e.service.catalogWaits.mu.Lock()
	e.service.catalogWaits.hosts = map[string]catalogWait{host: {until: e.service.now().Add(48 * time.Hour)}}
	e.service.catalogWaits.mu.Unlock()
	check(1, true)
	e.wait(24 * time.Hour)
	check(0, false)
}
