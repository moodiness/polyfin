package jellyfin

import (
	"context"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/cache"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/preferences"
)

// PlaybackInfo may only be a preview. Wait for the same device to report
// progress on the requested version before changing anyone's order.
type pendingVersion struct {
	user, version accounts.ID
	session       string
	vote          preferences.SeriesGroup
}

type versionMemory struct {
	// Serialize changes and cache fills so a late report cannot undo a
	// reset. The listing path reads immutable snapshots without this lock.
	mu      sync.Mutex
	choices *cache.Cache[accounts.ID, preferences.VersionChoices]
	pending *cache.Cache[chosenKey, pendingVersion]
}

func newVersionMemory() *versionMemory {
	return &versionMemory{
		choices: cache.New[accounts.ID, preferences.VersionChoices](1000, 12*time.Hour).
			Sized(16<<20, func(m preferences.VersionChoices) int { return 64 + (len(m.ByItem)+len(m.BySeries))*64 }),
		pending: cache.New[chosenKey, pendingVersion](maxChosenVersions, 30*time.Minute),
	}
}

func (h *Handler) versionChoices(ctx context.Context, user accounts.ID) (preferences.VersionChoices, error) {
	if h.Preferences == nil || user == (accounts.ID{}) {
		return preferences.VersionChoices{}, nil
	}
	m := h.versionMemory
	if choices, ok := m.choices.Get(user); ok {
		return choices, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return h.lockedVersionChoices(ctx, user)
}

func (h *Handler) lockedVersionChoices(ctx context.Context, user accounts.ID) (preferences.VersionChoices, error) {
	m := h.versionMemory
	if choices, ok := m.choices.Get(user); ok {
		return choices, nil
	}
	choices, err := h.Preferences.VersionChoices(ctx, user)
	if err == nil {
		m.choices.Put(user, choices)
	}
	return choices, err
}

// personalVersion finds the first matching file in the existing order.
// Only episodes without an exact choice inherit a group. A missing exact
// choice leaves the usual order in place.
func (h *Handler) personalVersion(ctx context.Context, user accounts.User, versions []library.Version) int {
	choices, err := h.versionChoices(ctx, user.ID)
	if err != nil {
		return -1
	}
	id, exact := choices.ByItem[versions[0].Item]
	group, learned := choices.BySeries[versions[0].SeriesID]
	if !exact && !learned {
		return -1
	}
	local := user.LocalFirst && versions[0].LocalFolder
	for i := range versions {
		v := &versions[i]
		if local && !v.LocalFolder {
			continue
		}
		if (exact && v.ID == id) || (!exact && v.ReleaseGroupID() == group) {
			return i
		}
	}
	return -1
}

// VersionSettings reports which choices the viewer wants to remember.
func (h *Handler) VersionSettings(ctx context.Context, user accounts.ID) (preferences.VersionSettings, error) {
	choices, err := h.versionChoices(ctx, user)
	return choices.Settings(), err
}

func (m *versionMemory) forget(user accounts.ID) {
	m.choices.Delete(user)
	m.pending.DeleteFunc(func(_ chosenKey, p pendingVersion) bool { return p.user == user })
}

// SetVersionSettings applies to the signed-in user's devices together.
func (h *Handler) SetVersionSettings(ctx context.Context, user accounts.ID, enabled bool, groups *bool) (preferences.VersionSettings, error) {
	m := h.versionMemory
	m.mu.Lock()
	defer m.mu.Unlock()
	settings, err := h.Preferences.SetVersionSettings(ctx, user, enabled, groups)
	if err != nil {
		return preferences.VersionSettings{}, err
	}
	if !settings.Enabled {
		m.forget(user)
	} else {
		m.choices.Delete(user)
		if !settings.SeriesGroups {
			// A pending play may still confirm an exact choice, but must
			// never restore a vote if the viewer opts back in.
			m.pending.ChangeFunc(func(_ chosenKey, p pendingVersion) (pendingVersion, bool) {
				p.vote = preferences.SeriesGroup{}
				return p, p.user == user
			})
		}
	}
	return settings, nil
}

func (h *Handler) awaitVersion(ctx context.Context, item library.Item, grant playback.Grant, session string, selection *library.Version) {
	if grant.Device == (accounts.ID{}) || (item.Kind != library.KindMovie && item.Kind != library.KindEpisode) {
		return
	}
	m := h.versionMemory
	key := chosenKey{grant.Device, item.ID}
	m.pending.Delete(key)
	if selection == nil || h.Preferences == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if choices, err := h.lockedVersionChoices(ctx, grant.User); err == nil && choices.ByItem != nil {
		p := pendingVersion{user: grant.User, version: grant.Version, session: session}
		if choices.BySeries != nil && item.Kind == library.KindEpisode {
			p.vote = preferences.SeriesGroup{Series: selection.SeriesID, Group: selection.ReleaseGroupID()}
		}
		m.pending.Put(key, p)
	}
}

func (h *Handler) confirmVersion(ctx context.Context, user, device, item accounts.ID, event playbackEvent, state playback.PlayState, playing playback.NowPlaying) {
	m := h.versionMemory
	key := chosenKey{device, item}
	p, ok := m.pending.Get(key)
	if !ok || p.user != user || event == playbackStarted {
		return
	}
	// Some players identify the file only at start. Carry that identity
	// forward for reports on the same play from the same user and device.
	session, source := state.PlaySessionID, state.MediaSourceID
	if session == "" && playing.User == user && playing.Item == item {
		session = playing.PlaySessionID
		if source == "" {
			source = playing.MediaSourceID
		}
	}
	// Some players omit the session when playing a file directly. Require
	// the exact source in that case, never the first-version item alias.
	id, err := accounts.ParseID(source)
	if session == "" {
		if err != nil || id != p.version {
			return
		}
	} else if session != p.session || (source != "" && id != p.version && id != item) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.pending.Get(key)
	if !ok || current.user != p.user || current.version != p.version || current.session != p.session {
		return
	}
	if state.Failed || state.Position <= 0 || state.Paused && event != playbackStopped {
		if state.Failed || event == playbackStopped {
			m.pending.Delete(key)
		}
		return
	}
	if err := h.Preferences.PutVersionChoice(ctx, user, item, p.version, current.vote); err != nil {
		if ctx.Err() == nil {
			h.Logger.Warn("A version choice could not be saved", "error", err)
		}
		return
	}
	m.choices.Delete(user)
	m.pending.Delete(key)
}
