package hls

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

// A user's audio encodings are their own: another user naming the same
// play session gets one of their own. A user keeps audioEncodingsPerUser
// at most, within their share of the audio conversions, the one they
// asked for least recently giving way to a new one; a user whose share is
// taken by conversions streamed whole has nothing to give way, and is
// refused.
func TestAudioEncodingsAreTheirUsersOwn(t *testing.T) {
	t.Parallel()
	m := newFoldersManager(t)
	plan := NewGridPlan(30 * time.Second)
	open := func(context.Context) (Audio, Plan, func(), error) { return Audio{}, plan, func() {}, nil }
	// Asking past the plan's end opens the conversion without FFmpeg.
	ask := func(user, session string) error {
		_, err := m.AudioSegment(t.Context(), AudioKey{User: user, Session: session, Format: TS}, open, plan.Len())
		return err
	}
	kept := func(user, session string) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		_, ok := m.audios[AudioKey{User: user, Session: session, Format: TS}]
		return ok
	}
	for _, user := range []string{"alex", "sam"} {
		if err := ask(user, "shared"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s's encoding: %v", user, err)
		}
	}
	if !kept("alex", "shared") || !kept("sam", "shared") {
		t.Fatal("two users naming one play session share an encoding")
	}
	// A clock set back reads later for alex's first encoding than for the
	// ones he asks for next, and one that moves by ticks, as Windows's,
	// reads the same for them all: the order of his requests, not the
	// clock, tells which gives way.
	m.mu.Lock()
	m.audios[AudioKey{User: "alex", Session: "shared", Format: TS}].used.Store(time.Now().Add(time.Minute).UnixNano())
	m.mu.Unlock()
	_, share := audioConversionsAtOnce()
	most := min(audioEncodingsPerUser, share)
	for i := range most {
		if err := ask("alex", strconv.Itoa(i)); !errors.Is(err, ErrNotFound) {
			t.Fatalf("alex's encoding %d: %v", i, err)
		}
	}
	m.mu.Lock()
	mine := len(m.userAudios("alex"))
	m.mu.Unlock()
	if mine != most || kept("alex", "shared") || !kept("alex", strconv.Itoa(most-1)) || !kept("sam", "shared") {
		t.Errorf("alex keeps %d encodings, the oldest %t, want %d without it, and sam's", mine, kept("alex", "shared"), most)
	}
	for range share {
		if !m.audioPool.take("kim") {
			t.Fatal("a place of kim's share refused")
		}
	}
	if err := ask("kim", "next"); !errors.Is(err, ErrBusy) {
		t.Errorf("an encoding past a share taken whole: %v", err)
	}
}
