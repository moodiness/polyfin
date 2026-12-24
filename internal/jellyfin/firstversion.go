package jellyfin

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// Jellyfin apps other than the web player cannot be told of the versions
// that come to a title's page while it is open: one that opens a title
// before any version is known shows the placeholder until it opens the
// title again. Details can join the requests that opening the title
// started (see library.Service.VersionsNow). They ask no further addon.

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
// already, and returns the length of one second for this wait.
func (w *firstVersionWaits) enter(title accounts.ID) (time.Duration, bool) {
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
	return cmp.Or(w.second, time.Second), true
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

// awaitFirstVersion joins the requests already in progress for a movie
// or episode. The web player adds versions as they arrive. Give Moonfin
// and Jellyfin for Android TV up to one second for a pair in the initial
// response, within the configured wait when enabled. After that only the
// first version can hold up the response.
func (h *Handler) awaitFirstVersion(ctx context.Context, user accounts.User, item library.Item, versions []library.Version, complete bool) ([]library.Version, bool) {
	if complete || item.Kind != library.KindMovie && item.Kind != library.KindEpisode {
		return versions, complete
	}
	c := callerFrom(ctx)
	if c.APIKey != nil || webClient(c.Device.Client) || webClient(c.Client) {
		return versions, complete
	}
	seconds := h.Accounts.Settings().FirstVersionWait
	want := 1
	client := strings.TrimSpace(cmp.Or(c.Client, c.Device.Client))
	name, _, _ := strings.Cut(client, " ")
	moonfin := strings.EqualFold(name, "Moonfin")
	if moonfin || strings.EqualFold(client, "Jellyfin for Android TV") || strings.EqualFold(client, "Android TV") {
		want = 2
	} else if seconds == 0 {
		return versions, complete
	}
	ready := func() bool {
		return len(versions) >= want && len(h.offered(ctx, user, item, slices.Clone(versions))) >= want
	}
	if !moonfin && ready() {
		return versions, complete
	}
	second, ok := h.firstVersions.enter(item.ID)
	if !ok {
		return versions, complete
	}
	defer h.firstVersions.leave(item.ID)
	deadline := time.NewTimer(time.Duration(max(seconds, 1)) * second)
	defer deadline.Stop()
	var firstOnly, batch <-chan time.Time
	if want == 2 && seconds > 1 {
		firstOnly = time.After(second)
	}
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
		if !asking {
			return versions, true
		}
		if batch == nil && ready() {
			if !moonfin || want == 1 {
				return versions, false
			}
			// Moonfin keeps the first list until the viewer leaves the page.
			// Collect nearby replies once, within the same one-second limit.
			batch = time.After(second / 5)
		}
		select {
		case <-changed:
		case <-batch:
			return versions, false
		case <-firstOnly:
			want = 1
			batch = nil
		case <-deadline.C:
			return versions, false
		case <-ctx.Done():
			return versions, false
		}
	}
}
