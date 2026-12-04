package playback

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/hls"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
)

// linkedVersions are the versions of a linked channel, one per source,
// each source its channel named as its addon's first byte.
func linkedVersions(sources ...byte) []library.Version {
	versions := make([]library.Version, 0, len(sources))
	for _, b := range sources {
		versions = append(versions, library.Version{ID: accounts.ID{b, 1}, Origin: library.Origin{Addon: accounts.ID{b}, ID: string(rune('a' + b))}})
	}
	return versions
}

// tuned names the sources of versions by their addon's first byte.
func tuned(versions []library.Version) []byte {
	names := make([]byte, 0, len(versions))
	for _, v := range versions {
		names = append(names, v.Origin.Addon[0])
	}
	return names
}

// A source of a linked channel that fails is held back 5 minutes, then
// twice as long at each failure in a row, an hour at most; once it plays,
// its failures are forgotten and the next one holds it back 5 minutes
// again. While it is held back, a start passes over it.
func TestALinkedSourceIsHeldBackLongerAtEachFailure(t *testing.T) {
	t.Parallel()
	s := newService(t, nil, "ffprobe-not-installed", nil)
	var clock clockAhead
	s.now = clock.now
	versions := linkedVersions(1, 2)
	fail := func() {
		tune := s.StartTune(versions)
		tune.Failed(versions[0], errors.New("no answer"))
		tune.Played(versions[1])
		tune.End()
	}
	heldFor := func() time.Duration {
		until, held := s.HeldBack(versions[0].Origin.ID)
		if !held {
			return 0
		}
		return until.Sub(clock.now()).Round(time.Minute)
	}
	for _, want := range []time.Duration{5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 40 * time.Minute, time.Hour, time.Hour} {
		fail()
		if got := heldFor(); got != want {
			t.Fatalf("held back for %v, want %v", got, want)
		}
		if order := tuned(s.TuneOrder(t.Context(), accounts.ID{}, versions, 1)); !slices.Equal(order, []byte{2}) {
			t.Errorf("a start tries %v while the first source is held back", order)
		}
		clock.advance(want)
	}
	if order := tuned(s.TuneOrder(t.Context(), accounts.ID{}, versions, 1)); !slices.Equal(order, []byte{1, 2}) {
		t.Errorf("a start tries %v once the hold is over", order)
	}

	tune := s.StartTune(versions)
	tune.Played(versions[0])
	tune.End()
	fail()
	if got := heldFor(); got != 5*time.Minute {
		t.Errorf("held back for %v after it played, want 5m", got)
	}

	// A failure of the moment, its tuners in use, holds nothing back.
	tune = s.StartTune(versions)
	tune.Failed(versions[1], ErrTunersBusy)
	tune.End()
	if _, held := s.HeldBack(versions[1].Origin.ID); held {
		t.Error("a source whose tuners were in use is held back")
	}
}

// A start passes over a source whose one tuner another user's stream
// takes, without holding it back, and tries those held back, in order,
// when every source is passed over.
func TestTuneOrderPassesOverASourceWithNoTuner(t *testing.T) {
	t.Parallel()
	s := newService(t, nil, "ffprobe-not-installed", nil)
	versions := linkedVersions(1, 2, 3)
	busy := versions[1].Origin.Addon
	s.LiveSources(func(_ context.Context, source accounts.ID) (iptv.Limit, error) {
		if source == busy {
			return iptv.Limit{Connections: 1, Tuners: true}, nil
		}
		return iptv.Limit{}, nil
	}, nil)
	s.feeds.mu.Lock()
	s.feeds.holds = map[accounts.ID]*hold{{9}: {st: &s.feeds, version: accounts.ID{9}, source: busy, users: 1}}
	s.feeds.mu.Unlock()

	if order := tuned(s.TuneOrder(t.Context(), accounts.ID{7}, versions, 1)); !slices.Equal(order, []byte{1, 3}) {
		t.Errorf("a start tries %v, want the sources with a tuner", order)
	}
	if _, held := s.HeldBack(versions[1].Origin.ID); held {
		t.Error("the source with no tuner is held back")
	}
	for _, v := range []library.Version{versions[0], versions[2]} {
		s.holdBack(v)
	}
	if order := tuned(s.TuneOrder(t.Context(), accounts.ID{7}, versions, 1)); !slices.Equal(order, []byte{1, 3}) {
		t.Errorf("a start tries %v when every source is passed over, want those held back", order)
	}
}

// Viewers whose start fails on the same source at the same moment make one
// failure: the source is held back 5 minutes, not twice as long for each.
func TestViewersFailingAtOnceHoldASourceBackOnce(t *testing.T) {
	t.Parallel()
	s := newService(t, nil, "ffprobe-not-installed", nil)
	var clock clockAhead
	s.now = clock.now
	versions := linkedVersions(1, 2)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			tune := s.StartTune(versions)
			tune.Failed(versions[0], errors.New("no answer"))
			tune.Played(versions[1])
			tune.End()
		})
	}
	wg.Wait()
	until, held := s.HeldBack(versions[0].Origin.ID)
	if got := until.Sub(clock.now()).Round(time.Minute); !held || got != holdBackFirst {
		t.Errorf("4 viewers failing at once hold the source back for %v (%v), want %v", got, held, holdBackFirst)
	}
}

// With every source's tuners taken by other users, a start still tries
// the sources, in order, rather than none.
func TestTuneOrderTriesBusySourcesLast(t *testing.T) {
	t.Parallel()
	s := newService(t, nil, "ffprobe-not-installed", nil)
	versions := linkedVersions(1, 2)
	s.LiveSources(func(_ context.Context, source accounts.ID) (iptv.Limit, error) {
		return iptv.Limit{Connections: 1, Tuners: true}, nil
	}, nil)
	s.feeds.mu.Lock()
	s.feeds.holds = map[accounts.ID]*hold{
		{9}: {st: &s.feeds, version: accounts.ID{9}, source: versions[0].Origin.Addon, users: 1},
		{8}: {st: &s.feeds, version: accounts.ID{8}, source: versions[1].Origin.Addon, users: 1},
	}
	s.feeds.mu.Unlock()
	if order := tuned(s.TuneOrder(t.Context(), accounts.ID{7}, versions, 1)); !slices.Equal(order, []byte{1, 2}) {
		t.Errorf("every source busy, a start tries %v, want each in order", order)
	}
	s.holdBack(versions[1])
	if order := tuned(s.TuneOrder(t.Context(), accounts.ID{7}, versions, 1)); !slices.Equal(order, []byte{2}) {
		t.Errorf("every source busy or held back, a start tries %v, want the one held back", order)
	}
}

// A start refused for want of room, the source's or the server's, holds
// nothing back: the source did not fail.
func TestARefusalForWantOfRoomHoldsNothingBack(t *testing.T) {
	t.Parallel()
	s := newService(t, nil, "ffprobe-not-installed", nil)
	versions := linkedVersions(1, 2)
	for _, err := range []error{ErrSlotsInUse, ErrTunersBusy, hls.ErrBusy} {
		tune := s.StartTune(versions)
		tune.Failed(versions[0], err)
		tune.Played(versions[1])
		tune.End()
		if _, held := s.HeldBack(versions[0].Origin.ID); held {
			t.Errorf("a start refused with %v held the source back", err)
		}
	}
}
