package plays

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

func TestPlayedVersionsRequireProgressForThisSessionAndUser(t *testing.T) {
	t.Parallel()
	now, enabled := time.Now(), true
	h := NewHistory(nil, func() accounts.Settings { return accounts.Settings{PlaybackHistory: enabled} }, nil)
	h.now = func() time.Time { return now }
	u, d, i, v := accounts.ID{1}, accounts.ID{2}, accounts.ID{3}, accounts.ID{4}
	start := func(session string) {
		h.RecordSourceAttempt(Attempt{Started: now, User: u, Device: d, Item: i}, session, AttemptSources{Version: v})
	}
	start("cold")
	h.MediaStarted("cold", d, i, now)
	h.ReportAttempt("cold", u, d, i, ReportStart, false, nil)
	h.ReportAttempt("cold", u, d, i, ReportProgress, false, nil)
	h.ReportAttempt("", u, d, i, ReportAdvancing, false, nil)
	h.ReportAttempt("cold", d, d, i, ReportAdvancing, false, nil)
	h.ReportAttempt("cold", u, d, i, ReportStop, false, nil)
	start("switched")
	h.ReportAttempt("switched", u, d, i, ReportAdvancing, true, nil)
	start("failed")
	h.ReportAttempt("failed", u, d, i, ReportAdvancing, false, nil)
	h.ReportAttempt("failed", u, d, i, ReportFailedStop, false, nil)
	if got := h.PlayedVersions(u); len(got) != 0 {
		t.Fatalf("unconfirmed play counted: %v", got)
	}
	start("played")
	h.ReportAttempt("played", u, d, i, ReportAdvancing, false, nil)
	h.ReportAttempt("played", u, d, i, ReportStop, false, nil)
	if got := h.PlayedVersions(u); len(got) != 1 || !got[v] || len(h.PlayedVersions(d)) != 0 {
		t.Fatalf("wrong user or version: %v", got)
	}
	enabled = false
	if len(h.PlayedVersions(u)) != 0 {
		t.Fatal("history off")
	}
	enabled = true
	now = now.Add(AttemptLife + time.Second)
	if len(h.PlayedVersions(u)) != 0 {
		t.Fatal("expired version")
	}
}

func TestAttemptCorrelation(t *testing.T) {
	t.Parallel()
	now := time.Now()
	enabled := true
	h := NewHistory(nil, func() accounts.Settings { return accounts.Settings{PlaybackHistory: enabled} }, nil)
	h.now = func() time.Time { return now }
	u, d, i := accounts.ID{1}, accounts.ID{2}, accounts.ID{3}
	a := Attempt{Started: now, User: u, Device: d, Item: i, App: "App https://example.org/private?token=secret"}
	h.RecordAttempt(a, "first")
	now = now.Add(time.Second)
	a.Started = now
	h.RecordAttempt(a, "retry")
	h.ReportAttempt("first", u, d, i, ReportFailure, false, nil)
	h.ReportAttempt("first", u, d, i, ReportStart, false, nil)
	h.ReportAttempt("unknown", u, d, i, ReportFailure, false, nil)
	h.ReportAttempt("retry", d, d, i, ReportFailure, false, nil)
	h.ReportAttempt("retry", u, u, i, ReportFailure, false, nil)
	h.ReportAttempt("", u, d, d, ReportFailure, false, nil)
	h.MediaStarted("", d, i, now.Add(-time.Millisecond))
	early := h.Attempts(nil)
	if len(early) != 2 || early[1].Failure != FailedStream || !early[1].Reported.IsZero() || early[0].Failure != "" || !early[0].FirstByte.IsZero() || strings.Contains(early[0].App, "private") {
		t.Fatalf("mismatched or unsafe attempt: %+v", early)
	}
	requested := now
	now = now.Add(75 * time.Millisecond)
	h.MediaStarted("retry", d, i, requested)
	h.ReportAttempt("", u, d, i, ReportStart, false, nil)
	now = now.Add(time.Minute)
	h.MediaStarted("retry", d, i, now)
	h.ReportAttempt("retry", u, d, i, ReportProgress, true, nil)
	h.ReportAttempt("retry", u, d, i, ReportStop, false, nil)
	h.ReportAttempt("retry", u, d, i, ReportFailure, false, nil)
	row := h.Attempts(&u)[0]
	if row.FirstByte.Sub(row.Started) != 75*time.Millisecond || row.MediaWait != 75*time.Millisecond || !row.Reported.Equal(row.FirstByte) || !row.Switched || !row.Stopped.Equal(now) || row.Failure != "" || len(h.Attempts(&i)) != 0 || !early[0].Reported.IsZero() {
		t.Fatalf("incorrect timestamps or state: %+v", row)
	}
	now = now.Add(AttemptLife)
	if len(h.Attempts(nil)) != 0 {
		t.Fatal("expired attempt")
	}
	h.attempts.sweep(now)
	if len(h.Attempts(nil)) != 0 || len(h.attempts.bySession) != 0 || len(h.attempts.byDevice) != 0 {
		t.Fatal("sweep kept expired entries or indexes")
	}
	a.Started = now
	enabled = false
	h.RecordAttempt(a, "disabled")
	enabled = true
	if len(h.Attempts(nil)) != 0 {
		t.Fatal("kept an attempt with history off")
	}
}

func TestAttemptsBoundedWhileServing(t *testing.T) {
	t.Parallel()
	h := NewHistory(nil, func() accounts.Settings { return accounts.Settings{PlaybackHistory: true} }, nil)
	var wg sync.WaitGroup
	for worker := range 4 {
		wg.Go(func() {
			for i := range AttemptLimit {
				key := strconv.Itoa(worker*AttemptLimit + i)
				a := Attempt{Started: time.Now(), User: accounts.ID{1}, Device: accounts.ID{byte(worker + 1)}, Item: accounts.ID{byte(i), byte(i >> 8)}}
				h.RecordAttempt(a, key)
				h.MediaStarted(key, a.Device, a.Item, time.Now())
				h.ReportAttempt(key, a.User, a.Device, a.Item, ReportStart, false, nil)
				if i%50 == 0 {
					_ = h.Attempts(nil)
				}
			}
		})
	}
	wg.Wait()
	rows := h.Attempts(nil)
	if len(rows) != AttemptLimit || rows[0].ID != 4*AttemptLimit || len(h.attempts.bySession) != AttemptLimit || len(h.attempts.byDevice) != AttemptLimit {
		t.Fatalf("ring or indexes grew past %d", AttemptLimit)
	}
}

func TestDeviceRateNeedsThreeSpacedSamplesOfTheSameAdvancingPlay(t *testing.T) {
	t.Parallel()
	now, enabled := time.Now(), true
	h := NewHistory(nil, func() accounts.Settings { return accounts.Settings{PlaybackHistory: enabled} }, nil)
	h.now = func() time.Time { return now }
	u, d, i := accounts.ID{1}, accounts.ID{2}, accounts.ID{3}
	h.RecordSourceAttempt(Attempt{Started: now, User: u, Device: d, Item: i, Local: true, HasVersions: true}, "play", AttemptSources{Version: accounts.ID{4}})
	sample := func() { h.ObserveDelivery("play", u, d, i, true, 2e6) }
	sample()
	h.ReportAttempt("play", u, d, i, ReportAdvancing, false, nil)
	for range 2 {
		now = now.Add(4 * time.Second)
		h.ObserveDelivery("play", u, d, i, false, 9e6)
		h.ObserveDelivery("wrong", u, d, i, true, 8e6)
		sample()
		sample()
	}
	if got := h.DeviceRate(u, d, true); got != 0 {
		t.Fatalf("early estimate %d", got)
	}
	now = now.Add(4 * time.Second)
	sample()
	if got := h.DeviceRate(u, d, true); got != 16_000_000 || h.DeviceRate(d, d, true) != 0 || h.DeviceRate(u, i, true) != 0 || h.DeviceRate(u, d, false) != 0 {
		t.Fatalf("bad device rate %d", got)
	}
	now = now.Add(5 * time.Second)
	h.RecordSourceAttempt(Attempt{Started: now, User: u, Device: d, Item: i, Local: true, HasVersions: true}, "slower", AttemptSources{})
	h.ReportAttempt("slower", u, d, i, ReportAdvancing, false, nil)
	for _, speed := range []float64{90e6, 1e6, 1e6} {
		h.ObserveDelivery("slower", u, d, i, true, speed)
		now = now.Add(4 * time.Second)
	}
	if got := h.DeviceRate(u, d, true); got != 8_000_000 {
		t.Fatalf("an older connection or one burst won: %d", got)
	}
	enabled = false
	if h.DeviceRate(u, d, true) != 0 {
		t.Fatal("history off")
	}
	enabled = true
	now = now.Add(AttemptLife)
	if h.DeviceRate(u, d, true) != 0 {
		t.Fatal("expired rate")
	}
}
