package playback

import (
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// A user paused an item only when every device of theirs that plays it
// paused it, and one does: another user's pause, or none, is no pause.
func TestAnItemIsPausedOnlyOnEveryDeviceOfItsUser(t *testing.T) {
	t.Parallel()
	alice, bob := accounts.ID{1}, accounts.ID{2}
	tv, phone, tablet := accounts.ID{11}, accounts.ID{12}, accounts.ID{13}
	item := accounts.ID{20}
	s := NewSessions(func() time.Time { return time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC) })
	if s.Paused(alice, item) {
		t.Error("no device: paused")
	}
	s.Start(tablet, bob, PlayState{Item: item, Paused: true})
	if s.Paused(alice, item) {
		t.Error("another user's device paused: paused")
	}
	s.Start(tv, alice, PlayState{Item: item, Paused: true})
	s.Start(phone, alice, PlayState{Item: item})
	if s.Paused(alice, item) {
		t.Error("one device paused, the other playing: paused")
	}
	s.Progress(phone, alice, PlayState{Item: item, Paused: true}, false)
	if !s.Paused(alice, item) {
		t.Error("both devices paused: not paused")
	}
}
