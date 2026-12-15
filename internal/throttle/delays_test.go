package throttle

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// newTestDelays lets 3 failures pass, then waits 1 s, 2 s, 4 s and so on,
// at most a minute, and forgets after 15 minutes, as for accounts.
func newTestDelays() *Delays {
	return NewDelays(3, time.Second, time.Minute, 15*time.Minute)
}

// fails reserves an attempt of key at now and keeps it as a failure; it
// fails the test when the attempt is refused.
func fails(t *testing.T, d *Delays, key string, now time.Time) {
	t.Helper()
	attempt, wait := d.Reserve(key, now)
	if attempt == nil {
		t.Fatalf("an attempt at %s was refused for %s", now.Format(time.TimeOnly), wait)
	}
	attempt.Fail()
}

// After its free failures, a key waits after each one, twice as long as
// after the one before, at most longest; other keys do not wait.
func TestDelaysDoubleTheWaitAfterTheFreeFailures(t *testing.T) {
	t.Parallel()
	d := newTestDelays()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for range 3 {
		fails(t, d, "account", now)
	}
	for _, want := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second,
		32 * time.Second, time.Minute, time.Minute} {
		fails(t, d, "account", now)
		if attempt, wait := d.Reserve("account", now.Add(want-time.Millisecond)); attempt != nil || wait != time.Millisecond {
			t.Fatalf("an attempt just before the wait of %s ends: %v, %s", want, attempt != nil, wait)
		}
		if attempt, _ := d.Reserve("other", now); attempt == nil {
			t.Fatalf("another key waits with this one, after %s", want)
		} else {
			attempt.Cancel()
		}
		now = now.Add(want)
	}
}

// A key forgets its failures forget after its last attempt.
func TestDelaysForgetAKeyLeftAlone(t *testing.T) {
	t.Parallel()
	d := newTestDelays()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for range 6 {
		fails(t, d, "account", now)
		now = now.Add(time.Minute)
	}
	now = now.Add(15 * time.Minute)
	for range 3 {
		fails(t, d, "account", now)
	}
	if attempt, wait := d.Reserve("account", now); attempt == nil {
		t.Fatalf("the key still remembers its failures: wait %s", wait)
	}
}

// A right attempt takes itself back, with the wait it set: it counts as no
// failure.
func TestDelaysTakeARightAttemptBack(t *testing.T) {
	t.Parallel()
	d := newTestDelays()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for range 3 {
		fails(t, d, "account", now)
	}
	right, _ := d.Reserve("account", now)
	right.Cancel()
	// Still the fourth failure, which waits a second.
	fails(t, d, "account", now)
	if attempt, wait := d.Reserve("account", now); attempt != nil || wait != time.Second {
		t.Fatalf("after a right attempt and a wrong one: %v, %s", attempt != nil, wait)
	}
	// Settled, an attempt is not taken back.
	now = now.Add(time.Second)
	wrong, _ := d.Reserve("account", now)
	wrong.Fail()
	wrong.Cancel()
	if attempt, wait := d.Reserve("account", now); attempt != nil || wait != 2*time.Second {
		t.Fatalf("a failure taken back once settled: %v, %s", attempt != nil, wait)
	}
}

// Attempts made at once, none of them settled yet, pass only while the key
// would not wait had they all failed: one past the free failures, and no
// more.
func TestDelaysCountAttemptsAtOnce(t *testing.T) {
	t.Parallel()
	d := newTestDelays()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	start := make(chan struct{})
	var mu sync.Mutex
	reserved := 0
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			<-start
			if attempt, _ := d.Reserve("account", now); attempt != nil {
				mu.Lock()
				reserved++
				mu.Unlock()
			}
		})
	}
	close(start)
	wg.Wait()
	if reserved != 4 {
		t.Errorf("%d attempts at once passed, want 4", reserved)
	}
}

// The keys kept are bounded: a new key takes the place of the one whose
// last attempt is the oldest.
func TestDelaysKeepBoundedKeys(t *testing.T) {
	t.Parallel()
	d := newTestDelays()
	d.maxKeys = 10
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := range 4 {
		fails(t, d, "oldest", now.Add(time.Duration(i)*time.Second))
	}
	for i := range 30 {
		fails(t, d, fmt.Sprint("name ", i), now.Add(5*time.Second))
	}
	if len(d.keys) != d.maxKeys || d.order.Len() != d.maxKeys {
		t.Errorf("%d keys kept, %d in order, want %d", len(d.keys), d.order.Len(), d.maxKeys)
	}
	if attempt, _ := d.Reserve("oldest", now.Add(5*time.Second)); attempt == nil {
		t.Error("the key whose last attempt is the oldest was kept")
	}
}
