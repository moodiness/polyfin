package plays

import (
	"strconv"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

func TestSourceHistory(t *testing.T) {
	t.Parallel()
	now, enabled := time.Now(), true
	h := NewHistory(nil, func() accounts.Settings { return accounts.Settings{PlaybackHistory: enabled} }, nil)
	h.now = func() time.Time { return now }
	u, d, i, version := accounts.ID{1}, accounts.ID{2}, accounts.ID{3}, accounts.ID{4}
	key, failed, slow := SourceKey{1}, SourceKey{2}, SourceKey{3}
	a := Attempt{User: u, Device: d, Item: i, Started: now, Analysis: 40 * time.Millisecond}
	src := AttemptSources{Chosen: key, Version: version}
	h.RecordSourceAttempt(a, "preview", src)
	if len(h.SourceHistory(u, d)) != 0 {
		t.Fatal("a request with no playback evidence was counted")
	}
	src.Missed = map[SourceKey]SourceMiss{key: SourceUnreadable, failed: SourceUnreadable, slow: SourceSlow}
	h.RecordSourceAttempt(a, "play", src)
	clear(src.Missed)
	// Time between the answer and the request is the viewer's, not the source's.
	now = now.Add(time.Minute)
	h.MediaStarted("play", d, i, now.Add(-60*time.Millisecond))
	reads := 0
	rate := func(v accounts.ID) float64 {
		if v != version {
			t.Fatal("another version's meter")
		}
		_ = h.SourceHistory(u, d) // A callback must run outside the history lock.
		reads++
		return 3000 - float64(reads)*1000
	}
	h.ReportAttempt("play", u, d, i, ReportStart, false, rate)
	h.ReportAttempt("play", u, d, i, ReportProgress, false, rate)
	h.ReportAttempt("play", u, d, i, ReportProgress, false, rate)
	h.ReportAttempt("play", u, d, i, ReportStop, false, rate)
	h.ReportAttempt("play", u, d, i, ReportProgress, false, rate)
	got := h.SourceHistory(u, d)
	if want := (SourceStats{Samples: 1, DeviceSamples: 1, Timed: 1, StartTotal: 100 * time.Millisecond, Measured: 1, PeakBytesPerSecond: 2000}); got[key] != want || reads != 2 || got[failed].Failures != 1 || got[slow].Slow != 1 || len(got) != 3 {
		t.Fatalf("stats %+v, %d meter reads", got, reads)
	}
	if pair := h.SourceHistory(u, d, key, failed); len(pair) != 2 || pair[key] != got[key] || pair[failed] != got[failed] {
		t.Fatalf("fallback pair: %+v", pair)
	}
	if one := h.SourceHistory(u, d, slow); len(one) != 1 || one[slow] != got[slow] {
		t.Fatalf("missed source alone: %+v", one)
	}
	h.RecordSourceAttempt(a, "app", src)
	h.ReportAttempt("app", u, d, i, ReportFailedStop, false, nil)
	h.RecordSourceAttempt(a, "switch", src)
	h.ReportAttempt("switch", u, d, i, ReportProgress, true, rate)
	h.ReportAttempt("switch", u, d, i, ReportFailure, false, nil)
	here, there, all := h.SourceHistory(u, d)[key], h.SourceHistory(u, i)[key], h.SourceHistory(u, accounts.ID{})[key]
	if here.Samples != 3 || here.DeviceFailures != 1 || here.Failures != 1 || here.Interruptions != 1 || reads != 2 ||
		there.Samples != 2 || there.DeviceSamples != 0 || there.Failures != 0 || there.Interruptions != 1 ||
		all.Samples != 3 || all.DeviceSamples != 0 || len(h.SourceHistory(i, d)) > 0 {
		t.Fatalf("this device %+v other %+v all %+v", here, there, all)
	}
	enabled = false
	if len(h.SourceHistory(u, d)) != 0 {
		t.Fatal("history off")
	}
	enabled = true
	now = now.Add(AttemptLife)
	if len(h.SourceHistory(u, d)) != 0 {
		t.Fatal("expired observations")
	}
}

func TestSourceHistoryRecovers(t *testing.T) {
	t.Parallel()
	h := NewHistory(nil, func() accounts.Settings { return accounts.Settings{PlaybackHistory: true} }, nil)
	a := Attempt{Started: time.Now(), User: accounts.ID{1}, Device: accounts.ID{2}, Failure: FailedStream}
	src := AttemptSources{Chosen: SourceKey{1}}
	h.RecordSourceAttempt(a, "old", src)
	a.Failure, a.Reported = "", a.Started
	for i := range sourceWindow {
		h.RecordSourceAttempt(a, strconv.Itoa(i), src)
	}
	if v := h.SourceHistory(a.User, a.Device)[src.Chosen]; v.Samples != sourceWindow || v.Failures != 0 || v.DeviceSamples != sourceWindow {
		t.Fatalf("did not recover: %+v", v)
	}
}

func sourceHistoryFixture() (*History, Attempt) {
	h := NewHistory(nil, func() accounts.Settings { return accounts.Settings{PlaybackHistory: true} }, nil)
	a := Attempt{Started: time.Now(), User: accounts.ID{1}, Device: accounts.ID{2}, Reported: time.Now()}
	for i := range AttemptLimit {
		h.RecordSourceAttempt(a, strconv.Itoa(i), AttemptSources{Chosen: SourceKey{byte(1 + i%16)}})
	}
	return h, a
}

func BenchmarkSourceHistory(b *testing.B) {
	h, a := sourceHistoryFixture()
	b.ReportAllocs()
	for b.Loop() {
		if len(h.SourceHistory(a.User, a.Device)) != 16 {
			b.Fatal("missing sources")
		}
	}
}

// An automatic play deciding how long to wait only needs two hosts.
func BenchmarkSourceHistoryFallback(b *testing.B) {
	h, a := sourceHistoryFixture()
	first, next := SourceKey{1}, SourceKey{2}
	b.ReportAllocs()
	for b.Loop() {
		stats := h.SourceHistory(a.User, a.Device, first, next)
		if stats[first].Samples != sourceWindow || stats[next].Samples != sourceWindow {
			b.Fatal("missing history for a candidate")
		}
	}
}
