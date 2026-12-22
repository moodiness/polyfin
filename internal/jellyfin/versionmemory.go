package jellyfin

import (
	"context"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/cache"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
)

// PlaybackInfo may only be a preview. Wait for the same device to report
// progress on the requested version before changing anyone's order.
type pendingVersion struct {
	user, version accounts.ID
	session       string
}

type versionMemory struct {
	// Serialize changes and cache fills so a late report cannot undo a
	// reset. The listing path reads immutable snapshots without this lock.
	mu      sync.Mutex
	choices *cache.Cache[accounts.ID, map[accounts.ID]accounts.ID]
	pending *cache.Cache[chosenKey, pendingVersion]
}

func newVersionMemory() *versionMemory {
	return &versionMemory{
		choices: cache.New[accounts.ID, map[accounts.ID]accounts.ID](1000, 12*time.Hour).
			Sized(16<<20, func(m map[accounts.ID]accounts.ID) int { return 64 + len(m)*64 }),
		pending: cache.New[chosenKey, pendingVersion](maxChosenVersions, 30*time.Minute),
	}
}

func (h *Handler) versionChoices(ctx context.Context, user accounts.ID) (map[accounts.ID]accounts.ID, error) {
	if h.Preferences == nil || user == (accounts.ID{}) {
		return nil, nil
	}
	m := h.versionMemory
	if choices, ok := m.choices.Get(user); ok {
		return choices, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return h.lockedVersionChoices(ctx, user)
}

func (h *Handler) lockedVersionChoices(ctx context.Context, user accounts.ID) (map[accounts.ID]accounts.ID, error) {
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

// RememberVersions reports whether this user opted in.
func (h *Handler) RememberVersions(ctx context.Context, user accounts.ID) (bool, error) {
	choices, err := h.versionChoices(ctx, user)
	return choices != nil, err
}

func (m *versionMemory) forget(user accounts.ID) {
	m.choices.Delete(user)
	m.pending.DeleteFunc(func(_ chosenKey, p pendingVersion) bool { return p.user == user })
}

// SetRememberVersions applies to the signed-in user's devices together.
func (h *Handler) SetRememberVersions(ctx context.Context, user accounts.ID, enabled bool) error {
	m := h.versionMemory
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := h.Preferences.SetRememberVersions(ctx, user, enabled); err != nil {
		return err
	}
	if enabled {
		m.choices.Delete(user)
	} else {
		m.forget(user)
	}
	return nil
}

func (h *Handler) awaitVersion(ctx context.Context, item library.Item, grant playback.Grant, session string, explicit bool) {
	if grant.Device == (accounts.ID{}) || (item.Kind != library.KindMovie && item.Kind != library.KindEpisode) {
		return
	}
	m := h.versionMemory
	key := chosenKey{grant.Device, item.ID}
	m.pending.Delete(key)
	if !explicit || h.Preferences == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if choices, err := h.lockedVersionChoices(ctx, grant.User); err == nil && choices != nil {
		m.pending.Put(key, pendingVersion{grant.User, grant.Version, session})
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
	if current, ok := m.pending.Get(key); !ok || current != p {
		return
	}
	if state.Failed || state.Position <= 0 || state.Paused && event != playbackStopped {
		if state.Failed || event == playbackStopped {
			m.pending.Delete(key)
		}
		return
	}
	if err := h.Preferences.PutVersionChoice(ctx, user, item, p.version); err != nil {
		if ctx.Err() == nil {
			h.Logger.Warn("A version choice could not be saved", "error", err)
		}
		return
	}
	m.choices.Delete(user)
	m.pending.Delete(key)
}
