package plays

import (
	"crypto/sha256"
	"maps"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/logs"
)

// Attempts are a short, in-memory diagnostic log of PlaybackInfo requests.
// An app may ask for one without playing, and a failed start has no playback
// history entry. Neither belongs in hours watched or listen counts.
const (
	AttemptLimit = 512
	AttemptLife  = 24 * time.Hour
)

// Attempt describes one preparation and the evidence of playback observed
// afterwards. The app can report before the server sees any media request,
// or fetch directly from the source. Neither timestamp implies the other.
type Attempt struct {
	ID                                                uint64
	User, Device, Item                                accounts.ID
	Name, App, DeviceName, Source                     string
	Started                                           time.Time
	Lookup, Sources, Selection, Analysis, Preparation time.Duration
	Tries                                             int
	Delivery, Reasons, Failure                        string
	FirstByte, Reported, Stopped                      time.Time
	MediaWait                                         time.Duration
	Local, Switched, HasVersions                      bool
}

type attemptKey struct{ device, item accounts.ID }

type attemptEntry struct {
	Attempt
	session [sha256.Size]byte
	sources *AttemptSources
	peak    int64
	sent    [5]int64
	samples int
	sampled time.Time
	// Kept inside the diagnostic ring only. A playback report for the
	// item alone cannot tell which of its versions the device played.
	version    accounts.ID
	progressed bool
}

// The ring and both indexes are bounded together. A delayed segment or
// report for an old session must never update a retry of the same title.
type attempts struct {
	mu        sync.Mutex
	next      uint64
	ring      [AttemptLimit]*attemptEntry
	bySession map[[sha256.Size]byte]*attemptEntry
	byDevice  map[attemptKey]*attemptEntry
}

// RecordAttempt stores no URLs, grants, request bodies or raw errors. A
// session is itself a credential, so keep only its digest for correlation.
func (h *History) RecordAttempt(a Attempt, session string) {
	h.RecordSourceAttempt(a, session, AttemptSources{})
}

// RecordSourceAttempt associates source observations with this request
// without exposing any source identifier through Attempts.
func (h *History) RecordSourceAttempt(a Attempt, session string, sources AttemptSources) {
	if !h.settings().PlaybackHistory || a.User == (accounts.ID{}) {
		return
	}
	a.Name = clip(logs.Redact(a.Name))
	a.App = clip(logs.Redact(a.App))
	a.DeviceName = clip(logs.Redact(a.DeviceName))
	a.Source = clip(logs.Redact(a.Source))
	a.Reasons = clip(a.Reasons)
	e := &attemptEntry{Attempt: a, version: sources.Version}
	if sources.Chosen != (SourceKey{}) || len(sources.Missed) > 0 {
		sources.Missed = maps.Clone(sources.Missed)
		e.sources = &sources
	}
	if session != "" {
		e.session = sha256.Sum256([]byte(session))
	}
	s := &h.attempts
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bySession == nil {
		s.bySession = make(map[[sha256.Size]byte]*attemptEntry)
		s.byDevice = make(map[attemptKey]*attemptEntry)
	}
	slot := s.next % AttemptLimit
	s.remove(slot)
	s.next++
	e.ID = s.next
	s.ring[slot] = e
	if session != "" {
		s.bySession[e.session] = e
	}
	if a.Device != (accounts.ID{}) {
		s.byDevice[attemptKey{a.Device, a.Item}] = e
	}
}

// remove unlinks a slot and only those indexes that still point at it.
// The same device may already have retried the same title.
func (s *attempts) remove(slot uint64) {
	old := s.ring[slot]
	if old == nil {
		return
	}
	s.ring[slot] = nil
	if s.bySession[old.session] == old {
		delete(s.bySession, old.session)
	}
	if key := (attemptKey{old.Device, old.Item}); s.byDevice[key] == old {
		delete(s.byDevice, key)
	}
}

func (s *attempts) sweep(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.ring {
		if a != nil && now.Sub(a.Started) > AttemptLife {
			s.remove(uint64(i))
		}
	}
}

// Attempts returns copies, newest preparations first. An administrator
// may filter by user. Deleted users are removed from the view by the API.
func (h *History) Attempts(user *accounts.ID) []Attempt {
	if !h.settings().PlaybackHistory {
		return nil
	}
	cutoff := h.now().Add(-AttemptLife)
	s := &h.attempts
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := make([]Attempt, 0, min(s.next, AttemptLimit))
	for i := uint64(0); i < min(s.next, AttemptLimit); i++ {
		a := s.ring[(s.next-1-i)%AttemptLimit]
		if a != nil && !a.Started.Before(cutoff) && (user == nil || *user == a.User) {
			rows = append(rows, a.Attempt)
		}
	}
	return rows
}

// find is called with mu held. Only when the app omitted the session
// entirely may the device and title stand in for it.
func (s *attempts) find(session string, device, item accounts.ID, at time.Time) *attemptEntry {
	var e *attemptEntry
	if session != "" {
		e = s.bySession[sha256.Sum256([]byte(session))]
	} else if device != (accounts.ID{}) {
		e = s.byDevice[attemptKey{device, item}]
	}
	if e == nil || e.Failure != "" || !e.Stopped.IsZero() || at.Before(e.Started) || at.Sub(e.Started) > AttemptLife {
		return nil
	}
	if device != (accounts.ID{}) && device != e.Device || item != (accounts.ID{}) && item != e.Item {
		return nil
	}
	return e
}

// MediaStarted counts the first successful media body write only. The
// request wait is separate from the time the app spent before fetching it.
func (h *History) MediaStarted(session string, device, item accounts.ID, requested time.Time) {
	if !h.settings().PlaybackHistory {
		return
	}
	now := h.now()
	s := &h.attempts
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.find(session, device, item, requested)
	if e == nil || !e.FirstByte.IsZero() {
		return
	}
	e.FirstByte = now
	e.MediaWait = max(0, now.Sub(requested))
}

// The source failing and the app reporting a failed stop are different
// evidence. Both end the attempt without implying playback started.
const (
	ReportFailure    = -1
	ReportFailedStop = -2
	// ReportAdvancing is a non-paused report past the last known position.
	ReportAdvancing = -3
)

// ReportAttempt updates the same attempt on a start, progress, stop or
// stream error. A stop alone does not confirm that playback ever started.
func (h *History) ReportAttempt(session string, user, device, item accounts.ID, event int, switched bool, received func(accounts.ID) float64) {
	if !h.settings().PlaybackHistory {
		return
	}
	now := h.now()
	s := &h.attempts
	s.mu.Lock()
	e := s.find(session, device, item, now)
	if e == nil || e.User != user {
		s.mu.Unlock()
		return
	}
	e.Switched = e.Switched || switched
	if event == ReportAdvancing {
		if session != "" {
			e.progressed = true
		}
		event = ReportProgress
	}
	switch event {
	case ReportFailure:
		e.Failure = FailedStream
		e.Stopped = now
	case ReportFailedStop:
		e.Failure = "app_error"
		e.Stopped = now
	case ReportStop:
		e.Stopped = now
	case ReportStart, ReportProgress:
		if e.Reported.IsZero() {
			e.Reported = now
		}
	}
	// The meter has its own lock. Never read it under the history lock.
	if received == nil || e.sources == nil || e.sources.Chosen == (SourceKey{}) || e.sources.Version == (accounts.ID{}) || e.Switched || event != ReportProgress {
		s.mu.Unlock()
		return
	}
	version := e.sources.Version
	s.mu.Unlock()
	if rate := int64(received(version)); rate > 0 {
		s.mu.Lock()
		e.peak = max(e.peak, rate)
		s.mu.Unlock()
	}
}

// PlayedVersions takes one snapshot per catalog page. The version ID is
// specific to the item. A failed or switched session cannot vouch for it.
func (h *History) PlayedVersions(user accounts.ID) map[accounts.ID]bool {
	if user == (accounts.ID{}) || !h.settings().PlaybackHistory {
		return nil
	}
	cutoff := h.now().Add(-AttemptLife)
	s := &h.attempts
	s.mu.Lock()
	defer s.mu.Unlock()
	played := make(map[accounts.ID]bool)
	for _, e := range s.ring {
		if e != nil && e.User == user && e.progressed && !e.Started.Before(cutoff) &&
			e.Failure == "" && !e.Switched && e.version != (accounts.ID{}) {
			played[e.version] = true
		}
	}
	return played
}
