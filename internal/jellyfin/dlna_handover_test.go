package jellyfin

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/dlna"
	"github.com/moodiness/polyfin/internal/plays"
)

type delayedDLNAStop struct {
	dlna.Player
	before func()
}

func (p *delayedDLNAStop) StopDLNA(device, user accounts.ID) {
	p.before()
	p.Player.StopDLNA(device, user)
}

// The assignment is committed before the previous viewer's stop reaches
// the player. The TV can start the very same movie for the new viewer in
// between. Each viewer owns a playback, and the late stop ends only one.
func TestDLNAReassignmentTracksTheNewViewerBeforeTheOldStop(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var history []string
	tracker := plays.NewTracker(func(c plays.Change) {
		if c.Kind == plays.Started || c.Kind == plays.Stopped {
			mu.Lock()
			history = append(history, c.Kind+" "+c.Playback.UserName)
			mu.Unlock()
		}
	})
	p := playingOn(t, newProbingServer(t, 10, "ffprobe-not-installed", func(o *Options, _ *pgxpool.Pool) { o.Plays = tracker }))
	p.remuxable(t)
	player := &delayedDLNAStop{Player: p.handler}
	s := shareOverDLNAWithPlayer(t, p.testServer, player)
	s.playbackSetup = p
	s.browse(t, "0", "BrowseDirectChildren", 0, 0)
	s.show(t, s.user)
	s.force(t, takingProfile)
	read := func() {
		t.Helper()
		_, movie := s.movieRes(t)
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, movie, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Range", "bytes=0-63")
		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, r)
		if w.Code != http.StatusPartialContent {
			t.Fatalf("range: %d", w.Code)
		}
	}
	read()
	other := s.testServer.user("other", nil)
	player.before = read
	s.show(t, other)
	if !tracker.Playing(mustID(t, s.movie)) {
		t.Error("the former viewer's stop ended the new viewer's movie")
	}
	p.handler.StopDLNA(s.device(t).ID, other.ID)
	mu.Lock()
	defer mu.Unlock()
	if want := []string{plays.Started + " " + s.user.Name, plays.Stopped + " " + s.user.Name, plays.Started + " " + other.Name, plays.Stopped + " " + other.Name}; !slices.Equal(history, want) {
		t.Errorf("tracked changes %v, want %v", history, want)
	}
}
