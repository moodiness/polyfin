package throttle

import (
	"container/list"
	"sync"
	"time"
)

// Delays slows down the guesses of one secret, whoever makes them: once a
// key has failed free times, each further failure has it wait before its
// next attempt is checked, first after the first one, twice as long after
// each other, at most longest. A key forgets its failures after forget
// without an attempt. Where Failures bounds the guesses of each client,
// Delays bounds those many clients make together at one key, and refuses
// nobody for longer than longest at a time.
//
// An attempt counts as a failure from the moment it is reserved, so that
// attempts made at once cannot all pass while none of them has failed yet.
type Delays struct {
	free                   int
	first, longest, forget time.Duration
	maxKeys                int

	mu   sync.Mutex
	keys map[string]*list.Element
	// The keys kept, each a *delayed, the one whose last attempt is the
	// oldest first.
	order list.List
}

// delayed is the failures counted for one key.
type delayed struct {
	key      string
	failures int
	// last is the time of the key's last attempt, which forget counts
	// from; until, the time before which no attempt of the key is checked.
	last, until time.Time
}

// NewDelays has each key wait after free failures, first, then twice as
// long after each further failure, at most longest, and forgets a key's
// failures after forget without an attempt.
func NewDelays(free int, first, longest, forget time.Duration) *Delays {
	return &Delays{free: free, first: first, longest: longest, forget: forget, maxKeys: keysKept, keys: map[string]*list.Element{}}
}

// Delayed is an attempt reserved by Delays.Reserve. It counts as a failure
// of its key until it is settled: Fail keeps it counted, and Cancel takes
// it back, for an attempt that was right or never checked. Only the first
// of them applies, so that a deferred Cancel takes back only an attempt
// left unsettled.
type Delayed struct {
	d     *Delays
	entry *delayed
	// until is the wait the attempt set, and before, the one it replaced.
	until, before time.Time
	settled       bool
}

// Reserve counts an attempt of key at now. While the key waits, it counts
// nothing and answers nil, with how long the key must still wait.
func (d *Delays) Reserve(key string, now time.Time) (*Delayed, time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.forgetExpired(now)
	element := d.keys[key]
	if element == nil {
		// A new key takes the place of the one whose last attempt is the
		// oldest, so that many keys fit in a bounded memory.
		if len(d.keys) >= d.maxKeys {
			d.forgetElement(d.order.Front())
		}
		element = d.order.PushBack(&delayed{key: key})
		d.keys[key] = element
	} else {
		entry := element.Value.(*delayed)
		if wait := entry.until.Sub(now); wait > 0 {
			return nil, wait
		}
		if !entry.last.Add(d.forget).After(now) {
			entry.failures, entry.until = 0, time.Time{}
		}
		d.order.MoveToBack(element)
	}
	entry := element.Value.(*delayed)
	entry.failures++
	entry.last = now
	attempt := &Delayed{d: d, entry: entry, before: entry.until}
	if past := entry.failures - d.free; past > 0 {
		entry.until = now.Add(d.wait(past))
	}
	attempt.until = entry.until
	return attempt, 0
}

// wait is how long a key waits after its nth failure past the free ones.
func (d *Delays) wait(n int) time.Duration {
	wait := d.first
	for i := 1; i < n && wait < d.longest; i++ {
		wait *= 2
	}
	return min(wait, d.longest)
}

// Fail keeps the attempt counted as a failure.
func (a *Delayed) Fail() {
	a.d.mu.Lock()
	defer a.d.mu.Unlock()
	a.settled = true
}

// Cancel takes the attempt back, unless it was settled already: it no
// longer counts, and the wait it set goes, unless another attempt set one
// since.
func (a *Delayed) Cancel() {
	a.d.mu.Lock()
	defer a.d.mu.Unlock()
	if a.settled {
		return
	}
	a.settled = true
	element := a.d.keys[a.entry.key]
	// Forgotten meanwhile, the attempt is no longer counted.
	if element == nil || element.Value.(*delayed) != a.entry {
		return
	}
	a.entry.failures--
	if a.entry.until.Equal(a.until) {
		a.entry.until = a.before
	}
	if a.entry.failures <= 0 {
		a.d.forgetElement(element)
	}
}

// forgetExpired forgets at most expiredAtOnce keys whose last attempt is
// forget old, the oldest first: no attempt walks every key.
func (d *Delays) forgetExpired(now time.Time) {
	for range expiredAtOnce {
		element := d.order.Front()
		if element == nil {
			return
		}
		entry := element.Value.(*delayed)
		if entry.last.Add(d.forget).After(now) || entry.until.After(now) {
			return
		}
		d.forgetElement(element)
	}
}

func (d *Delays) forgetElement(element *list.Element) {
	delete(d.keys, element.Value.(*delayed).key)
	d.order.Remove(element)
}
