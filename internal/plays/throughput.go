package plays

import (
	"slices"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// ObserveDelivery samples the server-to-player meter, never an addon's
// download speed. Only advancing playback of the same session counts.
func (h *History) ObserveDelivery(session string, user, device, item accounts.ID, local bool, bytesPerSecond float64) {
	if session == "" || device == (accounts.ID{}) || !(bytesPerSecond > 0) || !h.settings().PlaybackHistory {
		return
	}
	now := h.now()
	s := &h.attempts
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.find(session, device, item, now)
	if e == nil || e.User != user || !e.HasVersions || !e.progressed || e.Switched || e.Local != local || now.Sub(e.sampled) < 3*time.Second {
		return
	}
	e.sampled = now
	e.sent[e.samples%len(e.sent)] = int64(min(bytesPerSecond, 1e10) * 8)
	e.samples++
}

// DeviceRate returns the median of up to five recent samples from the
// last qualifying playback on this network. One burst while buffering
// should not outweigh sustained delivery, or yesterday's fast connection
// override a slow one today. The result is a preference, never a ceiling.
func (h *History) DeviceRate(user, device accounts.ID, local bool) int64 {
	if device == (accounts.ID{}) || !h.settings().PlaybackHistory {
		return 0
	}
	cutoff := h.now().Add(-AttemptLife)
	s := &h.attempts
	s.mu.Lock()
	var latest time.Time
	var sent [5]int64
	var count int
	for _, e := range s.ring {
		if e != nil && e.User == user && e.Device == device && e.Local == local && e.samples >= 3 &&
			!e.Started.Before(cutoff) && !e.Switched && e.Failure == "" && e.sampled.After(latest) {
			latest, sent, count = e.sampled, e.sent, min(e.samples, len(e.sent))
		}
	}
	s.mu.Unlock()
	if count == 0 {
		return 0
	}
	slices.Sort(sent[:count])
	return (sent[(count-1)/2] + sent[count/2]) / 2
}
