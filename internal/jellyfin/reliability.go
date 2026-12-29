package jellyfin

import (
	"context"
	"crypto/sha256"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/plays"
)

// sourceIdentity groups renewed links by installed addon and advertised
// host. The host is only used to avoid racing two links to the same server.
// History receives just the key, even for links containing credentials.
func sourceIdentity(v library.Version) (plays.SourceKey, string) {
	if v.LocalFolder || v.Torrent != nil || v.HoldsConnection || v.Origin.Addon == (accounts.ID{}) {
		return plays.SourceKey{}, ""
	}
	u, err := url.Parse(v.URL)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return plays.SourceKey{}, ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return plays.SourceKey{}, ""
	}
	return sha256.Sum256([]byte(string(v.Origin.Addon[:]) + host)), host
}

func sourceKey(v library.Version) plays.SourceKey {
	key, _ := sourceIdentity(v)
	return key
}

func (h *Handler) sourceHistory(user accounts.ID, rules versionRules) map[plays.SourceKey]plays.SourceStats {
	if h.History == nil || !slices.Contains(rules.order, "reliability") {
		return nil
	}
	return h.History.SourceHistory(user, rules.device)
}

// SourceReliability is the evidence shown in Content › Versions. No host,
// link, device identifier or playback session goes to the client.
type SourceReliability struct {
	Samples       int      `json:"samples"`
	Failures      int      `json:"failures"`
	Interruptions int      `json:"interruptions"`
	Slow          int      `json:"slow"`
	MeanStartMS   *int64   `json:"meanStartMs,omitempty"`
	PeakMbps      *float64 `json:"peakMbps,omitempty"`
	Reason        string   `json:"reason"`
}

func reliabilityRank(v plays.SourceStats, bitrate int64) int {
	switch reliabilityReason(v, bitrate) {
	case "reliable":
		return -1
	case "failures", "device", "slow", "bitrate":
		return 1
	}
	return 0
}

func reliability(v plays.SourceStats, bitrate int64) *SourceReliability {
	if v.Samples == 0 {
		return nil
	}
	r := &SourceReliability{Samples: v.Samples, Failures: v.Failures, Interruptions: v.Interruptions, Slow: v.Slow, Reason: reliabilityReason(v, bitrate)}
	if v.Timed > 0 {
		r.MeanStartMS = new((v.StartTotal / time.Duration(v.Timed)).Milliseconds())
	}
	if v.Measured > 0 {
		r.PeakMbps = new(float64(v.PeakBytesPerSecond) * 8 / 1e6)
	}
	return r
}

const sourceRateSamples = 3

// Compare broad bands, never single events or small differences between
// times. A low rate may simply reflect a player's demand, so compare even
// the fastest observed transfer and only after several measured plays.
func reliabilityReason(v plays.SourceStats, bitrate int64) string {
	var mean time.Duration
	if v.Timed > 0 {
		mean = v.StartTotal / time.Duration(v.Timed)
	}
	switch bad := v.Failures + v.Interruptions; {
	case v.DeviceFailures >= 2 && v.DeviceFailures*2 >= v.DeviceSamples:
		return "device"
	case bad >= 2 && 3*bad >= v.Samples:
		return "failures"
	case v.Measured >= sourceRateSamples && bitrate > 0 && v.PeakBytesPerSecond <= (bitrate-1)/8:
		return "bitrate"
	case v.Slow >= 2 && 3*v.Slow >= v.Samples, v.Timed >= 3 && mean >= 2*time.Second:
		return "slow"
	case bad == 0 && v.Slow == 0 && mean <= time.Second && (v.Timed >= 3 || v.DeviceSamples >= 3):
		return "reliable"
	default:
		return "neutral"
	}
}

func (p *playTrace) missed(v library.Version, reason plays.SourceMiss) {
	if p == nil || !p.learn {
		return
	}
	key := sourceKey(v)
	if key == (plays.SourceKey{}) {
		return
	}
	if p.sources.Missed == nil {
		p.sources.Missed = make(map[plays.SourceKey]plays.SourceMiss)
	}
	p.sources.Missed[key] = max(p.sources.Missed[key], reason)
}

// A play that names no version may reach a struggling host first because
// of a higher-priority rule. Give its analysis a shorter head start only
// when the next host is distinct and has no warning. Never race pins,
// local files, torrents, or a provider's limited connections.
func (h *Handler) firstPatience(ctx context.Context, p playable, c candidates, r playbackInfoRequest, opened accounts.ID) time.Duration {
	t := r.trace
	if t == nil || !t.learn || c.picked || r.MediaSourceId != "" || opened != p.item.ID || len(c.order) < 2 {
		return versionPatience
	}
	first, second := p.versions[c.order[0]], p.versions[c.order[1]]
	a, firstHost := sourceIdentity(first)
	b, secondHost := sourceIdentity(second)
	if firstHost == "" || secondHost == "" || firstHost == secondHost {
		return versionPatience
	}
	stats := t.history.SourceHistory(t.User, t.Device, a, b)
	// Use the same bitrate as the version order, but only look it up
	// when there is enough throughput evidence to change the decision.
	warning := func(s plays.SourceStats, v library.Version) bool {
		return reliabilityRank(s, 0) > 0 ||
			s.Measured >= sourceRateSamples && reliabilityRank(s, h.versionFacts(ctx, v).bitrate) > 0
	}
	if !warning(stats[a], first) || warning(stats[b], second) {
		return versionPatience
	}
	if pin, ok := h.Library.PinnedVersion(ctx, first.Item); ok && pin.Pins(first) {
		return versionPatience
	}
	return 750 * time.Millisecond
}
