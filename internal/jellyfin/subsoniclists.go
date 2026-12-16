package jellyfin

import (
	"context"
	"sync"

	"github.com/moodiness/polyfin/internal/accounts"
)

// subsonicListsAtOnce is how many music lists each user's Subsonic apps
// read at once: album lists, random songs, songs by genre and searches.
// Those of merged or filtered music, or of the user's listens, are read
// from their start (see library.MaxMergedOffset); the others wait for a
// place.
const subsonicListsAtOnce = 2

// userSlots holds each user's places, atOnce of them, for those lists
// or for the guides of IPTV apps (see iptvGuidesAtOnce).
type userSlots struct {
	atOnce int
	mu     sync.Mutex
	users  map[accounts.ID]chan struct{}
}

// take waits for one of user's places, which release gives back.
func (u *userSlots) take(ctx context.Context, user accounts.ID) (release func(), err error) {
	u.mu.Lock()
	slots, ok := u.users[user]
	if !ok {
		if u.users == nil {
			u.users = map[accounts.ID]chan struct{}{}
		}
		slots = make(chan struct{}, u.atOnce)
		u.users[user] = slots
	}
	u.mu.Unlock()
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// subsonicListSlot waits for a place for one of the call's user's lists
// (see subsonicListsAtOnce); false when the request ended first, which
// is answered nothing: its app is gone.
func (h *Handler) subsonicListSlot(c *subsonicCall) (func(), bool) {
	release, err := h.subsonicLists.take(c.context(), c.user.ID)
	if err != nil {
		return nil, false
	}
	return release, true
}
