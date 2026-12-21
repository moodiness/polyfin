package admin

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/forwarded"
	"github.com/moodiness/polyfin/internal/taste"
)

const familySize = 6

// A family is a temporary opt-in group. Nothing about its members goes
// into the database or a URL. Only the creator can retrieve the code.
type familyRoom struct {
	code     string
	revision string
	expires  time.Time
	members  []accounts.ID // creator first
}

type familyRooms struct {
	mu     sync.Mutex
	byCode map[string]*familyRoom
	byUser map[accounts.ID]*familyRoom
}

func (f *familyRooms) close(room *familyRoom) {
	for _, id := range room.members {
		delete(f.byUser, id)
	}
	delete(f.byCode, room.code)
}

func (f *familyRooms) current(user accounts.ID, now time.Time) *familyRoom {
	room := f.byUser[user]
	if room != nil && !now.Before(room.expires) {
		f.close(room)
		return nil
	}
	return room
}

func (f *familyRooms) join(user accounts.ID, code string, now time.Time) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.byUser == nil {
		f.byUser = make(map[accounts.ID]*familyRoom)
		f.byCode = make(map[string]*familyRoom)
	}
	if f.current(user, now) != nil {
		return "family_joined"
	}
	var room *familyRoom
	if code == "" {
		for _, previous := range f.byCode {
			if !now.Before(previous.expires) {
				f.close(previous)
			}
		}
		for {
			code = strings.ToUpper(rand.Text()[:12])
			if f.byCode[code] == nil {
				break
			}
		}
		room = &familyRoom{code: code, expires: now.Add(2 * time.Hour)}
		f.byCode[code] = room
	} else {
		room = f.byCode[code]
		if room == nil || !now.Before(room.expires) || len(room.members) >= familySize {
			return "family_unavailable"
		}
	}
	room.members = append(room.members, user)
	room.revision = rand.Text()
	f.byUser[user] = room
	return ""
}

func (f *familyRooms) leave(user accounts.ID, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	room := f.current(user, now)
	if room == nil {
		return
	}
	if user == room.members[0] {
		f.close(room)
		return
	}
	delete(f.byUser, user)
	i := slices.Index(room.members, user)
	room.members = slices.Delete(room.members, i, i+1)
	room.revision = rand.Text()
}

// Keep the lock only while taking a snapshot, never while reading a
// catalog. Every change of membership invalidates outstanding picks.
func (f *familyRooms) snapshot(user accounts.ID, now time.Time) familyRoom {
	f.mu.Lock()
	defer f.mu.Unlock()
	if room := f.current(user, now); room != nil {
		copy := *room
		copy.members = slices.Clone(room.members)
		if user != room.members[0] {
			copy.code = ""
		}
		return copy
	}
	return familyRoom{}
}

func (h *handler) familyStatus(w http.ResponseWriter, r *http.Request) {
	room := h.family.snapshot(sessionFrom(r.Context()).User.ID, h.now())
	if len(room.members) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"room": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": map[string]any{"code": room.code, "members": len(room.members), "expires": room.expires, "revision": room.revision}})
}

func (h *handler) joinFamily(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Create bool   `json:"create"`
		Code   string `json:"code"`
	}
	if !decode(w, r, &body) {
		return
	}
	code := strings.ToUpper(strings.TrimSpace(body.Code))
	if (code == "") != body.Create {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if reason := h.family.join(sessionFrom(r.Context()).User.ID, code, h.now()); reason != "" {
		writeError(w, http.StatusConflict, reason)
		return
	}
	h.familyStatus(w, r)
}

func (h *handler) leaveFamily(w http.ResponseWriter, r *http.Request) {
	h.family.leave(sessionFrom(r.Context()).User.ID, h.now())
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) familyPicks(w http.ResponseWriter, r *http.Request) {
	caller := sessionFrom(r.Context()).User
	room := h.family.snapshot(caller.ID, h.now())
	if len(room.members) < 2 || h.Discovery == nil {
		writeError(w, http.StatusConflict, "family_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	viewers := make([]taste.Viewer, len(room.members))
	local := forwarded.InLocalNetwork(r)
	for i, id := range room.members {
		user, err := h.Accounts.User(ctx, id)
		if err != nil && !errors.Is(err, accounts.ErrNotFound) {
			h.internalError(w, r, err)
			return
		}
		if err != nil || user.IsDisabled || user.Ended(h.now()) || !user.AllowedFrom(local) || !user.IsAdministrator && !user.AllowedAt(h.now()) {
			writeError(w, http.StatusConflict, "family_member_unavailable")
			return
		}
		viewer := &viewers[i]
		viewer.Items, err = h.Discovery.FamilyCandidates(ctx, user)
		if err == nil && h.Taste != nil {
			viewer.Profile, err = h.Taste.Profile(ctx, id)
		}
		if err != nil {
			h.internalError(w, r, err)
			return
		}
	}
	self := slices.Index(room.members, caller.ID)
	viewers[0], viewers[self] = viewers[self], viewers[0]
	items := []*liveItemJSON{}
	for _, item := range taste.Together(viewers, 12) {
		items = append(items, newLiveItemJSON(item))
	}
	if h.family.snapshot(caller.ID, h.now()).revision != room.revision {
		writeError(w, http.StatusConflict, "family_changed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revision": room.revision, "items": items})
}
