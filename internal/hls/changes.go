package hls

import (
	"context"
	"sync"
	"time"
)

// changes protects the state of an encoding, track or playout. A change
// wakes every current waiter. Nothing is allocated while no one waits.
type changes struct {
	mu      sync.Mutex
	changed chan struct{}
}

// signal tells the waiters to check the state again. The caller holds mu.
func (c *changes) signal() {
	if c.changed != nil {
		close(c.changed)
		c.changed = nil
	}
}

func (c *changes) wait(ctx context.Context) error {
	return c.waitUntil(ctx, nil)
}

// waitProgress checks the deadline under mu. A timer waking a waiter
// only asks it to check again, as FFmpeg may have progressed meanwhile.
func (c *changes) waitProgress(ctx context.Context, last time.Time, stall time.Duration) error {
	left := time.Until(last.Add(stall))
	if left <= 0 {
		return ErrStalled
	}
	timer := time.NewTimer(left)
	defer timer.Stop()
	return c.waitUntil(ctx, timer.C)
}

// waitUntil drops mu only after subscribing, and takes it back on return.
func (c *changes) waitUntil(ctx context.Context, timeout <-chan time.Time) error {
	if c.changed == nil {
		c.changed = make(chan struct{})
	}
	changed := c.changed
	c.mu.Unlock()
	defer c.mu.Lock()
	select {
	case <-changed:
	case <-timeout:
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}
