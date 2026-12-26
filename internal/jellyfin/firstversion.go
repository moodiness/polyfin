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

// versionMenuApp is the app whose details need two choices to show a
// version menu. Only the fixed app name is kept in diagnostics.
func versionMenuApp(c caller) string {
	if c.APIKey != nil || webClient(c.Device.Client) || webClient(c.Client) {
		return ""
	}
	client := strings.TrimSpace(cmp.Or(c.Client, c.Device.Client))
	name, _, _ := strings.Cut(client, " ")
	switch {
	case strings.EqualFold(name, "Moonfin"):
		return "Moonfin"
	case strings.EqualFold(client, "Jellyfin for Android TV"), strings.EqualFold(client, "Android TV"):
		return "Jellyfin for Android TV"
	}
	return ""
}

// VersionMenu describes the versions in a TV app's item details before
// any filtering by the app. A placeholder is never a version.
type VersionMenu struct {
	At         time.Time
	App        string
	Versions   int
	WithTracks int
	Pending    bool
	Elapsed    time.Duration
}

const menuLife = 24 * time.Hour

// A burst of incomplete responses can fill all five diagnostic rows.
// Remember the last complete Moonfin count separately until it expires.
// Never keep or restore any file or address from a previous menu.
type menuHistory struct {
	recent []VersionMenu
	count  int
	until  time.Time
}

func (m menuHistory) add(menu VersionMenu) menuHistory {
	// Readers may still be using the previous slice.
	m.recent = append([]VersionMenu{menu}, m.recent[:min(4, len(m.recent))]...)
	if menu.App == "Moonfin" && !menu.Pending {
		m.count, m.until = menu.Versions, menu.At.Add(menuLife)
	}
	return m
}

func (m menuHistory) moonfinChoices(now time.Time) int {
	if now.Before(m.until) {
		return m.count
	}
	return 0
}

// Keep only counts and timing for the last five detail responses. An
// explicit PlaybackInfo request for one version is not a menu refresh.
func (h *Handler) recordVersionMenu(ctx context.Context, user accounts.User, item library.Item, sources []MediaSourceInfo, complete bool, start time.Time) {
	if item.Kind != library.KindMovie && item.Kind != library.KindEpisode || ctx.Err() != nil {
		return
	}
	c := callerFrom(ctx)
	app := versionMenuApp(c)
	if app == "" || c.User.ID != user.ID {
		return
	}
	now := time.Now()
	menu := VersionMenu{At: now, App: app, Versions: len(sources), Pending: !complete, Elapsed: now.Sub(start)}
	for _, source := range sources {
		if len(source.MediaStreams) != 0 {
			menu.WithTracks++
		}
	}
	h.menus.Update(versionPageKey{user.ID, item.ID}, func(kept menuHistory, _ bool) (menuHistory, bool) {
		return kept.add(menu), true
	})
}

// awaitFirstVersion joins the requests already in progress for a movie
// or episode. Give Moonfin and Jellyfin for Android TV up to one second
// for a pair. Only a partial Moonfin refresh with at least two choices
// can wait up to two seconds in total for a previously larger menu.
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
	app := versionMenuApp(c)
	moonfin := app == "Moonfin"
	if app != "" {
		want = 2
	} else if seconds == 0 {
		return versions, complete
	}
	choices := func() int {
		if len(versions) < want {
			return 0
		}
		return len(h.offered(ctx, user, item, slices.Clone(versions)))
	}
	if !moonfin && choices() >= want {
		return versions, complete
	}
	second, ok := h.firstVersions.enter(item.ID)
	if !ok {
		return versions, complete
	}
	defer h.firstVersions.leave(item.ID)
	start := time.Now()
	previous := 0
	if moonfin && c.User.ID == user.ID {
		history, _ := h.menus.Get(versionPageKey{user.ID, item.ID})
		previous = history.moonfinChoices(start)
	}
	deadline := time.NewTimer(time.Duration(max(seconds, 1)) * second)
	defer deadline.Stop()
	var firstOnly <-chan time.Time
	collecting, expired := false, false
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
		if !asking || expired {
			return versions, !asking
		}
		if collecting {
			// A third, slow addon need not delay the restored menu.
			if previous > 0 && len(versions) >= previous && choices() >= previous {
				return versions, false
			}
		} else if offered := choices(); offered >= want {
			if !moonfin || want == 1 {
				return versions, false
			}
			// Moonfin keeps the first list until the viewer leaves the page.
			// Share one window across visits to the same pending lookup.
			window, limit := second/5, second
			if previous > offered {
				window, limit = 2*second, 2*second
			} else {
				previous = 0
			}
			// Start the shared window with only the time still available
			// on this page, including time spent waiting for the pair.
			window = min(window, max(0, time.Until(start.Add(limit))))
			left, asking := h.Library.CollectFor(user, item.ID, window)
			if !asking {
				// The last answer arrived while we counted the choices.
				continue
			}
			left = min(left, time.Until(start.Add(limit)))
			if left <= 0 {
				return versions, false
			}
			collecting = true
			firstOnly = nil
			deadline.Reset(left)
		}
		select {
		case <-changed:
		case <-firstOnly:
			want = 1
		case <-deadline.C:
			// Read once more in case the last answer raced the timer.
			expired = true
		case <-ctx.Done():
			return versions, false
		}
	}
}
