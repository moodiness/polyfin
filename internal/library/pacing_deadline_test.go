package library

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

func TestCatalogSharesTheHostsStreamWindow(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := newPacing(time.Now)
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		view := context.WithValue(ctx, paceKey{}, paceMark{background: true, catalog: true})
		take := func(ctx context.Context) func() {
			release, err := p.wait(ctx, "host", paceStreams, false)
			if err != nil {
				t.Fatal(err)
			}
			return release
		}
		one, two, three := take(view), take(view), take(view)
		waiting := make(chan func(), 1)
		go func() {
			release, _ := p.wait(view, "host", paceStreams, false)
			waiting <- release
		}()
		synctest.Wait()
		if len(waiting) != 0 {
			t.Fatal("sent four catalog requests at once")
		}
		one()
		one() // A second release must not open another turn.
		four := <-waiting
		if four == nil {
			t.Fatal("fourth request did not get its turn")
		}
		two()
		three()
		four()
		// A play, background work and explicit checks use the same eight.
		p.sent("host", paceStreams)
		take(Background(ctx))()
		take(view)()
		take(view)()
		if _, err := p.wait(view, "host", paceStreams, false); !errors.Is(err, errTurnTooLate) || ctx.Err() != nil {
			t.Fatalf("ninth request: %v", err)
		}
		k := p.hosts["host"].kinds[paceStreams]
		if len(k.sent) != 8 || k.running != 0 || k.catalog != 0 || len(k.queue) != 0 {
			t.Fatalf("after the page: %+v", k)
		}
	})
}

func TestThirdCatalogTurnIsOnlyForStreamsOnAResponsiveHost(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"mixed", "metadata", "timeout", "background"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				p := newPacing(time.Now)
				ctx, cancel := context.WithCancel(t.Context())
				view := context.WithValue(ctx, paceKey{}, paceMark{background: true, catalog: true})
				kind := paceStreams
				first, third := view, view
				switch mode {
				case "mixed":
					first = Background(ctx)
				case "metadata":
					kind = paceMetas
				case "timeout":
					p.streamsTimedOut("host", accounts.ID{1})
				case "background":
					third = Background(ctx)
				}
				for _, c := range []context.Context{first, view} {
					release, err := p.wait(c, "host", kind, false)
					if err != nil {
						t.Fatal(err)
					}
					defer release()
				}
				result := make(chan error, 1)
				go func() { _, err := p.wait(third, "host", kind, false); result <- err }()
				synctest.Wait()
				cancel()
				if err := <-result; !errors.Is(err, context.Canceled) {
					t.Fatalf("third turn: %v", err)
				}
				if _, err := p.wait(view, "idle", kind, false); !errors.Is(err, context.Canceled) {
					t.Fatalf("canceled caller on a free host: %v", err)
				}
			})
		})
	}
}

// A refusal can arrive after the check saw a free host, while the
// request waits behind two others. The rest of the page can still run.
func TestRefusalWhileWaitingForACatalogCheck(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := newPacing(time.Now)
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		for range paceAtOnce {
			release, err := p.wait(ctx, "host", paceStreams, false)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
		}
		results := make(chan error, 2)
		for range 2 {
			go func() { _, err := p.wait(ctx, "host", paceStreams, false); results <- err }()
		}
		synctest.Wait()
		p.refused("host", time.Minute)
		synctest.Wait()
		if len(results) != 2 {
			t.Fatal("checks still wait for a host that cannot answer in time")
		}
		for range 2 {
			if err := <-results; err == nil {
				t.Fatal("sent a request during a pause")
			}
		}
		k := p.hosts["host"].kinds[paceStreams]
		if k.running != paceAtOnce || len(k.queue) != 0 || len(k.sent) != paceAtOnce || k.parked != 0 {
			t.Fatalf("queue after refusal: %+v", k)
		}
		release, err := p.wait(ctx, "other", paceStreams, false)
		if err != nil {
			t.Fatal(err)
		}
		release()
	})
}

func TestPacingWaitsOnlyForReachableTurns(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := newPacing(time.Now)
		p.rates[paceStreams] = paceRate{most: 1, window: 15 * time.Second}
		start := time.Now()
		p.sent("host", paceStreams)
		time.Sleep(5 * time.Second)
		p.sent("host", paceStreams)
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		if _, err := p.wait(ctx, "host", paceStreams, false); err == nil || ctx.Err() != nil || time.Since(start) != 5*time.Second {
			t.Fatalf("unreachable turn took %v, error %v", time.Since(start), err)
		}
		longer, stop := context.WithTimeout(t.Context(), 16*time.Second)
		defer stop()
		release, err := p.wait(longer, "host", paceStreams, false)
		if err != nil {
			t.Fatal(err)
		}
		release()
		if elapsed := time.Since(start); elapsed != 20*time.Second {
			t.Fatalf("sent after %v, want 20s", elapsed)
		}
	})
}

// During a second search the slot can just fit before the page deadline.
// The idle time used to tie up all three checks for nearly 12 seconds.
func TestCatalogDoesNotQueueForTheNextStreamWindow(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := newPacing(time.Now)
		for range 8 {
			p.sent("busy", paceStreams)
		}
		time.Sleep(3500 * time.Millisecond)
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		view := context.WithValue(ctx, paceKey{}, paceMark{background: true, catalog: true})
		page, limited := TrackCatalogLimit(view)
		start := time.Now()
		if release, err := p.wait(page, "busy", paceStreams, false); !errors.Is(err, errTurnTooLate) || time.Since(start) != 0 {
			if release != nil {
				release()
			}
			t.Fatalf("check waited %v for the window, error %v", time.Since(start), err)
		}
		if !limited() {
			t.Fatal("the page did not report the skipped check")
		}
		k := p.hosts["busy"].kinds[paceStreams]
		if len(k.sent) != 8 || len(k.queue) != 0 || k.running != 0 || k.parked != 0 {
			t.Fatalf("skipped check used a turn: %+v", k)
		}
		release, err := p.wait(page, "free", paceStreams, false)
		if err != nil {
			t.Fatal(err)
		}
		release()
		// Near the boundary it is worth waiting for the answer.
		time.Sleep(11 * time.Second)
		refreshed, limited := TrackCatalogLimit(view)
		release, err = p.wait(refreshed, "busy", paceStreams, false)
		if err != nil {
			t.Fatal(err)
		}
		release()
		if limited() {
			t.Fatal("a completed check inherited the previous page's limit")
		}
		if time.Since(start) != 11500*time.Millisecond {
			t.Fatalf("sent after %v", time.Since(start))
		}
	})
}

func TestCatalogPreviewDoesNotQueueForTheNextDescriptionWindow(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := newPacing(time.Now)
		rate := p.rates[paceMetas]
		for range rate.most {
			p.sent("busy", paceMetas)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		page, limited := TrackCatalogLimit(catalogCheck(ctx))
		start := time.Now()
		if release, err := p.wait(page, "busy", paceMetas, false); !errors.Is(err, errTurnTooLate) || !limited() || time.Since(start) != 0 {
			if release != nil {
				release()
			}
			t.Fatalf("description waited %v, limited %v, error %v", time.Since(start), limited(), err)
		}
		// Streams on this host have their own budget. A background
		// description still waits its turn and can fill the cache.
		check := func(ctx context.Context, kind paceKind, want time.Duration) {
			t.Helper()
			release, err := p.wait(ctx, "busy", kind, false)
			if err != nil {
				t.Fatal(err)
			}
			release()
			if got := time.Since(start); got != want {
				t.Fatalf("kind %d waited %v, want %v", kind, got, want)
			}
		}
		check(page, paceStreams, 0)
		check(Background(ctx), paceMetas, rate.window)
	})
}

// An interactive play can use another slot while a check is waiting.
// Moving the window must not restart the check's wait budget.
func TestCatalogWaitDoesNotRestartWhenAnotherPlayTakesTheTurn(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := newPacing(time.Now)
		p.rates[paceStreams] = paceRate{most: 1, window: time.Second}
		p.sent("host", paceStreams)
		ctx := context.WithValue(t.Context(), paceKey{}, paceMark{background: true, catalog: true})
		waiting := make(chan error, 1)
		go func() {
			release, err := p.wait(ctx, "host", paceStreams, false)
			if release != nil {
				release()
			}
			waiting <- err
		}()
		synctest.Wait()
		if len(waiting) != 0 {
			t.Fatal("skipped a reachable turn")
		}
		time.Sleep(time.Second / 2)
		p.sent("host", paceStreams)
		synctest.Wait()
		if len(waiting) == 0 || !errors.Is(<-waiting, errTurnTooLate) {
			t.Fatal("still waiting for the next window")
		}
	})
}
