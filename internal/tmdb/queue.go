package tmdb

import (
	"container/list"
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Background lookups.
//
// What Polyfin learns from TMDB ahead of requests, such as the collections
// of movies (see the boxset package), the credits of titles (see the
// library package's titlecredits.go) and the artwork of titles whose
// addon gives none (see its tmdbartwork.go), waits its turn in one Queue,
// so that together they respect TMDB's rate. Two kinds of lookups wait.
// Passes (see Queue.Pass) queue those of the first titles of the server's
// libraries, once a key is saved, then each passEvery, which finds the
// answers grown old. A lookup a request asks for, a title's page, a search
// or an image, goes first, ahead of the passes'.
//
// The lookups are made one at a time, at most one every interval, each one
// or two requests to TMDB, which the client bounds with the server's other
// requests to it (see Client.Hold). A lookup TMDB refuses for its rate
// pauses them all as long as its Retry-After asks, else rateWait, and is
// tried again first. At most maxPending lookups wait their turn; others
// are queued again when next asked for. Without a key, nothing is looked
// up, and the lookups waiting are dropped.

const (
	// interval is the least time between the starts of two lookups: at
	// most four lookups a second, well below TMDB's rate, leaving room for
	// the server's other requests to it.
	interval = 250 * time.Millisecond
	// rateWait is how long the lookups pause after TMDB refused one for
	// its rate without saying how long; rateWaitMost bounds every pause.
	rateWait     = 10 * time.Second
	rateWaitMost = 5 * time.Minute
	// maxPending bounds the lookups waiting their turn.
	maxPending = 20000
	// lookupTime bounds one lookup.
	lookupTime = time.Minute
	// passEvery is how often a pass runs while a key is saved, and
	// passCheck how often the passes look whether one is due.
	passEvery = 24 * time.Hour
	passCheck = time.Minute
)

// Lookup is a lookup waiting in a Queue: Key tells it apart, so that it
// waits once however often it is asked for; Run makes it, and fails with
// RateLimited when TMDB refuses it for its rate.
type Lookup struct {
	Key string
	Run func(context.Context) error
}

// QueueOptions configure a Queue; their zero values are the defaults.
type QueueOptions struct {
	// Interval is the least time between the starts of two lookups, and
	// PassCheck how often the passes look whether one is due.
	Interval  time.Duration
	PassCheck time.Duration
	Logger    *slog.Logger
}

// Queue makes background lookups on TMDB, in turn. Its zero value is not
// ready: use NewQueue.
type Queue struct {
	client    *Client
	logger    *slog.Logger
	interval  time.Duration
	passCheck time.Duration

	mu sync.Mutex
	// Requests (asked) run before passes (ahead). Each key is present
	// exactly once until finished. Only pass entries can be promoted,
	// so queued holds their list element and nil for a request or the
	// running lookup.
	asked, ahead list.List // Lookup
	queued       map[string]*list.Element
	// changed wakes waiters when a lookup leaves the queue.
	changed chan struct{}
	wake    chan struct{}
	ctx     context.Context
	stop    context.CancelFunc
	done    sync.WaitGroup
}

// NewQueue returns a queue of lookups asking client, and starts making
// them; Close stops it.
func NewQueue(client *Client, options QueueOptions) *Queue {
	if options.Interval <= 0 {
		options.Interval = interval
	}
	if options.PassCheck <= 0 {
		options.PassCheck = passCheck
	}
	if options.Logger == nil {
		options.Logger = slog.New(slog.DiscardHandler)
	}
	ctx, stop := context.WithCancel(context.Background())
	q := &Queue{client: client, logger: options.Logger, interval: options.Interval, passCheck: options.PassCheck,
		queued: make(map[string]*list.Element), changed: make(chan struct{}), wake: make(chan struct{}, 1), ctx: ctx, stop: stop}
	q.done.Go(q.run)
	return q
}

// Close stops the lookups and passes, and waits for those under way.
func (q *Queue) Close() {
	if q == nil {
		return
	}
	q.stop()
	q.done.Wait()
}

// Enabled reports whether lookups are made: while the server's TMDB key is
// saved.
func (q *Queue) Enabled() bool { return q != nil && q.client.Enabled() }

// Add queues lookups, each once, up to maxPending: a request's (asked)
// ahead of those of passes, a lookup a pass queued moving ahead when a
// request asks for it.
func (q *Queue) Add(lookups []Lookup, asked bool) {
	if len(lookups) == 0 || !q.Enabled() {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.ctx.Err() != nil {
		return
	}
	added := false
	for _, l := range lookups {
		if elem, ok := q.queued[l.Key]; ok {
			if asked && elem != nil {
				q.asked.PushBack(q.ahead.Remove(elem))
				q.queued[l.Key] = nil
			}
			continue
		}
		if q.asked.Len()+q.ahead.Len() >= maxPending {
			continue
		}
		if asked {
			q.asked.PushBack(l)
			q.queued[l.Key] = nil
		} else {
			q.queued[l.Key] = q.ahead.PushBack(l)
		}
		added = true
	}
	if added {
		select {
		case q.wake <- struct{}{}:
		default:
		}
	}
}

// Wait waits, at most for d, until the lookups of keys, those queued, are
// made.
func (q *Queue) Wait(ctx context.Context, keys []string, d time.Duration) {
	if !q.Enabled() {
		return
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		q.mu.Lock()
		waiting := false
		for _, key := range keys {
			if _, ok := q.queued[key]; ok {
				waiting = true
				break
			}
		}
		changed := q.changed
		q.mu.Unlock()
		if !waiting {
			return
		}
		select {
		case <-changed:
		case <-timer.C:
			return
		case <-ctx.Done():
			return
		}
	}
}

// changedLocked tells those waiting for the queue that it changed.
func (q *Queue) changedLocked() {
	close(q.changed)
	q.changed = make(chan struct{})
}

// Settled waits until no lookup is waiting or under way.
func (q *Queue) Settled(ctx context.Context) error {
	for {
		q.mu.Lock()
		idle, changed := len(q.queued) == 0, q.changed
		q.mu.Unlock()
		if idle {
			return nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// next takes the first lookup waiting, a request's first. Keep its
// key in queued so a request during Run cannot start another copy.
func (q *Queue) next() (Lookup, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if e := q.asked.Front(); e != nil {
		return q.asked.Remove(e).(Lookup), true
	}
	if e := q.ahead.Front(); e != nil {
		l := q.ahead.Remove(e).(Lookup)
		q.queued[l.Key] = nil
		return l, true
	}
	return Lookup{}, false
}

func (q *Queue) finished(l Lookup, again bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if again {
		q.asked.PushFront(l)
		return
	}
	delete(q.queued, l.Key)
	q.changedLocked()
}

// drop releases pending callbacks and wakes Wait and Settled, including
// when shutdown interrupts a retry or the delay between lookups.
func (q *Queue) drop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.asked.Init()
	q.ahead.Init()
	clear(q.queued)
	q.changedLocked()
}

// run makes the lookups waiting, one at a time, at most one every
// interval, until the queue is closed.
func (q *Queue) run() {
	ctx := q.ctx
	defer q.drop()
	var last time.Time
	for ctx.Err() == nil {
		// Choose the next lookup after the delay so a request arriving
		// during it still takes precedence over a pass.
		if wait := q.interval - time.Since(last); wait > 0 && !sleep(ctx, wait) {
			return
		}
		l, ok := q.next()
		if !ok {
			select {
			case <-q.wake:
				continue
			case <-ctx.Done():
				return
			}
		}
		if !q.Enabled() {
			q.drop()
			continue
		}
		last = time.Now()
		lookup, cancel := context.WithTimeout(ctx, lookupTime)
		err := l.Run(lookup)
		cancel()
		var limited *RateLimited
		switch {
		case errors.As(err, &limited):
			pause := min(max(limited.RetryAfter, 0), rateWaitMost)
			if pause == 0 {
				pause = rateWait
			}
			q.logger.Info("TMDB asked to slow down: its background lookups wait", "wait", pause)
			q.finished(l, true)
			if !sleep(ctx, pause) {
				return
			}
			continue
		case err != nil && ctx.Err() == nil:
			q.logger.Debug("A background lookup on TMDB failed", "lookup", l.Key, "error", err)
		}
		q.finished(l, false)
	}
}

// Pass runs pass when one is due, until the queue is closed: while a key
// is saved, the first time, and passEvery after the last, a failed one an
// hour after. pass queues its lookups (see Add), after a request's; name
// tells it in the log.
func (q *Queue) Pass(name string, pass func(context.Context) error) {
	q.done.Go(func() {
		ctx := q.ctx
		var last time.Time
		for {
			// The first check waits passCheck too: the server is starting.
			if !sleep(ctx, q.passCheck) {
				return
			}
			if q.Enabled() && (last.IsZero() || time.Since(last) >= passEvery) {
				if err := pass(ctx); err != nil {
					if ctx.Err() != nil {
						return
					}
					q.logger.Warn("A pass of TMDB lookups failed", "pass", name, "error", err)
					last = time.Now().Add(time.Hour - passEvery)
				} else {
					last = time.Now()
				}
			}
			if !q.Enabled() {
				last = time.Time{}
			}
		}
	})
}

// sleep waits for d, and reports false when ctx ended first.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
