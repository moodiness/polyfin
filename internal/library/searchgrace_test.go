package library

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moodiness/polyfin/internal/addons"
)

// Deliver the answers directly. A page may already be cached while its
// worker is still preparing the results for this search.
// The third source does not answer, so the grace ends the search.
func TestASearchGraceStartsAtTheFirstAddonInOrder(t *testing.T) {
	t.Parallel()
	for _, grace := range []time.Duration{0, searchGrace} {
		t.Run(grace.String(), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := &Service{searchPatience: searchPatience, searchBound: searchBound, searchEmptyWait: searchEmptyWait}
				answers := make(chan searchAnswer, 2)
				type outcome struct {
					all, late bool
					end       time.Time
				}
				done := make(chan outcome, 1)
				go func() {
					all, late := s.awaitSearches(t.Context(), 3, answers, grace)
					done <- outcome{all, late, time.Now()}
				}()
				answers <- searchAnswer{at: 1, answered: true, hit: true}
				synctest.Wait()
				time.Sleep(grace + time.Nanosecond)
				synctest.Wait()
				select {
				case <-done:
					t.Fatal("a later addon started the grace before the first answered")
				default:
				}
				start := time.Now()
				answers <- searchAnswer{at: 0, answered: true, hit: true}
				answer := <-done
				if got := answer.end.Sub(start); got != grace || answer.all || answer.late {
					t.Fatalf("got %s, all=%t late=%t, want only the %s grace", got, answer.all, answer.late, grace)
				}
			})
		})
	}
}

// An addon after the first in the order whose search request times out is
// left out of the searches for a while, though it held no search: the
// searches would ask it again for each term. Until then, it is not.
func TestASearchThatTimesOutIsLeftOut(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	requests := &expiringRequests{live: map[*expiring]bool{}}
	e.service.client.SetTimeoutBound(requests.bound)
	e.install(addons.Shared(), searchAddon("quick", "Quick", false, "Lantern Harbor", "Lantern Bay"))
	silent := searchAddon("silent", "Silent", false, "Lantern Point")
	held(e, silent)
	silentID := e.addonID("silent")

	if found, _ := timedSearch(e, "lantern"); !slices.Equal(found, []string{"Lantern Harbor", "Lantern Bay"}) {
		t.Fatalf("first search: %v", found)
	}
	if e.service.SearchesLeaveOut(silentID) {
		t.Fatal("the silent addon is left out before its request timed out")
	}
	if ended := requests.expire(); ended != 1 {
		t.Fatalf("%d requests timed out", ended)
	}
	eventually(t, "leaving the silent addon out", func() bool { return e.service.SearchesLeaveOut(silentID) })
	if found, _ := timedSearch(e, "harbor"); !slices.Equal(found, []string{"Lantern Harbor"}) {
		t.Errorf("next search: %v", found)
	}
	if got := len(silent.catalogRequests()); got != 1 {
		t.Errorf("the silent addon was asked %d times", got)
	}
}

// expiringRequests bounds the addon requests until the test ends those
// under way as their timeout would (see expire), whatever the time.
type expiringRequests struct {
	mu   sync.Mutex
	live map[*expiring]bool
}

// expiring is a request's context that ends as by its deadline once
// expired.
type expiring struct {
	context.Context
	cancel  context.CancelFunc
	expired atomic.Bool
}

func (e *expiring) Err() error {
	if e.expired.Load() {
		return context.DeadlineExceeded
	}
	return e.Context.Err()
}

func (r *expiringRequests) bound(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
	inner, cancel := context.WithCancel(ctx)
	request := &expiring{Context: inner, cancel: cancel}
	r.mu.Lock()
	r.live[request] = true
	r.mu.Unlock()
	return request, func() {
		r.mu.Lock()
		delete(r.live, request)
		r.mu.Unlock()
		cancel()
	}
}

// expire ends the requests under way as their timeout would, and tells
// how many.
func (r *expiringRequests) expire() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	for request := range r.live {
		request.expired.Store(true)
		request.cancel()
	}
	return len(r.live)
}
