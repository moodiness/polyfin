package hls

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// steppedClock is the time a Manager's waits count by, moved only by
// step, with how many looks at whether Polyfin is quiet the Manager made:
// a wait it drives does not hang on how fast the machine runs.
type steppedClock struct {
	ns    atomic.Int64
	looks atomic.Int64
}

// stepped has m count time by a steppedClock, and look at whether
// Polyfin is quiet every millisecond.
func stepped(m *Manager) *steppedClock {
	c := &steppedClock{}
	c.ns.Store(time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC).UnixNano())
	m.retime.clock = c.now
	m.retime.polled = func(time.Time, bool) { c.looks.Add(1) }
	m.retime.poll = time.Millisecond
	return c
}

func (c *steppedClock) now() time.Time {
	return time.Unix(0, c.ns.Load()).UTC()
}

// step moves the clock by d, then waits until the Manager has looked at
// whether Polyfin is quiet once, whole, after it, or until done holds.
func (c *steppedClock) step(t *testing.T, d time.Duration, done func() bool) {
	t.Helper()
	c.ns.Add(int64(d))
	looks := c.looks.Load()
	deadline := time.Now().Add(10 * time.Second)
	for c.looks.Load() < looks+2 && !done() {
		if time.Now().After(deadline) {
			t.Fatalf("no look at whether Polyfin is quiet within 10 s")
		}
		time.Sleep(100 * time.Microsecond)
	}
}

// stepUntil steps the clock by d until done holds, 1,000 steps at most,
// and reports how far it moved.
func (c *steppedClock) stepUntil(t *testing.T, d time.Duration, done func() bool) time.Duration {
	t.Helper()
	from := c.now()
	for i := 0; !done(); i++ {
		if i == 1000 {
			t.Fatalf("not done after %v", c.now().Sub(from))
		}
		c.step(t, d, done)
	}
	return c.now().Sub(from)
}

// A start that must time the processor's HDR tone mapping, once an
// administrator exists and with no timing of it kept, waits until
// Polyfin has, for the restart window, done no work and answered few
// requests; it times anyway once the bound since the start has passed.
// Meanwhile the timing of the FFmpeg build used before applies, 720p
// without one. The waits count by a clock the test moves: requests sent
// between its steps keep Polyfin busy however slow the machine.
func TestARestartTimesTheProcessorOnceQuiet(t *testing.T) {
	t.Parallel()
	const noneKept = `msg="The processor's HDR tone mapping is timed once the server is quiet for a minute: no timing of the last 7 days is kept" height=720`
	nothing := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	request := func(handler http.Handler) {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/System/Info/Public", nil))
	}
	// answering has m answer requests until stopped, for the subtests
	// whose result does not depend on how many.
	answering := func(m *Manager) (stop func()) {
		handler := m.CountRequests(nothing)
		done, stopped := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(stopped)
			for {
				select {
				case <-done:
					return
				default:
					request(handler)
					time.Sleep(time.Millisecond)
				}
			}
		}()
		return func() {
			close(done)
			<-stopped
		}
	}
	// ended tells the start's timing ended, once m.measuring is done.
	ended := func(m *Manager) func() bool {
		finished := make(chan struct{})
		go func() {
			m.measuring.Wait()
			close(finished)
		}()
		return func() bool {
			select {
			case <-finished:
				return true
			default:
				return false
			}
		}
	}
	const window = 100 * time.Millisecond
	t.Run("under requests", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpu-timings.json")
		m, r, log := processorTimingManager(t, path, false, time.Hour, window)
		m.retime.restartBound = time.Hour
		clock := stepped(m)
		handler := m.CountRequests(nothing)
		timed := func() bool { return m.ToneMappedHeight() == 1080 }
		m.timeToneMappingLater()
		waitUntil(t, "the start", m.processorTimed.Load)
		// Four windows, one request more than restartRequests each tenth
		// of one.
		for range 40 {
			for range restartRequests + 1 {
				request(handler)
			}
			clock.step(t, window/10, timed)
		}
		if r.count() != 0 || m.ToneMappedHeight() != 720 || m.ToneMappingTimed() || !strings.Contains(log.String(), noneKept) {
			t.Fatalf("while answering: %d runs at %dp, logged %s", r.count(), m.ToneMappedHeight(), log)
		}
		if quiet := clock.stepUntil(t, window/10, timed); quiet < window {
			t.Errorf("timed %v after the requests stopped", quiet)
		}
		m.Close()
		if got := keptIn(t, path); r.count() != 3 || len(got) != 1 || !near(got[0].Speeds[chainProcessor], 1.7) {
			t.Errorf("once quiet: %d runs, kept %+v", r.count(), got)
		}
	})
	t.Run("quiet", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpu-timings.json")
		m, r, _ := processorTimingManager(t, path, false, time.Hour, window)
		m.retime.restartBound = time.Hour
		clock := stepped(m)
		timed := func() bool { return m.ToneMappedHeight() == 1080 }
		m.timeToneMappingLater()
		waitUntil(t, "the start", m.processorTimed.Load)
		for range 9 {
			clock.step(t, window/10, timed)
		}
		if r.count() != 0 {
			t.Fatalf("within the window: %d runs", r.count())
		}
		clock.stepUntil(t, window/10, timed)
		if r.count() != 3 {
			t.Errorf("once quiet: %d runs", r.count())
		}
	})
	t.Run("under work", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpu-timings.json")
		m, r, _ := processorTimingManager(t, path, false, time.Hour, window)
		m.retime.restartBound = time.Hour
		clock := stepped(m)
		var working atomic.Bool
		working.Store(true)
		m.UseOtherWork(working.Load)
		timed := func() bool { return m.ToneMappedHeight() == 1080 }
		m.timeToneMappingLater()
		waitUntil(t, "the start", m.processorTimed.Load)
		for range 40 {
			clock.step(t, window/10, timed)
		}
		if r.count() != 0 || m.ToneMappedHeight() != 720 {
			t.Fatalf("while working: %d runs at %dp", r.count(), m.ToneMappedHeight())
		}
		working.Store(false)
		if quiet := clock.stepUntil(t, window/10, timed); quiet < window {
			t.Errorf("timed %v after the work ended", quiet)
		}
	})
	t.Run("work starting during the timing", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpu-timings.json")
		m, r, log := processorTimingManager(t, path, false, time.Hour, 50*time.Millisecond)
		m.retime.restartBound = time.Hour
		var working atomic.Bool
		m.UseOtherWork(working.Load)
		// The first run, the sample's, lasts until the timing stops.
		blocked, first := make(chan struct{}), true
		m.run = func(ctx context.Context, args []string) (time.Duration, error) {
			if first {
				first = false
				close(blocked)
				<-ctx.Done()
				return 0, ctx.Err()
			}
			return r.run(ctx, args)
		}
		m.timeToneMappingLater()
		<-blocked
		working.Store(true)
		waitUntil(t, "the timing stopped", func() bool {
			return strings.Contains(log.String(), `msg="Work started during the timing: it is tried again when the server is quiet"`)
		})
		if m.ToneMappingTimed() {
			t.Fatalf("timed though stopped, logged %s", log)
		}
		working.Store(false)
		waitUntil(t, "the timing once quiet again", func() bool { return m.ToneMappedHeight() == 1080 })
	})
	t.Run("busy past the bound", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpu-timings.json")
		m, r, log := processorTimingManager(t, path, false, time.Hour, time.Hour)
		m.retime.restartBound = 200 * time.Millisecond
		// Each run lasts long enough for the work watch to look.
		r.answer = func([]string) (time.Duration, error) {
			time.Sleep(30 * time.Millisecond)
			return at(1.7), nil
		}
		m.UseOtherWork(func() bool { return true })
		stop := answering(m)
		defer stop()
		m.timeToneMappingLater()
		waitUntil(t, "the timing past the bound", func() bool { return m.ToneMappedHeight() == 1080 })
		if got := keptIn(t, path); r.count() != 3 || len(got) != 1 || strings.Contains(log.String(), "Work started during the timing") ||
			!strings.Contains(log.String(), `msg="Timing the processor's HDR tone mapping although the server is busy: it was not quiet for a minute since it started" after=200ms`) {
			t.Errorf("%d runs, kept %+v, logged %s", r.count(), got, log)
		}
	})
	t.Run("busy past the bound reads low", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpu-timings.json")
		before := testKey("")(nil)
		before.FFmpeg = "n7.1 1a1b1c1d"
		keep(t, path, kept(before, 24*time.Hour, map[string]float64{chainProcessor: 1.7}))
		m, r, log := processorTimingManager(t, path, false, time.Hour, time.Hour)
		m.retime.restartBound = 200 * time.Millisecond
		// The work shares the processors: the timing reads 0.8x.
		r.answer = func([]string) (time.Duration, error) { return at(0.8), nil }
		var retries atomic.Int32
		m.retime.later = func(time.Duration, func()) func() bool {
			retries.Add(1)
			return func() bool { return true }
		}
		m.UseOtherWork(func() bool { return true })
		m.timeToneMappingLater()
		m.measuring.Wait()
		if got := keptIn(t, path); m.ToneMappedHeight() != 1080 || len(got) != 1 || retries.Load() != 1 ||
			!strings.Contains(log.String(), `Timed while the server was busy: kept the best recent timings" timed=processor below="[processor 0.8x (best 1.7x)]"`) {
			t.Errorf("at %dp, kept %+v, %d retries, logged %s", m.ToneMappedHeight(), got, retries.Load(), log)
		}
	})
	t.Run("timed by hand meanwhile", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpu-timings.json")
		m, r, log := processorTimingManager(t, path, false, time.Hour, window)
		m.retime.restartBound = time.Hour
		clock := stepped(m)
		m.timeToneMappingLater()
		waitUntil(t, "the start", m.processorTimed.Load)
		// The timing by hand ends after the wait began, and before its
		// window ends: the clock does not move without the test.
		clock.ns.Add(int64(time.Millisecond))
		if err := m.Retime(t.Context(), true); err != nil || m.ToneMappedHeight() != 1080 {
			t.Fatalf("by hand: %v, at %dp", err, m.ToneMappedHeight())
		}
		clock.stepUntil(t, window/10, ended(m))
		if got := keptIn(t, path); r.count() != 3 || len(got) != 1 || strings.Count(log.String(), "Timed the processor's HDR tone mapping") != 1 {
			t.Errorf("%d runs, kept %+v, logged %s", r.count(), got, log)
		}
	})
	t.Run("the build used before", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpu-timings.json")
		key := testKey("")(nil)
		older, last, gpuOnly, otherProcessor := key, key, key, key
		older.FFmpeg, last.FFmpeg, gpuOnly.FFmpeg, otherProcessor.FFmpeg = "n7.0 0a0b0c0d", "n7.1 1a1b1c1d", "n7.2 2a2b2c2d", "n7.1 1a1b1c1d"
		otherProcessor.Processors = 4
		// The build after the last, timed on its GPU only, does not hide
		// the last whose processor was timed.
		keep(t, path,
			kept(older, 48*time.Hour, map[string]float64{chainProcessor: 0.6}),
			kept(last, 24*time.Hour, map[string]float64{chainProcessor: 1.7}),
			kept(gpuOnly, 2*time.Hour, map[string]float64{chainSDRMemory: 3.5}),
			kept(otherProcessor, time.Hour, map[string]float64{chainProcessor: 0.3}))
		m, r, log := processorTimingManager(t, path, false, time.Hour, time.Hour)
		m.retime.restartBound = time.Hour
		m.timeToneMappingLater()
		waitUntil(t, "the start", m.processorTimed.Load)
		if r.count() != 0 || m.ToneMappedHeight() != 1080 || !m.ToneMappingTimed() ||
			!strings.Contains(log.String(), `msg="The processor's HDR tone mapping is timed once the server is quiet for a minute: the timing of the FFmpeg build used before applies until then" speed=1.7x height=1080`) {
			t.Errorf("%d runs at %dp, logged %s", r.count(), m.ToneMappedHeight(), log)
		}
	})
}
