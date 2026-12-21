package plays

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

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
