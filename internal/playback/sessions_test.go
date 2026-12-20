package playback

import (
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// A progress report without a position advances the displayed clock
// while playing, but must not overwrite the resume point of an idle app.
func TestProgressWithoutAPositionKeepsTheResumePoint(t *testing.T) {
	t.Parallel()
	now := time.Now()
	s := NewSessions(func() time.Time { return now })
	device, user, item := accounts.ID{1}, accounts.ID{2}, accounts.ID{3}
	s.Progress(device, user, PlayState{Item: item, Position: time.Minute}, true)
	now = now.Add(5 * time.Second)
	s.Progress(device, user, PlayState{Paused: true}, false)
	now = now.Add(time.Minute)
	s.Progress(device, user, PlayState{}, false)
	now = now.Add(2 * time.Second)
	if playing, ok := s.Playing(device); !ok || playing.Position != 67*time.Second {
		t.Errorf("after resuming: position %v, want 67s", playing.Position)
	}
	if idle := s.Idle(time.Second)[device]; idle.Position != time.Minute || idle.Reported != time.Minute {
		t.Errorf("idle resume point %v, last reported %v, want 1m", idle.Position, idle.Reported)
	}
	s.Progress(device, user, PlayState{}, true)
	if playing, ok := s.Playing(device); !ok || playing.Position != 0 || playing.Reported != 0 {
		t.Errorf("after seeking to zero: %+v", playing)
	}
}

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
