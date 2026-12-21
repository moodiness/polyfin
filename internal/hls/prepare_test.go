package hls

import (
	"context"
	"testing"
	"time"
)

func TestPrepareOnceWhileAJobIsStalled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	e := &encoding{m: &Manager{stall: time.Minute}, job: &job{}}
	calls := 0
	e.input = &Remux{Prepare: func(ctx context.Context) {
		e.mu.Lock()
		defer e.mu.Unlock()
		calls++
		e.signal()
	}}
	e.mu.Lock()
	err := e.waitProgress(ctx, time.Now().Add(-20*time.Second))
	e.mu.Unlock()
	e.jobs.Wait()
	if err != nil || calls != 1 || !e.prepared || e.job.done {
		t.Fatalf("preparing alternate: %v, %d", err, calls)
	}
	e.mu.Lock()
	go func() { e.mu.Lock(); defer e.mu.Unlock(); e.signal() }()
	err = e.waitProgress(ctx, time.Now().Add(-30*time.Second))
	e.mu.Unlock()
	e.jobs.Wait()
	if err != nil || calls != 1 {
		t.Fatalf("second wait: %v, %d", err, calls)
	}
}
