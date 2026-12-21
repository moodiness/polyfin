package plays

import (
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// SourceKey identifies an installed addon and the host of a link. The
// digest never includes the URL path, credentials, query or fragment.
type SourceKey [32]byte

// SourceMiss describes a source passed over during analysis.
type SourceMiss int

const (
	SourceSlow SourceMiss = iota + 1
	SourceUnreadable
)

// AttemptSources belongs to a single PlaybackInfo request. Missed holds
// distinct sources whose analysis failed or was still pending at fallback.
type AttemptSources struct {
	Chosen  SourceKey
	Version accounts.ID
	Missed  map[SourceKey]SourceMiss
}

// SourceStats summarizes a user's most recent observations of one source.
// Failures are failed starts, interruptions are errors after the first
// byte or app report, or a switch to another source. One request contributes
// at most one observation per source, even after several progress reports.
type SourceStats struct {
	Samples, Failures, Interruptions, Slow int
	DeviceSamples, DeviceFailures          int
	Timed, Measured                        int
	StartTotal                             time.Duration
	PeakBytesPerSecond                     int64
}

// A busy host should be able to recover before the diagnostics expire.
const sourceWindow = 12

// SourceHistory uses the diagnostic ring as its only storage. Reading it
// newest first lets retries replace stale evidence and gives the same
// lifetime and privacy controls to diagnostics and version selection.
func (h *History) SourceHistory(user, device accounts.ID) map[SourceKey]SourceStats {
	if user == (accounts.ID{}) || !h.settings().PlaybackHistory {
		return nil
	}
	cutoff := h.now().Add(-AttemptLife)
	s := &h.attempts
	s.mu.Lock()
	defer s.mu.Unlock()
	var stats map[SourceKey]SourceStats
	for i := uint64(0); i < min(s.next, AttemptLimit); i++ {
		e := s.ring[(s.next-1-i)%AttemptLimit]
		if e == nil || e.User != user || e.Started.Before(cutoff) || e.sources == nil {
			continue
		}
		if stats == nil {
			stats = make(map[SourceKey]SourceStats)
		}
		for k, miss := range e.sources.Missed {
			if k == e.sources.Chosen {
				continue
			}
			v := stats[k]
			if v.Samples < sourceWindow {
				v.Samples++
				if miss == SourceSlow {
					v.Slow++
				} else {
					v.Failures++
				}
				stats[k] = v
			}
		}
		key := e.sources.Chosen
		if key == (SourceKey{}) {
			continue
		}
		v := stats[key]
		if v.Samples == sourceWindow {
			continue
		}
		same := device != (accounts.ID{}) && device == e.Device
		// A player error on one device says nothing about another's
		// compatibility. With no device the admin sees all its user's plays.
		if e.Failure == "app_error" && !same && device != (accounts.ID{}) {
			continue
		}
		started := !e.FirstByte.IsZero() || !e.Reported.IsZero()
		failed := e.Switched || e.Failure == FailedStream || e.Failure == "app_error"
		if !started && !failed {
			continue
		}
		v.Samples++
		if failed {
			if started || e.Switched {
				v.Interruptions++
			} else {
				v.Failures++
			}
		}
		if same && (!e.Reported.IsZero() || e.Failure == "app_error") {
			v.DeviceSamples++
			if e.Failure == "app_error" {
				v.DeviceFailures++
			}
		}
		if !e.FirstByte.IsZero() && !e.Switched {
			// Exclude time the viewer spent between receiving the answer
			// and requesting media, and time spent trying other versions.
			v.StartTotal += e.Analysis + e.MediaWait
			v.Timed++
		}
		if e.peak > 0 && !e.Switched {
			v.Measured++
			v.PeakBytesPerSecond = max(v.PeakBytesPerSecond, e.peak)
		}
		stats[key] = v
	}
	return stats
}
