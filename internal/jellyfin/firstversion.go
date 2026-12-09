package jellyfin

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// Jellyfin apps other than the web player cannot be told of the versions
// that come to a title's page while it is open: one that opens a title
// before any version is known shows the placeholder until it opens the
// title again. With Settings.FirstVersionWait on, the details of a movie or
// an episode such an app opens wait for the first version, at most that
// many seconds, joining the requests to its addons that opening it started
// (see library.Service.VersionsNow).

// maxFirstVersionWaits bounds the details waiting for a title's first
// version at once, over every title and user: past it, details answer at
// once, with what is known.
const maxFirstVersionWaits = 8

// firstVersionWaits are the details waiting for a title's first version,
// by title, each title's waits woken together as its versions change (see
// versionsChanged). Its zero value is ready.
type firstVersionWaits struct {
	mu      sync.Mutex
	waiting int
	titles  map[accounts.ID]*titleWaits
	// second is the unit of Settings.FirstVersionWait: a second, but in
	// tests.
	second time.Duration
}

// titleWaits are the waits for one title: how many, and what is closed at
// the title's next change.
type titleWaits struct {
	waits   int
	changed chan struct{}
}

// enter records a wait for title, unless maxFirstVersionWaits wait
// already, and returns how long a wait of seconds lasts.
func (w *firstVersionWaits) enter(title accounts.ID, seconds int) (time.Duration, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.waiting >= maxFirstVersionWaits {
		return 0, false
	}
	if w.titles == nil {
		w.titles = map[accounts.ID]*titleWaits{}
	}
	waits := w.titles[title]
	if waits == nil {
		waits = &titleWaits{changed: make(chan struct{})}
		w.titles[title] = waits
	}
	waits.waits++
	w.waiting++
	second := w.second
	if second == 0 {
		second = time.Second
	}
	return time.Duration(seconds) * second, true
}

// leave ends a wait for title that enter recorded.
func (w *firstVersionWaits) leave(title accounts.ID) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.waiting--
	waits := w.titles[title]
	waits.waits--
	if waits.waits == 0 {
		delete(w.titles, title)
	}
}

// next is what is closed at title's next change, while a wait for it is
// recorded.
func (w *firstVersionWaits) next(title accounts.ID) <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.titles[title].changed
}

// changed wakes the waits for title, if any.
func (w *firstVersionWaits) changed(title accounts.ID) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if waits := w.titles[title]; waits != nil {
		close(waits.changed)
		waits.changed = make(chan struct{})
	}
}

// waitsForFirstVersion reports whether the details of item, asked by the
// request's caller, may wait for its first version: with
// Settings.FirstVersionWait on, for a movie or an episode, asked by a
// signed-in app other than the web player, which adds versions to the
// page as they come (see VersionProgress). A request made with an API key
// answers at once.
func (h *Handler) waitsForFirstVersion(ctx context.Context, item library.Item) (int, bool) {
	seconds := h.Accounts.Settings().FirstVersionWait
	if seconds == 0 || item.Kind != library.KindMovie && item.Kind != library.KindEpisode {
		return 0, false
	}
	c := callerFrom(ctx)
	return seconds, c.APIKey == nil && !webClient(c.Device.Client) && !webClient(c.Client)
}

// awaitFirstVersion waits, for the details of item, for its first version
// the user is offered, when none of versions, those known when they
// opened, is offered and addons are still asked for it (see
// library.Service.Asking): until one is offered, every addon asked
// answered without one, the request ends, or the wait the settings give
// ends. It returns the versions then known, and whether no addon is still
// asked. The requests to the addons go on whatever ends the wait.
func (h *Handler) awaitFirstVersion(ctx context.Context, user accounts.User, item library.Item, versions []library.Version, complete bool) ([]library.Version, bool) {
	seconds, ok := h.waitsForFirstVersion(ctx, item)
	if !ok || complete || len(h.offered(ctx, user, item, slices.Clone(versions))) > 0 {
		return versions, complete
	}
	wait, ok := h.firstVersions.enter(item.ID, seconds)
	if !ok {
		return versions, complete
	}
	defer h.firstVersions.leave(item.ID)
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		// Taken before the versions are read, so that a change while they
		// are read wakes the wait.
		changed := h.firstVersions.next(item.ID)
		asking := h.Library.Asking(user, item.ID)
		// The page followed may have been dropped, among many: the versions
		// known are then listed again, asking no addon.
		if _, known, followed := h.Library.FollowedProgress(ctx, user, item.ID); followed {
			versions = known
		} else if known, err := h.Library.KnownVersions(ctx, user, item.ID); err == nil {
			versions = known
		}
		if !asking || len(h.offered(ctx, user, item, slices.Clone(versions))) > 0 {
			return versions, !asking
		}
		select {
		case <-changed:
		case <-deadline.C:
			return versions, false
		case <-ctx.Done():
			return versions, false
		}
	}
}
