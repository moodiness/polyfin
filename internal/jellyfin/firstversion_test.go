package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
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
	return len(sources) == 1 && sources[0].Id == h.movie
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
