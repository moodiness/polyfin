package playback

import (
	"context"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
)

// hold is the connection to its source a version that holds one (see
// library.Version.HoldsConnection) takes while it plays: a replay
// programme, or a movie or an episode of an Xtream account with a
// connection limit, read as a title's file is, but counted among its
// source's connections as a channel's feed is (see makeRoom). Every
// request of the play holds it; it lingers for liveTimes.grace after the
// last, so that a player between two requests keeps its place.
type hold struct {
	s       *Service
	st      *liveState
	version accounts.ID
	item    accounts.ID
	source  accounts.ID
	opened  opening
	// ready is closed once room was made for the hold, or not: failed
	// then tells why, and the requests that joined it meanwhile fail too.
	ready  chan struct{}
	failed error
	// users counts the requests holding it, and grace ends it once none
	// has for a while; owner is the user whose requests took it, and
	// shared tells that another user's did too. All are guarded by st.mu.
	users  int
	grace  *time.Timer
	owner  accounts.ID
	shared bool
}

func (h *hold) since() opening { return h.opened }

func (h *hold) unread() bool {
	h.st.mu.Lock()
	defer h.st.mu.Unlock()
	return h.users == 0
}

// onlyFor reports whether user alone plays the hold's version, and paused
// it on every device that plays its title (see PausedWhen): a play under
// way is never ended for another stream, nor another user's paused one,
// but a user's own paused movie may be ended for their next stream.
func (h *hold) onlyFor(user accounts.ID) bool {
	h.st.mu.Lock()
	only := user != (accounts.ID{}) && h.owner == user && !h.shared
	h.st.mu.Unlock()
	if !only {
		return false
	}
	paused := h.s.paused.Load()
	return paused != nil && (*paused)(user, h.item)
}

// recorded is true: a hold is not ended for a recording.
func (h *hold) recorded() bool { return true }

// evict ends the hold for another stream of its source. The requests
// still holding it, as a paused player's, are interrupted: what the
// version's source reads through the source cache stops, and fails with
// cause until the version takes a hold again.
func (h *hold) evict(cause error) {
	h.st.mu.Lock()
	held := h.users > 0
	h.dropLocked()
	h.st.mu.Unlock()
	if held {
		h.s.sources.Interrupt(h.version, cause)
	}
}

// dropLocked forgets the hold. h.st.mu is held.
func (h *hold) dropLocked() {
	if h.grace != nil {
		h.grace.Stop()
		h.grace = nil
	}
	if h.st.holds[h.version] == h {
		delete(h.st.holds, h.version)
	}
}

// joinLocked counts the user of a request among the hold's. h.st.mu is
// held.
func (h *hold) joinLocked(user accounts.ID) {
	switch {
	case user == (accounts.ID{}) || user == h.owner:
	case h.owner == (accounts.ID{}):
		h.owner = user
	default:
		h.shared = true
	}
}

// PausedWhen has paused tell whether every device of a user that plays an
// item paused it, as apps report: a stream of that user may then end the
// item's hold (see Hold).
func (s *Service) PausedWhen(paused func(user, item accounts.ID) bool) {
	s.paused.Store(&paused)
}

// replay reports whether a version is a replay programme's, played from
// its provider's archive.
func replay(version library.Version) bool {
	_, ok := iptv.ReplayChannel(version.Origin.ID)
	return version.HoldsConnection && ok
}

// Hold takes one of its source's connections for a play of version until
// release, when the version holds one (see library.Version.HoldsConnection);
// else it does nothing. The requests of the same version share one: those
// that come while room is made for it wait for it, and fail with it. When
// the source's connections are all in use, the feeds and holds no one
// uses are ended, then the oldest channel the same user alone watches, or
// the oldest version the same user alone plays and paused; else it fails
// with ErrSlotsInUse. A version whose hold was ended so is read again
// once it takes one.
func (s *Service) Hold(ctx context.Context, version library.Version) (release func(), err error) {
	if !version.HoldsConnection || version.Origin.Addon == (accounts.ID{}) {
		return func() {}, nil
	}
	st := &s.feeds
	user := userOf(ctx)
	st.mu.Lock()
	if st.holds == nil {
		st.holds = map[accounts.ID]*hold{}
	}
	h := st.holds[version.ID]
	fresh := h == nil
	if fresh {
		h = &hold{s: s, st: st, version: version.ID, item: version.Item, source: version.Origin.Addon, opened: st.openingLocked(),
			ready: make(chan struct{})}
		st.holds[version.ID] = h
	}
	h.users++
	h.joinLocked(user)
	if h.grace != nil {
		h.grace.Stop()
		h.grace = nil
	}
	grace := st.timingLocked().grace
	st.mu.Unlock()
	if fresh {
		_, err = s.makeRoom(ctx, h.source, h, user, false)
		if err == nil {
			s.sources.Resume(version.ID)
		}
		st.mu.Lock()
		if err != nil {
			h.failed = err
			h.dropLocked()
		}
		close(h.ready)
		st.mu.Unlock()
	} else {
		select {
		case <-h.ready:
		case <-ctx.Done():
			err = ctx.Err()
		}
		if err == nil {
			st.mu.Lock()
			err = h.failed
			st.mu.Unlock()
		}
	}
	if err != nil {
		st.mu.Lock()
		h.leaveLocked(grace)
		st.mu.Unlock()
		return nil, err
	}
	released := false
	return func() {
		st.mu.Lock()
		defer st.mu.Unlock()
		if !released {
			released = true
			h.leaveLocked(grace)
		}
	}, nil
}

// leaveLocked ends a request's use of the hold, which is then ended once
// no request used it for grace. h.st.mu is held.
func (h *hold) leaveLocked(grace time.Duration) {
	st := h.st
	if h.users--; h.users == 0 && st.holds[h.version] == h {
		h.grace = time.AfterFunc(grace, func() {
			st.mu.Lock()
			defer st.mu.Unlock()
			if h.users == 0 {
				h.dropLocked()
			}
		})
	}
}
