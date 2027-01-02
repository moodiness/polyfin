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
	case strings.EqualFold(client, "Jellyfin for Android TV"), strings.EqualFold(client, "Jellyfin Android TV"),
		strings.EqualFold(client, "Android TV"):
		return "Jellyfin for Android TV"
	}
	return ""
}

// VersionMenu describes the versions in a TV app's item details before
// any filtering by the app. A placeholder is never a version.
type VersionMenu struct {
	At               time.Time
	App              string
	Versions         int
	WithTracks       int
	Pending          bool
	Incomplete       bool // A source did not return a fresh list and none is still answering.
	Elapsed          time.Duration
	PreviousVersions int    // Last complete count for this app, if any.
	Remembered       string // Position of the saved choice, without its identity.
	Playback         *PlaybackCounts
	device           accounts.ID // Correlate requests in memory only.
}

// PlaybackCounts describes the first full PlaybackInfo reply following
// a TV details request. Apps can omit versions without any tracks.
type PlaybackCounts struct {
	Versions   int `json:"versions"`
	WithTracks int `json:"withTracks"`
}

const menuLife = 24 * time.Hour

type menuSize struct {
	count int
	until time.Time
}

// Keep a complete count per app even if five partial responses displace
// it from the diagnostics. Never keep files or URLs from an earlier menu.
type menuHistory struct {
	recent             []VersionMenu
	moonfin, androidTV menuSize
}

func (m menuHistory) add(menu VersionMenu, state library.VersionState) menuHistory {
	menu.Pending = state == library.VersionsPending
	menu.Incomplete = state == library.VersionsIncomplete
	menu.PreviousVersions = m.expected(menu.App, menu.At)
	// Readers may still be using the previous slice.
	m.recent = append([]VersionMenu{menu}, m.recent[:min(4, len(m.recent))]...)
	if state == library.VersionsReady {
		size := menuSize{menu.Versions, menu.At.Add(menuLife)}
		switch menu.App {
		case "Moonfin":
			m.moonfin = size
		case "Jellyfin for Android TV":
			m.androidTV = size
		}
	}
	return m
}

func (m menuHistory) expected(app string, now time.Time) int {
	var size menuSize
	switch app {
	case "Moonfin":
		size = m.moonfin
	case "Jellyfin for Android TV":
		size = m.androidTV
	}
	if now.Before(size.until) {
		return size.count
	}
	return 0
}

// A TV can already have a large menu while one source is still answering
// or failed. Use the choices it received as a lower bound on a refresh,
// without calling that first list complete in diagnostics. A newer
// complete list supersedes every older response, even if it is empty.
func (m menuHistory) refreshCount(app string, now time.Time) int {
	count := m.expected(app, now)
	for _, menu := range m.recent {
		if menu.App != app {
			continue
		}
		if !menu.Pending && !menu.Incomplete || !now.Before(menu.At.Add(menuLife)) {
			break
		}
		count = max(count, menu.Versions)
		if menu.Playback != nil {
			count = max(count, menu.Playback.Versions)
		}
	}
	return count
}

// Keep a summary of the last five detail responses. A PlaybackInfo
// request for one version is not a menu refresh.
func (h *Handler) recordVersionMenu(ctx context.Context, user accounts.User, item library.Item, sources []MediaSourceInfo, state library.VersionState, start time.Time) {
	if item.Kind != library.KindMovie && item.Kind != library.KindEpisode || ctx.Err() != nil {
		return
	}
	c := callerFrom(ctx)
	app := versionMenuApp(c)
	if app == "" || c.User.ID != user.ID {
		return
	}
	choices, err := h.versionChoices(ctx, user.ID)
	if ctx.Err() != nil {
		return
	}
	now := time.Now()
	menu := VersionMenu{At: now, App: app, Versions: len(sources), Elapsed: now.Sub(start), device: c.Device.ID}
	var remembered string
	if id, ok := choices.ByItem[item.ID]; err == nil && ok {
		remembered = id.String()
		menu.Remembered = "missing"
	}
	for i := range sources {
		if len(sources[i].MediaStreams) != 0 {
			menu.WithTracks++
		}
		// Id can be the title alias. ETag always identifies the file.
		if menu.Remembered == "missing" && sources[i].ETag == remembered {
			menu.Remembered = "later"
			if i == 0 {
				menu.Remembered = "first"
			}
		}
	}
	h.menus.Update(versionPageKey{user.ID, item.ID}, func(kept menuHistory, _ bool) (menuHistory, bool) {
		return kept.add(menu, state), true
	})
}

// A TV may ask for PlaybackInfo to replace a placeholder. Keep both
// counts without treating a play as a new menu.
func (h *Handler) recordTVPlayback(ctx context.Context, user accounts.User, item library.Item, sources []MediaSourceInfo, arrived time.Time) {
	c := callerFrom(ctx)
	app := versionMenuApp(c)
	if app == "" || c.User.ID != user.ID || c.Device.ID == (accounts.ID{}) || ctx.Err() != nil ||
		(item.Kind != library.KindMovie && item.Kind != library.KindEpisode) {
		return
	}
	counts := PlaybackCounts{Versions: len(sources)}
	for i := range sources {
		if len(sources[i].MediaStreams) > 0 {
			counts.WithTracks++
		}
	}
	h.menus.Update(versionPageKey{user.ID, item.ID}, func(kept menuHistory, _ bool) (menuHistory, bool) {
		for i, menu := range kept.recent {
			if menu.App != app || menu.device != c.Device.ID {
				continue
			}
			// A later opening has its own reply. Never attach a slow
			// response to it, or fall back to an older visit.
			if age := arrived.Sub(menu.At); age < 0 || age > 2*time.Minute || menu.Playback != nil {
				break
			}
			kept.recent = slices.Clone(kept.recent)
			kept.recent[i].Playback = &counts
			return kept, true
		}
		return kept, false
	})
}

// A remembered file can be missing even when a different source supplied
// enough new choices to match the old count. A file already returned but
// filtered out won't become eligible by waiting for another source.
type menuTarget struct {
	count  int
	chosen accounts.ID
}

func (h *Handler) previousMenu(ctx context.Context, user, item accounts.ID, app string) menuTarget {
	history, _ := h.menus.Get(versionPageKey{user, item})
	target := menuTarget{count: history.refreshCount(app, time.Now())}
	if choices, err := h.versionChoices(ctx, user); err == nil {
		target.chosen = choices.ByItem[item]
	}
	return target
}

// Check the same priorities as preferredFirst. Only an exact personal
// choice can justify waiting, never a guess about a series.
func (h *Handler) missingFromMenu(ctx context.Context, user accounts.User, item accounts.ID, target menuTarget, known, offered []library.Version) bool {
	if len(offered) < target.count {
		return true
	}
	if target.chosen == (accounts.ID{}) || len(offered) == 0 || user.LocalFirst && offered[0].LocalFolder {
		return false
	}
	if slices.ContainsFunc(known, func(v library.Version) bool { return v.ID == target.chosen }) {
		return false
	}
	pin, pinned := h.Library.PinnedVersion(ctx, item)
	return !pinned || !pin.Pins(offered[0])
}

// awaitFirstVersion joins only requests already in progress. Give TV apps
// a second for a pair. A partial menu can wait longer for a known choice
// or a previously larger menu, sharing the deadline across repeat visits.
func (h *Handler) awaitFirstVersion(ctx context.Context, user accounts.User, item library.Item, versions []library.Version, state library.VersionState) ([]library.Version, library.VersionState) {
	if state != library.VersionsPending || item.Kind != library.KindMovie && item.Kind != library.KindEpisode {
		return versions, state
	}
	c := callerFrom(ctx)
	if c.APIKey != nil || webClient(c.Device.Client) || webClient(c.Client) {
		return versions, state
	}
	seconds := h.Accounts.Settings().FirstVersionWait
	want := 1
	app := versionMenuApp(c)
	var target menuTarget
	if app != "" {
		want = 2
		if c.User.ID == user.ID {
			target = h.previousMenu(ctx, user.ID, item.ID, app)
		}
	} else if seconds == 0 {
		return versions, state
	}
	choices := func() []library.Version {
		if len(versions) < want && target == (menuTarget{}) {
			return nil
		}
		return h.offered(ctx, user, item, slices.Clone(versions))
	}
	if app != "Moonfin" && target == (menuTarget{}) && len(choices()) >= want {
		return versions, state
	}
	second, ok := h.firstVersions.enter(item.ID)
	if !ok {
		return versions, state
	}
	defer h.firstVersions.leave(item.ID)
	start := time.Now()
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
		if known, fresh, err := h.Library.MenuVersions(ctx, user, item.ID); err == nil {
			versions = known
			if fresh {
				return versions, library.VersionsReady
			}
		}
		if !asking {
			// A failure ends this wait without confirming a smaller menu.
			return versions, library.VersionsIncomplete
		}
		if expired {
			return versions, state
		}
		var offered []library.Version
		if !collecting || target != (menuTarget{}) && len(versions) >= target.count {
			offered = choices()
		}
		// On a refresh all sources may be slow. Give a previously visible
		// menu the same shared window even before its first reply. Keep
		// a longer configured wait for the first choice intact.
		restore := target.count >= 2 && seconds <= 3 && len(offered) == 0 ||
			len(offered) > 0 && h.missingFromMenu(ctx, user, item.ID, target, versions, offered)
		if collecting {
			// A third, slow addon need not delay the restored menu.
			if len(offered) > 0 && !restore {
				return versions, state
			}
		} else if restore || len(offered) >= want {
			if !restore && (app != "Moonfin" || want == 1) {
				return versions, state
			}
			// A short first visit in Moonfin can overlap a refresh on
			// Android TV. Share the lookups but keep both time limits.
			// Time already spent waiting for a pair counts toward each.
			limits := library.MenuDeadlines{Batch: start.Add(second), Restore: start.Add(3 * second)}
			// Joining an empty refresh shares its deadline, but the
			// short Moonfin batch starts only with actual choices.
			if batch := time.Now().Add(second / 5); len(offered) > 0 && batch.Before(limits.Batch) {
				limits.Batch = batch
			}
			shared, asking := h.Library.CollectUntil(user, item.ID, limits)
			if !asking {
				// The last answer arrived while we counted the choices.
				continue
			}
			left := min(time.Until(limits.Restore), time.Until(shared.Restore))
			if !restore {
				target = menuTarget{}
				left = min(time.Until(limits.Batch), time.Until(shared.Batch))
			}
			if left <= 0 {
				return versions, state
			}
			collecting = len(offered) > 0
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
			return versions, state
		}
	}
}
