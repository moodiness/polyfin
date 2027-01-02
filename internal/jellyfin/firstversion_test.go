package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/cache"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/preferences"
)

// coldOn is heldOn with the details of a title an app opens waiting
// seconds for its first version, each second lasting second.
func coldOn(t *testing.T, seconds int, second time.Duration, streams ...string) heldSetup {
	t.Helper()
	return coldOnServer(t, newTestServer(t, 10), seconds, second, streams...)
}

// coldOnServer is coldOn on s.
func coldOnServer(t *testing.T, s testServer, seconds int, second time.Duration, streams ...string) heldSetup {
	t.Helper()
	s.setting(t, func(settings *accounts.Settings) { settings.FirstVersionWait = seconds })
	s.handler.firstVersions.mu.Lock()
	s.handler.firstVersions.second = second
	s.handler.firstVersions.mu.Unlock()
	return heldOn(t, s, streams...)
}

// A title page the library no longer follows, one among many dropped, still
// has its details see the version that comes.
func TestColdDetailsSeeTheVersionOfAPageNoLongerFollowed(t *testing.T) {
	t.Parallel()
	addon := newHeldAddon(t, "Alpha", false)
	s := newProbingServer(t, 10, "ffprobe-not-installed", func(options *Options, _ *pgxpool.Pool) { options.Library.SetFollowedPages(0) })
	h := coldOnServer(t, s, 30, time.Second, addon.url)
	answered := h.askDetails(t.Context(), app("tv", h.token))
	eventually(t, "the details to wait", func() bool { return h.waiting() == 1 })
	addon.answer()
	select {
	case got := <-answered:
		if got.err != nil || len(got.sources) != 2 {
			t.Fatalf("details of a page not followed: %v %+v", got.err, got.sources)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the details did not answer with the version")
	}
}

// detailsAnswer is the answer to the movie's details, and how long it
// took.
type detailsAnswer struct {
	sources []MediaSourceInfo
	took    time.Duration
	err     error
}

// askDetails asks for the movie's details with authorization, until ctx
// ends, and gives the answer on the channel it returns.
func (h heldSetup) askDetails(ctx context.Context, authorization string) <-chan detailsAnswer {
	answered := make(chan detailsAnswer, 1)
	go func() {
		start := time.Now()
		request, _ := http.NewRequestWithContext(ctx, http.MethodGet, h.url+"/Users/"+h.user.ID.String()+"/Items/"+h.movie, nil)
		request.Header.Set("Authorization", authorization)
		response, err := testClient.Do(request)
		if err != nil {
			answered <- detailsAnswer{err: err, took: time.Since(start)}
			return
		}
		defer func() { _ = response.Body.Close() }()
		data, _ := io.ReadAll(response.Body)
		var movie BaseItemDto
		if err := json.Unmarshal(data, &movie); err != nil || response.StatusCode != http.StatusOK || movie.MediaSources == nil {
			answered <- detailsAnswer{err: fmt.Errorf("details: %d %s", response.StatusCode, data), took: time.Since(start)}
			return
		}
		answered <- detailsAnswer{sources: *movie.MediaSources, took: time.Since(start)}
	}()
	return answered
}

// details asks for the movie's details as the test app does, and waits
// for the answer.
func (h heldSetup) details(t *testing.T) detailsAnswer {
	t.Helper()
	got := <-h.askDetails(t.Context(), app("tv", h.token))
	if got.err != nil {
		t.Fatal(got.err)
	}
	return got
}

// waiting is how many details wait for a first version.
func (h heldSetup) waiting() int {
	h.handler.firstVersions.mu.Lock()
	defer h.handler.firstVersions.mu.Unlock()
	return h.handler.firstVersions.waiting
}

// placeholder reports whether sources are the title's placeholder alone.
func (h heldSetup) placeholder(sources []MediaSourceInfo) bool {
	// A real first version can share the title's Id. Its ETag is its own.
	return len(sources) == 1 && sources[0].Id == h.movie && sources[0].ETag == h.movie
}

func TestColdDetailsWaitForTheFirstVersion(t *testing.T) {
	t.Parallel()
	first, later := newHeldAddon(t, "First", false), newHeldAddon(t, "Later", false)
	h := coldOn(t, 30, time.Second, first.url, later.url)
	answered := h.askDetails(t.Context(), app("tv", h.token))
	eventually(t, "the details to wait", func() bool { return h.waiting() == 1 })
	first.answer()
	select {
	case got := <-answered:
		if got.err != nil {
			t.Fatal(got.err)
		}
		// The later addon, still asked, is not waited for.
		if len(got.sources) != 2 || !strings.HasPrefix(got.sources[0].Name, "First") {
			t.Fatalf("details listed %+v, want the first addon's two versions", got.sources)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the details did not answer with the first version")
	}
	if got := h.progress(t); got.Pending != 1 || got.Known != 2 {
		t.Errorf("progress once the details answered: %+v", got)
	}
}

// Moonfin asks for tracks when the details list a placeholder. It then
// keeps only analyzed sources, even when two versions are already listed.
func TestMoonfinDetailsListTwoVersionsBeforeAnalysis(t *testing.T) {
	t.Parallel()
	first, next, slow := newScriptedAddon(t, "First"), newScriptedAddon(t, "Next"), newScriptedAddon(t, "Slow")
	h := coldOn(t, 0, 10*time.Second, first.url, next.url, slow.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Moonfin for Android", 1)
	answer := h.askDetails(t.Context(), auth)
	eventually(t, "the addons to be asked", func() bool { return slow.asked.Load() == 1 })
	first.replies <- 1
	eventually(t, "one version", func() bool { return h.progress(t).Known == 1 })
	next.replies <- 1
	check := func(answer <-chan detailsAnswer) {
		t.Helper()
		select {
		case got := <-answer:
			if got.err != nil || len(got.sources) != 2 || got.sources[0].ETag == got.sources[1].ETag {
				t.Fatalf("details before the last addon answered: %d versions, error %v", len(got.sources), got.err)
			}
			for _, s := range got.sources {
				if len(s.MediaStreams) != 0 {
					t.Fatalf("unexpected tracks for %s", s.Name)
				}
			}
		case <-time.After(5 * time.Second):
			t.Fatal("details waited for a third version")
		}
	}
	check(answer)
	// If reopening started a new window, the same outstanding request
	// would hold the second page for twelve seconds.
	h.handler.firstVersions.mu.Lock()
	h.handler.firstVersions.second = time.Minute
	h.handler.firstVersions.mu.Unlock()
	check(h.askDetails(t.Context(), auth))
	slow.replies <- 3
	eventually(t, "the late versions", func() bool { return h.progress(t).Known == 5 })
	got := <-h.askDetails(t.Context(), auth)
	if got.err != nil || len(got.sources) != 5 {
		t.Fatalf("after the slow reply: %d versions, error %v", len(got.sources), got.err)
	}
	if first.asked.Load() != 1 || next.asked.Load() != 1 || slow.asked.Load() != 1 {
		t.Fatal("reopening the title asked the addons again")
	}
}

func TestAndroidTVDetailsWaitForTwoOfferedVersions(t *testing.T) {
	t.Parallel()
	first, next := newScriptedAddon(t, "First"), newScriptedAddon(t, "Next")
	h := coldOn(t, 0, 10*time.Second, first.url, next.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Jellyfin for Android TV", 1)
	answer := h.askDetails(t.Context(), auth)
	eventually(t, "the first version request", func() bool { return first.asked.Load() == 1 })
	first.replies <- 1
	eventually(t, "one version", func() bool { return h.progress(t).Known == 1 })
	next.replies <- 1
	got := <-answer
	if got.err != nil || len(got.sources) != 2 || got.sources[0].ETag == got.sources[1].ETag {
		t.Fatalf("first visit: %d versions, placeholder %t, error %v", len(got.sources), h.placeholder(got.sources), got.err)
	}
	if first.asked.Load() != 1 || next.asked.Load() != 1 || h.waiting() != 0 {
		t.Fatal("duplicate requests or a wait left behind")
	}
	movie, _ := accounts.ParseID(h.movie)
	explained, err := h.handler.ExplainVersions(t.Context(), h.user, movie)
	if err != nil || len(explained.Menus) != 1 || explained.Menus[0].App != "Jellyfin for Android TV" || explained.Menus[0].Versions != 2 {
		t.Fatalf("Android TV menu: %+v, %v", explained.Menus, err)
	}
}

func TestMoonfinDetailsGiveUpAfterOneSecondByDefault(t *testing.T) {
	t.Parallel()
	const second = 300 * time.Millisecond
	slow := newHeldAddon(t, "Slow", false)
	h := coldOn(t, 0, second, slow.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Moonfin", 1)
	select {
	case got := <-h.askDetails(t.Context(), auth):
		if got.err != nil || !h.placeholder(got.sources) || got.took < second || h.waiting() != 0 {
			t.Fatalf("got %d sources after %v, error %v", len(got.sources), got.took, got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("details still waiting for the slow addon")
	}
	slow.answer()
	h.reaches(t, VersionProgress{Count: 2, Known: 2}, "Slow", "Slow")
	movie, _ := accounts.ParseID(h.movie)
	explained, err := h.handler.ExplainVersions(t.Context(), h.user, movie)
	if err != nil || len(explained.Menus) != 1 || explained.Menus[0].Versions != 0 || !explained.Menus[0].Pending {
		t.Fatalf("a placeholder must not count as a version: %+v, %v", explained.Menus, err)
	}
	if len(explained.Sources) != 1 || explained.Sources[0].Lookup <= 0 {
		t.Fatalf("missing time for the slow source: %+v", explained.Sources)
	}
	if slow.asked.Load() != 1 {
		t.Fatal("the timeout started another request")
	}
}

// A second source cannot hold up an available first version for the
// whole configured wait. A missing first version still gets that wait.
func TestMoonfinWaitForASecondVersionIsBounded(t *testing.T) {
	t.Parallel()
	const second = 300 * time.Millisecond
	first, slow := newScriptedAddon(t, "First"), newScriptedAddon(t, "Slow")
	h := coldOn(t, 30, second, first.url, slow.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Moonfin", 1)
	answer := h.askDetails(t.Context(), auth)
	eventually(t, "the details to wait", func() bool { return h.waiting() == 1 })
	select {
	case <-answer:
		t.Fatal("gave up on the first version after just one second")
	case <-time.After(2 * second):
	}
	first.replies <- 1
	check := func(answer <-chan detailsAnswer) {
		t.Helper()
		select {
		case got := <-answer:
			if got.err != nil || len(got.sources) != 1 || h.placeholder(got.sources) || got.took < second {
				t.Fatalf("got %d sources after %v, error %v", len(got.sources), got.took, got.err)
			}
		case <-time.After(4 * time.Second):
			t.Fatal("waited for the slow addon despite a version being available")
		}
	}
	check(answer)
	check(h.askDetails(t.Context(), auth))
}

func TestColdDetailsAnswerOnceTheAddonsHaveNothing(t *testing.T) {
	t.Parallel()
	broken := newHeldAddon(t, "Broken", true)
	h := coldOn(t, 30, time.Second, broken.url)
	answered := h.askDetails(t.Context(), app("tv", h.token))
	eventually(t, "the details to wait", func() bool { return h.waiting() == 1 })
	broken.answer()
	select {
	case got := <-answered:
		if got.err != nil || !h.placeholder(got.sources) {
			t.Fatalf("details once the addon failed: %v %+v", got.err, got.sources)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the details waited on once no addon was asked")
	}
}

func TestColdDetailsGiveThePlaceholderAtTheDeadline(t *testing.T) {
	t.Parallel()
	addon := newHeldAddon(t, "Slow", false)
	// 5 seconds of 300 ms each.
	h := coldOn(t, 5, 300*time.Millisecond, addon.url)
	start := time.Now()
	answered := h.askDetails(t.Context(), app("tv", h.token))
	eventually(t, "the details to wait", func() bool { return h.waiting() == 1 })
	var got detailsAnswer
	select {
	case got = <-answered:
	case <-time.After(10 * time.Second):
		t.Fatal("the details did not answer at the deadline")
	}
	if got.err != nil || !h.placeholder(got.sources) {
		t.Fatalf("details at the deadline: %v %+v", got.err, got.sources)
	}
	if took := time.Since(start); took < 1500*time.Millisecond {
		t.Errorf("details answered after %v, before the 1.5 s wait", took)
	}
	if h.waiting() != 0 {
		t.Errorf("%d waits left", h.waiting())
	}
}

func TestACancelledColdDetailsRequestLeavesTheAddonsAsked(t *testing.T) {
	t.Parallel()
	addon := newHeldAddon(t, "Alpha", false)
	h := coldOn(t, 30, time.Second, addon.url)
	ctx, cancel := context.WithCancel(t.Context())
	answered := h.askDetails(ctx, app("tv", h.token))
	eventually(t, "the details to wait", func() bool { return h.waiting() == 1 })
	cancel()
	<-answered
	eventually(t, "the wait to end", func() bool { return h.waiting() == 0 })
	addon.answer()
	h.reaches(t, VersionProgress{Pending: 0, Count: 2, Known: 2}, "Alpha", "Alpha")
	if n := addon.asked.Load(); n != 1 {
		t.Errorf("addon asked %d times", n)
	}
}

func TestColdDetailsWaitBoundedAtOnce(t *testing.T) {
	t.Parallel()
	addon := newHeldAddon(t, "Alpha", false)
	h := coldOn(t, 30, time.Second, addon.url)
	waits := make([]<-chan detailsAnswer, maxFirstVersionWaits)
	for i := range waits {
		waits[i] = h.askDetails(t.Context(), app("tv", h.token))
	}
	eventually(t, "every wait to start", func() bool { return h.waiting() == maxFirstVersionWaits })
	// One more answers at once, as without the setting.
	if got := h.details(t); !h.placeholder(got.sources) || got.took > 3*time.Second {
		t.Fatalf("details past the limit: %+v after %v", got.sources, got.took)
	}
	addon.answer()
	for _, answered := range waits {
		if got := <-answered; got.err != nil || len(got.sources) != 2 {
			t.Fatalf("a waiting request: %v %+v", got.err, got.sources)
		}
	}
	if n := addon.asked.Load(); n != 1 {
		t.Errorf("addon asked %d times", n)
	}
}

func TestColdDetailsDoNotWaitByDefault(t *testing.T) {
	t.Parallel()
	addon := newHeldAddon(t, "Alpha", false)
	h := heldOn(t, newTestServer(t, 10), addon.url)
	if got := h.details(t); !h.placeholder(got.sources) || got.took > 3*time.Second {
		t.Fatalf("details with the setting off: %+v after %v", got.sources, got.took)
	}
	if h.waiting() != 0 {
		t.Errorf("%d waits", h.waiting())
	}
}

func TestDetailsOfATitleWithAVersionAnswerAtOnce(t *testing.T) {
	t.Parallel()
	first, later := newHeldAddon(t, "First", false), newHeldAddon(t, "Later", false)
	h := coldOn(t, 30, time.Second, first.url, later.url)
	first.answer()
	eventually(t, "the first addon's versions", func() bool {
		return h.progress(t) == VersionProgress{Pending: 1, Count: 2, Known: 2}
	})
	// The later addon is still asked: the details do not wait for it.
	if got := h.details(t); len(got.sources) != 2 || got.took > 3*time.Second {
		t.Fatalf("details of a title with versions: %+v after %v", got.sources, got.took)
	}
}

func TestTheWebPlayerDetailsDoNotWait(t *testing.T) {
	t.Parallel()
	addon := newHeldAddon(t, "Alpha", false)
	h := coldOn(t, 30, time.Second, addon.url)
	web := `MediaBrowser Client="Jellyfin Web", Device="Firefox", DeviceId="web-id", Version="10.11.0"`
	token := h.signInAs(t, "member", web)
	got := <-h.askDetails(t.Context(), web+`, Token="`+token+`"`)
	if got.err != nil || !h.placeholder(got.sources) || got.took > 3*time.Second {
		t.Fatalf("the web player's details: %v %+v after %v", got.err, got.sources, got.took)
	}
}

func TestTwoColdDetailsShareTheAddonsAsked(t *testing.T) {
	t.Parallel()
	addon := newHeldAddon(t, "Alpha", false)
	h := coldOn(t, 30, time.Second, addon.url)
	first := h.askDetails(t.Context(), app("tv", h.token))
	second := h.askDetails(t.Context(), app("tv", h.token))
	eventually(t, "both details to wait", func() bool { return h.waiting() == 2 })
	addon.answer()
	for _, answered := range []<-chan detailsAnswer{first, second} {
		if got := <-answered; got.err != nil || len(got.sources) != 2 {
			t.Fatalf("details: %v %+v", got.err, got.sources)
		}
	}
	if n := addon.asked.Load(); n != 1 {
		t.Errorf("addon asked %d times", n)
	}
}

// A fast addon may answer with a couple of versions just before another
// answers with the rest. The first page is the only one this client uses
// until the viewer leaves the title.
func TestMoonfinDetailsCollectTheNextBatch(t *testing.T) {
	t.Parallel()
	first, more := newScriptedAddon(t, "First"), newScriptedAddon(t, "More")
	h := coldOn(t, 0, 4*time.Second, first.url, more.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Moonfin for Android TV", 1)
	answer := h.askDetails(t.Context(), auth)
	eventually(t, "both addons to be asked", func() bool { return first.asked.Load() == 1 && more.asked.Load() == 1 })
	first.replies <- 2
	eventually(t, "the first batch", func() bool { return h.progress(t).Known == 2 })
	more.replies <- 60
	got := <-answer
	if got.err != nil || len(got.sources) != 62 {
		t.Fatalf("first page: %d versions, %v", len(got.sources), got.err)
	}
	if h.waiting() != 0 || first.asked.Load() != 1 || more.asked.Load() != 1 {
		t.Fatal("extra wait or addon request")
	}
}

// On a refresh four choices can be ready while the source that supplied
// the other eight is still working. A TV app can keep that partial menu
// until the next visit. Give the missing source the rest of the same turn.
func TestMoonfinRefreshWaitsForTheRestOfThePreviousMenu(t *testing.T) {
	t.Parallel()
	first, more := newScriptedAddon(t, "First"), newScriptedAddon(t, "More")
	const second = 2 * time.Second
	h := coldOn(t, 0, second, first.url, more.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Moonfin", 1)
	first.replies <- 4
	more.replies <- 8
	if got := <-h.askDetails(t.Context(), auth); got.err != nil || len(got.sources) != 12 {
		t.Fatalf("initial menu: %d versions, %v", len(got.sources), got.err)
	}
	for _, n := range []int{8, 0} {
		if _, err := h.library.ForgetVersionLists(t.Context()); err != nil {
			t.Fatal(err)
		}
		first.replies <- 4
		answer := h.askDetails(t.Context(), auth)
		eventually(t, "four choices while the rest are pending", func() bool {
			p := h.progress(t)
			return p.Known == 4 && p.Pending > 0
		})
		// The first source returned a real menu. On refresh the second
		// can take longer than the initial wait for two choices.
		wait := second / 3
		if n > 0 {
			wait = second + second/4
		}
		select {
		case got := <-answer:
			t.Fatalf("the refresh stopped at %d versions while the other source was pending", len(got.sources))
		case <-time.After(wait):
		}
		more.replies <- n
		if got := <-answer; got.err != nil || len(got.sources) != 4+n {
			t.Fatalf("refreshed menu: %d versions, want %d, %v", len(got.sources), 4+n, got.err)
		}
	}
	if first.asked.Load() != 3 || more.asked.Load() != 3 || h.waiting() != 0 {
		t.Fatal("duplicate requests or a wait left behind")
	}
}

func TestTVRefreshIncludesLateChoicesFromThePreviousMenu(t *testing.T) {
	t.Parallel()
	for _, client := range []string{"Moonfin", "Jellyfin for Android TV", "Jellyfin Android TV"} {
		t.Run(client, func(t *testing.T) {
			t.Parallel()
			a, b := newScriptedAddon(t, "Quick"), newScriptedAddon(t, "Late")
			const second = time.Second
			h := coldOn(t, 0, second, a.url, b.url)
			auth := strings.Replace(app("tv", h.token), "Test App", client, 1)
			a.replies <- 24
			b.replies <- 34
			eventually(t, "both lists", func() bool { return h.progress(t).Known == 58 })
			if got := <-h.askDetails(t.Context(), auth); got.err != nil || len(got.sources) != 58 {
				t.Fatalf("initial menu: %d, %v", len(got.sources), got.err)
			}
			if _, err := h.library.ForgetVersionLists(t.Context()); err != nil {
				t.Fatal(err)
			}
			a.replies <- 24
			answer := h.askDetails(t.Context(), auth)
			eventually(t, "partial list", func() bool { return h.progress(t).Known == 24 })
			select {
			case got := <-answer:
				t.Fatalf("returned %d choices before the late reply: %v", len(got.sources), got.err)
			case <-time.After(2*second + second/5):
			}
			b.replies <- 34
			if got := <-answer; got.err != nil || len(got.sources) != 58 || a.asked.Load() != 2 || b.asked.Load() != 2 {
				t.Fatalf("refresh: %d versions, requests %d/%d, %v", len(got.sources), a.asked.Load(), b.asked.Load(), got.err)
			}
		})
	}
}

// A failed lookup ends the wait, but says nothing about whether the
// addon withdrew its files. The same holds while retries are paused.
func TestTVMenuKeepsItsCountThroughAnAddonFailure(t *testing.T) {
	t.Parallel()
	for _, client := range []string{"Moonfin", "Jellyfin for Android TV"} {
		t.Run(client, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			quick, late := newScriptedAddon(t, "Quick"), newScriptedAddon(t, "Late")
			h := coldOn(t, 0, time.Second, quick.url, late.url)
			auth := strings.Replace(app("tv", h.token), "Test App", client, 1)
			item, _ := accounts.ParseID(h.movie)
			check := func(got detailsAnswer, count, previous, expected int, incomplete bool) {
				t.Helper()
				if got.err != nil || len(got.sources) != count {
					t.Fatalf("menu: %d versions, want %d, %v", len(got.sources), count, got.err)
				}
				history, _ := h.handler.menus.Get(versionPageKey{h.user.ID, item})
				if len(history.recent) == 0 || history.recent[0].Pending || history.recent[0].Incomplete != incomplete || history.recent[0].PreviousVersions != previous ||
					history.expected(client, time.Now()) != expected {
					t.Fatalf("want incomplete %t, previous count %d and next target %d, got %+v", incomplete, previous, expected, history)
				}
			}
			quick.replies <- 4
			late.replies <- 8
			eventually(t, "both initial lists", func() bool { return h.progress(t).Known == 12 })
			check(<-h.askDetails(ctx, auth), 12, 0, 12, false)

			if _, err := h.library.ForgetVersionLists(ctx); err != nil {
				t.Fatal(err)
			}
			quick.replies <- 4
			late.replies <- -1
			check(<-h.askDetails(ctx, auth), 4, 12, 12, true)
			check(<-h.askDetails(ctx, auth), 4, 12, 12, true)
			if quick.asked.Load() != 2 || late.asked.Load() != 2 || h.waiting() != 0 {
				t.Fatal("a new wait or request during the retry delay")
			}

			for _, n := range []int{8, 0} {
				if _, err := h.library.ForgetVersionLists(ctx); err != nil {
					t.Fatal(err)
				}
				quick.replies <- 4
				answer := h.askDetails(ctx, auth)
				eventually(t, "four choices", func() bool { return h.progress(t).Known == 4 })
				select {
				case got := <-answer:
					t.Fatalf("returned %d versions before the missing list arrived", len(got.sources))
				case <-time.After(350 * time.Millisecond):
				}
				late.replies <- n
				check(<-answer, 4+n, 12, 4+n, false)
			}
			if quick.asked.Load() != 4 || late.asked.Load() != 4 || h.waiting() != 0 {
				t.Fatal("unexpected lookups or a wait left behind")
			}
		})
	}
}

// The same account can open a title in two apps during one lookup. A
// first visit from Moonfin only collects a short batch, while Android TV
// has already seen the complete menu.
func TestTVRefreshAfterMoonfinCollectedItsFirstBatch(t *testing.T) {
	t.Parallel()
	quick, late := newScriptedAddon(t, "Quick"), newScriptedAddon(t, "Late")
	h := coldOn(t, 0, time.Second, quick.url, late.url)
	android := strings.Replace(app("tv", h.token), "Test App", "Jellyfin for Android TV", 1)
	moonfin := strings.Replace(app("tv", h.token), "Test App", "Moonfin", 1)
	quick.replies <- 24
	late.replies <- 34
	eventually(t, "both lists", func() bool { return h.progress(t).Known == 58 })
	if got := <-h.askDetails(t.Context(), android); got.err != nil || len(got.sources) != 58 {
		t.Fatalf("initial Android TV menu: %d versions, %v", len(got.sources), got.err)
	}
	if _, err := h.library.ForgetVersionLists(t.Context()); err != nil {
		t.Fatal(err)
	}
	quick.replies <- 24
	if got := <-h.askDetails(t.Context(), moonfin); got.err != nil || len(got.sources) != 24 {
		t.Fatalf("first Moonfin menu: %d versions, %v", len(got.sources), got.err)
	}
	answer := h.askDetails(t.Context(), android)
	select {
	case got := <-answer:
		t.Fatalf("Android TV lost its wait after Moonfin returned: %d versions after %s, %v", len(got.sources), got.took, got.err)
	case <-time.After(350 * time.Millisecond):
	}
	late.replies <- 34
	if got := <-answer; got.err != nil || len(got.sources) != 58 {
		t.Fatalf("Android TV refresh: %d versions, %v", len(got.sources), got.err)
	}
	if quick.asked.Load() != 2 || late.asked.Load() != 2 || h.waiting() != 0 {
		t.Fatal("the two apps should share both lookups without leaving a wait behind")
	}
	item, _ := accounts.ParseID(h.movie)
	explained, err := h.handler.ExplainVersions(t.Context(), h.user, item)
	if err != nil || len(explained.Menus) != 3 || explained.Menus[0].PreviousVersions != 58 ||
		explained.Menus[1].PreviousVersions != 0 || !explained.Menus[1].Pending || explained.Menus[1].Incomplete {
		t.Fatalf("the apps shared a previous count: %+v, %v", explained.Menus, err)
	}
}

func TestMoonfinFirstBatchDoesNotInheritTheLongerRefreshDeadline(t *testing.T) {
	t.Parallel()
	quick, late := newScriptedAddon(t, "Quick"), newScriptedAddon(t, "Late")
	h := coldOn(t, 0, time.Minute, quick.url, late.url)
	quick.replies <- 2
	eventually(t, "a partial menu", func() bool {
		p := h.progress(t)
		return p.Known == 2 && p.Pending > 0
	})
	item, _ := accounts.ParseID(h.movie)
	// Another page is waiting for missing choices. Its short window
	// already elapsed. Using the long one would hold this page a minute.
	now := time.Now()
	if _, asking := h.library.CollectUntil(h.user, item, library.MenuDeadlines{Batch: now, Restore: now.Add(time.Minute)}); !asking {
		t.Fatal("the second source should still be pending")
	}
	auth := strings.Replace(app("tv", h.token), "Test App", "Moonfin", 1)
	select {
	case got := <-h.askDetails(t.Context(), auth):
		if got.err != nil || len(got.sources) != 2 || h.waiting() != 0 {
			t.Fatalf("first batch: %d versions, %v", len(got.sources), got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first batch inherited the refresh deadline")
	}
	late.replies <- 1
}

// A choice made on another device can be missing on the TV's first visit.
// The preferred file can also disappear for good.
func TestTVFirstVisitWaitsForRememberedVersion(t *testing.T) {
	t.Parallel()
	for _, client := range []string{"Moonfin", "Jellyfin for Android TV"} {
		t.Run(client, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			a, b := newScriptedAddon(t, "Quick"), newScriptedAddon(t, "Preferred")
			h := coldOn(t, 0, time.Second, a.url, b.url)
			a.replies <- 0
			b.replies <- 1
			eventually(t, "chosen version", func() bool { return h.progress(t).Known == 1 })
			item, _ := accounts.ParseID(h.movie)
			first := h.details(t)
			if len(first.sources) != 1 {
				t.Fatalf("want one version to remember, got %d", len(first.sources))
			}
			chosen, err := accounts.ParseID(first.sources[0].ETag)
			if err != nil || chosen == item {
				t.Fatalf("missing source ID: %v", err)
			}
			if _, err := h.handler.SetVersionSettings(ctx, h.user.ID, true, nil); err != nil {
				t.Fatal(err)
			}
			if err := h.handler.Preferences.PutVersionChoice(ctx, h.user.ID, item, chosen, preferences.SeriesGroup{}); err != nil {
				t.Fatal(err)
			}
			h.handler.versionMemory.choices.Delete(h.user.ID)
			auth := strings.Replace(app("tv", h.token), "Test App", client, 1)
			for _, n := range []int{1, 0} {
				if _, err := h.library.ForgetVersionLists(ctx); err != nil {
					t.Fatal(err)
				}
				a.replies <- 4
				answer := h.askDetails(ctx, auth)
				eventually(t, "four other choices", func() bool { return h.progress(t).Known == 4 })
				select {
				case got := <-answer:
					t.Fatalf("early response: %d versions, %v", len(got.sources), got.err)
				case <-time.After(350 * time.Millisecond):
				}
				b.replies <- n
				got := <-answer
				if got.err != nil || len(got.sources) != 4+n || (got.sources[0].ETag == chosen.String()) != (n == 1) {
					t.Fatalf("%d preferred results: got %d choices, %v", n, len(got.sources), got.err)
				}
				explained, err := h.handler.ExplainVersions(ctx, h.user, item)
				if err != nil || len(explained.Menus) == 0 {
					t.Fatalf("missing menu history: %v", err)
				}
				menu := explained.Menus[0]
				if n == 1 && menu.Remembered != "first" || n == 0 && (menu.Remembered != "missing" || menu.PreviousVersions != 5) {
					t.Fatalf("remembered choice with %d preferred results: %+v", n, menu)
				}
			}
		})
	}
}

func TestTVMenuWaitRespectsHigherPrioritiesAndFilters(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	h := versionRulesOn(t, newTestServer(t, 10))
	h.waitForEveryVersion()
	target := menuTarget{count: 2, chosen: h.versions[2].ID}
	item := h.versions[0].Item
	offered := slices.Clone(h.versions[:2])
	missing := func(known []library.Version) bool {
		return h.handler.missingFromMenu(ctx, h.user, item, target, known, offered)
	}
	if !missing(offered) || missing(h.versions) {
		t.Fatal("only a choice that has not arrived can justify a longer wait")
	}
	h.user.LocalFirst, offered[0].LocalFolder = true, true
	if missing(offered) {
		t.Fatal("a remote choice delayed a preferred local file")
	}
	h.user.LocalFirst, offered[0].LocalFolder = false, false
	if err := h.handler.Library.PinVersion(ctx, h.user.ID, offered[0]); err != nil {
		t.Fatal(err)
	}
	if missing(offered) {
		t.Fatal("a personal choice delayed a server pin")
	}
}

func TestTVMenuReportsTheRememberedFileBehindAPin(t *testing.T) {
	t.Parallel()
	p := versionRulesOn(t, newTestServer(t, 10))
	p.waitForEveryVersion()
	ctx := t.Context()
	h := p.handler
	item := p.versions[0].Item
	if _, err := h.SetVersionSettings(ctx, p.user.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.Preferences.PutVersionChoice(ctx, p.user.ID, item, p.versions[1].ID, preferences.SeriesGroup{}); err != nil {
		t.Fatal(err)
	}
	if err := h.PinVersion(ctx, p.user, p.user, item, p.versions[2].ID); err != nil {
		t.Fatal(err)
	}
	auth := strings.Replace(app("tv", p.token), "Test App", "Moonfin", 1)
	var page BaseItemDto
	status, body := p.call(http.MethodGet, "/Users/"+p.user.ID.String()+"/Items/"+p.movie, auth, nil)
	if status != http.StatusOK || json.Unmarshal(body, &page) != nil {
		t.Fatalf("TV details: HTTP %d", status)
	}
	if page.MediaSources == nil || len(*page.MediaSources) < 2 || (*page.MediaSources)[0].ETag != p.versions[2].ID.String() {
		t.Fatal("the pinned version should come first")
	}
	history, err := h.ExplainVersions(ctx, p.user, item)
	if err != nil || len(history.Menus) != 1 || history.Menus[0].Remembered != "later" {
		t.Fatalf("remembered version behind a pin: %+v, %v", history.Menus, err)
	}
}

func TestMoonfinMenuCountsTheLastReplyBeforeItsLookupReturns(t *testing.T) {
	t.Parallel()
	addon := newHeldAddon(t, "Last", false)
	h := coldOn(t, 0, time.Second, addon.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Moonfin", 1)
	movie, _ := accounts.ParseID(h.movie)

	// The list is already visible when its change wakes the page. Hold
	// the lookup there, before the background worker unregisters itself.
	release := make(chan struct{})
	defer close(release)
	h.library.OnVersionsChanged(func(item accounts.ID) {
		h.handler.versionsChanged(item)
		if item == movie {
			<-release
		}
	})
	answer := h.askDetails(t.Context(), auth)
	eventually(t, "the page to wait", func() bool { return h.waiting() == 1 })
	addon.answer()
	if got := <-answer; got.err != nil || len(got.sources) != 2 || !h.library.Asking(h.user, movie) {
		t.Fatalf("menu during the last lookup: %d versions, %v", len(got.sources), got.err)
	}
	explained, err := h.handler.ExplainVersions(t.Context(), h.user, movie)
	if err != nil || len(explained.Menus) != 1 || explained.Menus[0].Pending || explained.Menus[0].Versions != 2 {
		t.Fatalf("all sources replied: %+v, %v", explained.Menus, err)
	}
}

func (h heldSetup) playAndStopVersion(t *testing.T, auth string, selected MediaSourceInfo) {
	t.Helper()
	p := playbackSetup{testServer: h.testServer}
	id, err := accounts.ParseID(selected.ETag)
	if err != nil {
		t.Fatal(err)
	}
	p.analyzed(t, library.Version{ID: id}, "remote-h264-aac-mkv")
	status, data := h.call(http.MethodPost, "/Items/"+h.movie+"/PlaybackInfo", auth, map[string]any{"UserId": h.user.ID.String(), "MediaSourceId": selected.Id, "DeviceProfile": p.profile(t, "android-tv-exoplayer")})
	var info playbackInfoResponse
	if status != http.StatusOK || json.Unmarshal(data, &info) != nil || len(info.MediaSources) != 1 || info.MediaSources[0].ETag != selected.ETag {
		t.Fatalf("selected playback: HTTP %d, %d sources", status, len(info.MediaSources))
	}
	for _, route := range []string{"/Sessions/Playing", "/Sessions/Playing/Stopped"} {
		report := map[string]any{"ItemId": h.movie, "MediaSourceId": selected.Id, "PlaySessionId": info.PlaySessionId, "PositionTicks": int64(6_000_000_000)}
		if code, _ := h.call(http.MethodPost, route, auth, report); code != http.StatusNoContent {
			t.Fatalf("%s: HTTP %d", route, code)
		}
	}
}

// The two sources that supplied the TV menu can answer at different
// speeds after a play. A third, failed source means the first menu was
// never marked complete, even though the TV received all 62 choices.
func TestMoonfinRefreshAfterPlayingFromAnIncompleteMenu(t *testing.T) {
	t.Parallel()
	fast, slow, down := newScriptedAddon(t, "Fast"), newScriptedAddon(t, "Slow"), newScriptedAddon(t, "Down")
	const second = time.Second
	h := coldOn(t, 0, second, fast.url, slow.url, down.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Moonfin for Android TV", 1)
	fast.replies <- 28
	slow.replies <- 34
	down.replies <- -1
	eventually(t, "two lists and one failure", func() bool {
		p := h.progress(t)
		return p.Known == 62 && p.Pending == 0
	})
	before := <-h.askDetails(t.Context(), auth)
	if before.err != nil || len(before.sources) != 62 {
		t.Fatalf("initial page: %d versions, %v", len(before.sources), before.err)
	}
	h.playAndStopVersion(t, auth, before.sources[9])

	if _, err := h.library.ForgetVersionLists(t.Context()); err != nil {
		t.Fatal(err)
	}
	fast.replies <- 28
	answer := h.askDetails(t.Context(), auth)
	eventually(t, "partial list", func() bool { return h.progress(t).Known == 28 })
	select {
	case got := <-answer:
		t.Fatalf("refresh returned just %d versions before the second source answered: %v", len(got.sources), got.err)
	case <-time.After(second / 2):
	}
	slow.replies <- 34
	if got := <-answer; got.err != nil || len(got.sources) != 62 {
		t.Fatalf("after stop: %d versions, %v", len(got.sources), got.err)
	}
	id, _ := accounts.ParseID(h.movie)
	history, _ := h.handler.menus.Get(versionPageKey{h.user.ID, id})
	if len(history.recent) != 2 || !history.recent[1].Incomplete || history.recent[0].PreviousVersions != 0 ||
		history.expected("Moonfin", time.Now()) != 0 || fast.asked.Load() != 2 || slow.asked.Load() != 2 {
		t.Fatalf("the TV got all its choices without establishing a complete count: %+v", history)
	}
	down.replies <- 0
}

// The previous number of choices is a floor, not a ceiling. Even when
// the first reply restores it, Moonfin can still collect the next batch.
func TestMoonfinRefreshCollectsNewChoicesAfterRestoringTheMenu(t *testing.T) {
	t.Parallel()
	first, more := newScriptedAddon(t, "First"), newScriptedAddon(t, "More")
	h := coldOn(t, 0, 3*time.Second, first.url, more.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Moonfin", 1)
	first.replies <- 28
	more.replies <- 0
	eventually(t, "initial lists", func() bool {
		p := h.progress(t)
		return p.Known == 28 && p.Pending == 0
	})
	if got := <-h.askDetails(t.Context(), auth); got.err != nil || len(got.sources) != 28 {
		t.Fatalf("first menu: %d versions, %v", len(got.sources), got.err)
	}
	if _, err := h.library.ForgetVersionLists(t.Context()); err != nil {
		t.Fatal(err)
	}
	answer := h.askDetails(t.Context(), auth)
	eventually(t, "waiting without choices", func() bool {
		return h.waiting() == 1 && first.asked.Load() == 2 && more.asked.Load() == 2
	})
	first.replies <- 28
	eventually(t, "the previous choices", func() bool { return h.progress(t).Known == 28 })
	select {
	case got := <-answer:
		t.Fatalf("the first reply ended the batch at %d choices: %v", len(got.sources), got.err)
	case <-time.After(50 * time.Millisecond):
	}
	more.replies <- 34
	if got := <-answer; got.err != nil || len(got.sources) != 62 {
		t.Fatalf("larger menu: %d versions, %v", len(got.sources), got.err)
	}
}

func TestTVRefreshWaitsForPreviousMenuBeforeAnySourceReplies(t *testing.T) {
	t.Parallel()
	slow := newScriptedAddon(t, "Slow")
	const second = 500 * time.Millisecond
	h := coldOn(t, 0, second, slow.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Jellyfin for Android TV", 1)
	slow.replies <- 12
	if got := <-h.askDetails(t.Context(), auth); got.err != nil || len(got.sources) != 12 {
		t.Fatalf("first menu: %d versions, %v", len(got.sources), got.err)
	}
	if _, err := h.library.ForgetVersionLists(t.Context()); err != nil {
		t.Fatal(err)
	}
	answer := h.askDetails(t.Context(), auth)
	eventually(t, "the source to be asked again", func() bool { return slow.asked.Load() == 2 })
	select {
	case got := <-answer:
		t.Fatalf("the TV got a placeholder on refresh: %t, %v", h.placeholder(got.sources), got.err)
	case <-time.After(second + second/3):
	}
	slow.replies <- 12
	if got := <-answer; got.err != nil || len(got.sources) != 12 || slow.asked.Load() != 2 {
		t.Fatalf("restored menu: %d versions, %v", len(got.sources), got.err)
	}
}

func TestMoonfinStopKeepsTheWholeVersionMenu(t *testing.T) {
	t.Parallel()
	addon := newScriptedAddon(t, "Batch")
	h := coldOn(t, 0, 4*time.Second, addon.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Moonfin for Android TV", 1)
	addon.replies <- 64
	before := <-h.askDetails(t.Context(), auth)
	if before.err != nil || len(before.sources) != 64 {
		t.Fatalf("initial page: %d versions, %v", len(before.sources), before.err)
	}
	h.playAndStopVersion(t, auth, before.sources[9])
	check := func(sources []MediaSourceInfo) {
		t.Helper()
		seen := map[string]bool{}
		for _, s := range sources {
			seen[s.ETag] = true
		}
		for _, s := range before.sources {
			if !seen[s.ETag] {
				t.Fatalf("lost %q after stop, %d sources left", s.Name, len(sources))
			}
		}
	}
	check((<-h.askDetails(t.Context(), auth)).sources)
	var page QueryResult
	code, data := h.call(http.MethodGet, "/Items?Ids="+h.movie+"&Fields=MediaSources,MediaStreams", auth, nil)
	if code != http.StatusOK || json.Unmarshal(data, &page) != nil || len(page.Items) != 1 || page.Items[0].MediaSources == nil {
		t.Fatalf("refresh after stop: HTTP %d, %d items", code, len(page.Items))
	}
	check(*page.Items[0].MediaSources)
	movie, _ := accounts.ParseID(h.movie)
	explained, err := h.handler.ExplainVersions(t.Context(), h.user, movie)
	if err != nil || len(explained.Menus) != 2 {
		t.Fatalf("only the two detail responses count: %+v, %v", explained.Menus, err)
	}
	after, initial := explained.Menus[0], explained.Menus[1]
	if initial.Playback != nil || after.Playback != nil || after.App != "Moonfin" || after.Versions != 64 || after.WithTracks != 1 || after.Pending ||
		initial.Versions != 64 || initial.WithTracks != 0 || initial.Pending || after.At.Before(initial.At) {
		t.Fatalf("menu history after stop: %+v", explained.Menus)
	}
	other, err := h.handler.ExplainVersions(t.Context(), h.testServer.user("other", nil), movie)
	if err != nil || len(other.Menus) != 0 || len(other.Sources) != 1 || other.Sources[0].Lookup != 0 {
		t.Fatalf("another user's diagnostics: %+v, %v", other.Menus, err)
	}
	if n := addon.asked.Load(); n != 1 {
		t.Fatalf("addon asked %d times", n)
	}
}

func TestOnlyACompleteMenuForTheSameAppChangesTheExpectedCount(t *testing.T) {
	t.Parallel()
	now := time.Now()
	history := menuHistory{}.add(VersionMenu{At: now, App: "Moonfin", Versions: 12}, library.VersionsReady)
	for i := range 6 {
		history = history.add(VersionMenu{At: now.Add(time.Duration(i+1) * time.Minute), App: "Moonfin", Versions: 4}, library.VersionsPending)
	}
	history = history.add(VersionMenu{At: now.Add(time.Hour), App: "Jellyfin for Android TV", Versions: 6}, library.VersionsReady)
	if len(history.recent) != 5 || history.expected("Moonfin", now.Add(time.Hour)) != 12 || history.expected("Moonfin", now.Add(menuLife)) != 0 ||
		history.expected("Jellyfin for Android TV", now.Add(menuLife)) != 6 {
		t.Errorf("the incomplete responses displaced or extended the previous count: %+v", history)
	}
	history = history.add(VersionMenu{At: now.Add(2 * time.Hour), App: "Moonfin", Versions: 4}, library.VersionsReady)
	if history.expected("Moonfin", now.Add(2*time.Hour)) != 4 || history.recent[0].PreviousVersions != 12 {
		t.Error("removed choices still count")
	}
	history = history.add(VersionMenu{At: now.Add(2*time.Hour + menuLife), App: "Moonfin", Versions: 1}, library.VersionsReady)
	if history.recent[0].PreviousVersions != 0 {
		t.Error("the comparison used an expired menu")
	}
}

func TestTVRefreshUsesOnlyRecentChoicesSinceTheLastCompleteMenu(t *testing.T) {
	t.Parallel()
	now := time.Now()
	const app = "Moonfin"
	history := menuHistory{}.add(VersionMenu{At: now, App: app, Versions: 12}, library.VersionsReady)
	history = history.add(VersionMenu{At: now, App: app, Versions: 28}, library.VersionsPending)
	history = history.add(VersionMenu{At: now, App: app, Versions: 4}, library.VersionsIncomplete)
	if history.expected(app, now) != 12 || history.refreshCount(app, now) != 28 {
		t.Fatal("a partial response is a lower bound, not a complete list")
	}
	history = history.add(VersionMenu{At: now, App: app, Playback: &PlaybackCounts{Versions: 62}}, library.VersionsPending)
	if history.refreshCount(app, now) != 62 || history.refreshCount("Jellyfin for Android TV", now) != 0 ||
		history.refreshCount(app, now.Add(menuLife)) != 0 {
		t.Fatal("a TV's playback list must apply only to that app and within the menu lifetime")
	}
	history = history.add(VersionMenu{At: now, App: app}, library.VersionsReady)
	if history.refreshCount(app, now) != 0 {
		t.Fatal("a complete reply withdrew the earlier choices")
	}
}

func TestRecentTVTitlesFollowTheViewerAndExactItem(t *testing.T) {
	t.Parallel()
	tr := newTracking(t)
	ctx := t.Context()
	id, _ := accounts.ParseID(tr.user)
	user, err := tr.store.User(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	open := func(item, client string) {
		t.Helper()
		auth := strings.Replace(app("tv", tr.token), "Test App", client, 1)
		if status, _ := tr.call(http.MethodGet, "/Items/"+item+"?UserId="+tr.user+"&Fields=MediaSources", auth, nil); status != http.StatusOK {
			t.Fatalf("opening a TV item: %d", status)
		}
	}
	check := func(viewer accounts.User, ids ...string) {
		t.Helper()
		got, err := tr.handler.RecentTVTitles(ctx, viewer)
		if err != nil || len(got) != len(ids) {
			t.Fatalf("recent titles: %d, want %d, %v", len(got), len(ids), err)
		}
		for i, title := range got {
			if title.Item.ID.String() != ids[i] || title.Menu.App == "" || title.Menu.At.IsZero() {
				t.Errorf("recent title %d: %s (%s), want %s", i, title.Item.ID, title.Menu.App, ids[i])
			}
		}
	}
	open(tr.movie, "Jellyfin Web")
	check(user)
	open(tr.movie, "Moonfin for Android TV")
	open(tr.episodes[1], "Jellyfin Android TV")
	open(tr.movie, "Moonfin for Android TV")
	check(user, tr.movie, tr.episodes[1])
	check(tr.testServer.user("other", nil))
	if status := tr.send(t, http.MethodPost, "/Polyfin/UserItems/"+tr.series+"/Hidden", nil); status != http.StatusNoContent {
		t.Fatalf("hiding the series: %d", status)
	}
	check(user, tr.movie)
}

func TestRecentTVTitlesLimitFollowsOpeningTimeAndVisibility(t *testing.T) {
	t.Parallel()
	tr := newTracking(t)
	ctx := t.Context()
	id, _ := accounts.ParseID(tr.user)
	user, err := tr.store.User(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var movies QueryResult
	tr.get(t, "/Items?ParentId="+tr.views["Top"], tr.token, &movies)
	var opened []string
	for _, movie := range movies.Items {
		opened = append(opened, movie.Id)
	}
	opened = append(opened, tr.episodes...)
	if len(opened) != 6 {
		t.Fatal("expected three movies and three episodes")
	}
	now := time.Now()
	for i, item := range opened {
		title, _ := accounts.ParseID(item)
		menu := VersionMenu{App: "Moonfin", At: now.Add(time.Duration(i-6) * time.Second)}
		tr.handler.menus.Put(versionPageKey{id, title}, menuHistory{recent: []VersionMenu{menu}})
	}
	// A later playback reply updates the oldest entry in the cache.
	movie, _ := accounts.ParseID(tr.movie)
	tr.handler.menus.Update(versionPageKey{id, movie}, func(m menuHistory, _ bool) (menuHistory, bool) {
		m.recent = slices.Clone(m.recent)
		m.recent[0].Playback = &PlaybackCounts{Versions: 4}
		return m, true
	})
	check := func(want []string) {
		t.Helper()
		titles, err := tr.handler.RecentTVTitles(ctx, user)
		var got []string
		for _, title := range titles {
			got = append(got, title.Item.ID.String())
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("recent titles: %v, want %v, %v", got, want, err)
		}
	}
	slices.Reverse(opened)
	check(opened[:5])
	if status := tr.send(t, http.MethodPost, "/Polyfin/UserItems/"+tr.series+"/Hidden", nil); status != http.StatusNoContent {
		t.Fatalf("hiding the series: %d", status)
	}
	check(opened[3:])
}

// A missing source can take longer than the refresh budget. A second
// visit joins that same lookup without starting another wait.
func TestMoonfinPartialRefreshSharesOneDeadline(t *testing.T) {
	t.Parallel()
	first, missing := newScriptedAddon(t, "First"), newScriptedAddon(t, "Missing")
	const second = 500 * time.Millisecond
	h := coldOn(t, 30, second, first.url, missing.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Moonfin", 1)
	first.replies <- 4
	missing.replies <- 8
	// The initial menu must be complete regardless of the relative
	// speed of the two test servers. Only the refresh is timed here.
	eventually(t, "both initial lists", func() bool { return h.progress(t).Known == 12 })
	if got := <-h.askDetails(t.Context(), auth); got.err != nil || len(got.sources) != 12 {
		t.Fatalf("initial menu: %d versions, %v", len(got.sources), got.err)
	}
	if _, err := h.library.ForgetVersionLists(t.Context()); err != nil {
		t.Fatal(err)
	}
	first.replies <- 4
	for attempt := range 2 {
		select {
		case got := <-h.askDetails(t.Context(), auth):
			if got.err != nil || len(got.sources) != 4 || attempt == 0 && got.took < 3*second {
				t.Fatalf("refresh %d: %d versions after %s, %v", attempt, len(got.sources), got.took, got.err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a pending source held the page beyond the refresh window")
		}
		h.handler.firstVersions.mu.Lock()
		h.handler.firstVersions.second = time.Minute
		h.handler.firstVersions.mu.Unlock()
	}
	if first.asked.Load() != 2 || missing.asked.Load() != 2 || h.waiting() != 0 {
		t.Fatal("the second visit asked for more streams or left a wait behind")
	}
	missing.replies <- 0
}

func TestTVPlaybackCountsStayWithTheOpeningThatAsked(t *testing.T) {
	t.Parallel()
	addon := newScriptedAddon(t, "Batch")
	h := coldOn(t, 0, 4*time.Second, addon.url)
	auth := strings.Replace(app("tv", h.token), "Test App", "Moonfin for Android TV", 1)
	addon.replies <- 58
	before := <-h.askDetails(t.Context(), auth)
	if before.err != nil || len(before.sources) != 58 {
		t.Fatalf("initial page: %d versions, %v", len(before.sources), before.err)
	}
	movie, _ := accounts.ParseID(h.movie)
	read := func() VersionMenu {
		t.Helper()
		x, err := h.handler.ExplainVersions(t.Context(), h.user, movie)
		if err != nil || len(x.Menus) != 1 {
			t.Fatalf("expected one detail response, got %+v, %v", x.Menus, err)
		}
		return x.Menus[0]
	}
	initial := read()
	p := playbackSetup{testServer: h.testServer}
	for _, source := range before.sources[:24] {
		id, err := accounts.ParseID(source.ETag)
		if err != nil {
			t.Fatal(err)
		}
		p.analyzed(t, library.Version{ID: id}, "remote-h264-aac-mkv")
	}
	status, data := h.call(http.MethodPost, "/Items/"+h.movie+"/PlaybackInfo", auth, map[string]any{"UserId": h.user.ID.String(), "DeviceProfile": p.profile(t, "android-tv-exoplayer")})
	var info playbackInfoResponse
	if status != http.StatusOK || json.Unmarshal(data, &info) != nil || len(info.MediaSources) != 58 {
		t.Fatalf("unnamed playback: HTTP %d, %d sources", status, len(info.MediaSources))
	}
	var tracks int
	for _, s := range info.MediaSources {
		if len(s.MediaStreams) > 0 {
			tracks++
		}
	}
	menu := read()
	if initial.Playback != nil || menu.Playback == nil || menu.Playback.Versions != 58 || tracks != 24 || menu.Playback.WithTracks != tracks || menu.WithTracks != 0 || menu.Versions != 58 {
		t.Fatalf("details %+v, playback %+v, actual tracks %d", menu, menu.Playback, tracks)
	}
}

func TestTVPlaybackCountsIgnoreOtherDevicesAndUnrelatedPlays(t *testing.T) {
	t.Parallel()
	h := &Handler{menus: cache.New[versionPageKey, menuHistory](8, menuLife)}
	user := accounts.User{ID: accounts.ID{1}}
	item := library.Item{ID: accounts.ID{2}, Kind: library.KindEpisode}
	key := versionPageKey{user.ID, item.ID}
	now := time.Now()
	device := accounts.ID{3}
	const app = "Jellyfin for Android TV"
	history := menuHistory{}.add(VersionMenu{App: app, device: device, At: now, Versions: 58}, library.VersionsReady)
	h.menus.Put(key, history)
	send := func(client string, id accounts.ID, viewer accounts.User, age time.Duration, n int) {
		c := caller{Client: client, User: viewer, Device: accounts.Device{ID: id}}
		h.recordTVPlayback(context.WithValue(t.Context(), callerKey{}, c), user, item, make([]MediaSourceInfo, n), now.Add(age))
	}
	send(app, accounts.ID{4}, user, 0, 1)
	send("Moonfin", device, user, 0, 2)
	send(app, device, accounts.User{ID: accounts.ID{5}}, 0, 3)
	send(app, device, user, 3*time.Minute, 4)
	send(app, device, user, -time.Second, 5)
	if m, _ := h.menus.Get(key); m.recent[0].Playback != nil {
		t.Fatalf("unrelated response: %+v", m.recent[0].Playback)
	}
	send(app, device, user, time.Second, 24)
	send(app, device, user, 2*time.Second, 1)
	m, _ := h.menus.Get(key)
	if history.recent[0].Playback != nil || m.recent[0].Playback == nil || m.recent[0].Playback.Versions != 24 || m.expected(app, now) != 58 {
		t.Fatalf("first response: %+v, expected %d", m.recent[0].Playback, m.expected(app, now))
	}
}
