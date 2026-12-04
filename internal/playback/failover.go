package playback

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/hls"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
)

// Failover between the sources of a linked channel (see iptv's links.go).
//
// A linked channel's versions are its own streams, then those of each
// channel linked to it, in order: its sources. A start tries the sources
// in that order (see TuneOrder), each within the versions it tries of
// one channel, past those held back and those whose connections or tuners
// are all in use. A source whose streams all failed is held back: 5
// minutes, then twice as long at each failure in a row, an hour at most,
// until it plays again. Once a channel played, a stream that stalls or
// ends goes on from the next source, without the app starting over: a
// conversion into HLS reads the next source after a discontinuity (see
// liveSwitch), and a relayed MPEG-TS stream goes on from its feed (see
// ServeChannelOn), 3 times at most per play.

const (
	// holdBackFirst is how long a source of a linked channel is held back
	// after it failed, holdBackMost the most, doubling in between.
	holdBackFirst = 5 * time.Minute
	holdBackMost  = time.Hour
)

// linkHealth holds back the sources of linked channels that failed, by
// their channel's identifier (library.Origin.ID). Its zero value is
// ready.
type linkHealth struct {
	mu   sync.Mutex
	held map[string]heldBack
}

// heldBack is a source held back until a time, after failures in a row.
type heldBack struct {
	until    time.Time
	failures int
}

// HeldBack reports until when a source of a linked channel, by its
// channel's identifier, is held back, and whether it is now.
func (s *Service) HeldBack(channel string) (time.Time, bool) {
	s.links.mu.Lock()
	defer s.links.mu.Unlock()
	h, ok := s.links.held[channel]
	if !ok || !s.now().Before(h.until) {
		return time.Time{}, false
	}
	return h.until, true
}

// holdBack holds a source of a linked channel back after a failure. A
// failure while it is held back, as of other viewers failing with it, is
// the same failure.
func (s *Service) holdBack(version library.Version) {
	s.links.mu.Lock()
	defer s.links.mu.Unlock()
	if s.links.held == nil {
		s.links.held = map[string]heldBack{}
	}
	h := s.links.held[version.Origin.ID]
	if s.now().Before(h.until) {
		return
	}
	h.failures++
	h.until = s.now().Add(min(holdBackFirst<<min(h.failures-1, 8), holdBackMost))
	s.links.held[version.Origin.ID] = h
	s.logger.Info("A source of a linked channel is held back: it failed", "addon", version.AddonLog, "until", h.until, "failures", h.failures)
}

// linkPlayed forgets the failures of a source of a linked channel that
// played.
func (s *Service) linkPlayed(version library.Version) {
	s.links.mu.Lock()
	defer s.links.mu.Unlock()
	delete(s.links.held, version.Origin.ID)
}

// Linked reports whether versions are those of a linked channel: of more
// than one source.
func Linked(versions []library.Version) bool {
	return len(versions) > 1 && slices.ContainsFunc(versions[1:], func(v library.Version) bool { return v.Origin.ID != versions[0].Origin.ID })
}

// sources splits versions into the runs of each source, in order.
func sources(versions []library.Version) [][]library.Version {
	var runs [][]library.Version
	for i, v := range versions {
		if i == 0 || v.Origin.ID != versions[i-1].Origin.ID {
			runs = append(runs, nil)
		}
		runs[len(runs)-1] = append(runs[len(runs)-1], v)
	}
	return runs
}

// HasRoom reports whether version's source has a connection or a tuner
// for user: under its limit, or with one that no one uses, or that user
// alone does (see makeRoom), or a feed of the version itself to join. A
// source with no limit always has.
func (s *Service) HasRoom(ctx context.Context, version library.Version, user accounts.ID) bool {
	st := &s.feeds
	st.mu.Lock()
	limits := st.connections
	st.mu.Unlock()
	source := version.Origin.Addon
	if limits == nil || source == (accounts.ID{}) {
		return true
	}
	bound, err := limits(ctx, source)
	if err != nil || bound.Connections <= 0 {
		return true
	}
	var open []occupant
	st.mu.Lock()
	for _, f := range st.feeds {
		// A feed closing frees its connection within a second.
		if f.source != source || st.closing[f] || f.finished() {
			continue
		}
		if f.version.ID == version.ID {
			st.mu.Unlock()
			return true
		}
		open = append(open, f)
	}
	for _, h := range st.holds {
		if h.source == source {
			open = append(open, h)
		}
	}
	st.mu.Unlock()
	taken := 0
	for _, o := range open {
		if !o.unread() && !o.onlyFor(user) {
			taken++
		}
	}
	return taken < bound.Connections
}

// TuneOrder lists the versions a start of a channel tries, in order: the
// first tries of each of its sources (see Linked), passing over those
// held back, and those without a connection or a tuner for user. When
// every source is passed over, those held back are tried, in order, or
// when none is, those without a connection or a tuner. A channel of one
// source tries its first tries versions.
func (s *Service) TuneOrder(ctx context.Context, user accounts.ID, versions []library.Version, tries int) []library.Version {
	tries = max(tries, 1)
	if !Linked(versions) {
		return versions[:min(len(versions), tries)]
	}
	var order, held, busy []library.Version
	for _, run := range sources(versions) {
		run = run[:min(len(run), tries)]
		if _, ok := s.HeldBack(run[0].Origin.ID); ok {
			s.logger.Debug("A source of a linked channel is passed over: it is held back", "addon", run[0].AddonLog)
			held = append(held, run...)
			continue
		}
		if !s.HasRoom(ctx, run[0], user) {
			s.logger.Info("A source of a linked channel is passed over: its connections or tuners are in use", "addon", run[0].AddonLog)
			busy = append(busy, run...)
			continue
		}
		order = append(order, run...)
	}
	if len(order) == 0 {
		if len(held) == 0 {
			return busy
		}
		return held
	}
	return order
}

// Tune follows a start of a linked channel through its versions, to hold
// back the sources that failed (see TuneOrder): told of each version that
// failed, then of the one that played, if any, as it ends.
type Tune struct {
	s      *Service
	linked bool
	failed []library.Version
	played *library.Version
	ended  bool
}

// StartTune follows a start of a channel of versions.
func (s *Service) StartTune(versions []library.Version) *Tune {
	return &Tune{s: s, linked: Linked(versions)}
}

// Failed tells that a version did not play. A failure of the moment that
// is no fault of its source's, its connections or tuners in use, the
// server's live encodings all taken, or the start left, holds nothing
// back.
func (t *Tune) Failed(version library.Version, err error) {
	if !t.linked || errors.Is(err, ErrSlotsInUse) || errors.Is(err, ErrTunersBusy) || errors.Is(err, hls.ErrBusy) || errors.Is(err, context.Canceled) {
		return
	}
	t.failed = append(t.failed, version)
}

// Played tells the version that plays.
func (t *Tune) Played(version library.Version) { t.played = &version }

// End holds back the sources whose every version tried failed, and
// forgets the failures of the one that played. It runs once: a start
// ends its tune as its stream starts, and again, for nothing, as it
// returns.
func (t *Tune) End() {
	if !t.linked || t.ended {
		return
	}
	t.ended = true
	held := map[string]bool{}
	for _, v := range t.failed {
		if t.played != nil && t.played.Origin.ID == v.Origin.ID || held[v.Origin.ID] {
			continue
		}
		held[v.Origin.ID] = true
		t.s.holdBack(v)
	}
	if t.played != nil {
		t.s.linkPlayed(*t.played)
	}
}

// nextSources lists the versions a play of a linked channel may go on
// from once from failed: the first tries of the sources after from's,
// then those before it, from's own left out, passing over those held
// back, and those without a connection or a tuner for user.
func (s *Service) nextSources(ctx context.Context, versions []library.Version, from library.Version, user accounts.ID) []library.Version {
	runs := sources(versions)
	at := slices.IndexFunc(runs, func(run []library.Version) bool { return run[0].Origin.ID == from.Origin.ID })
	if at >= 0 {
		runs = slices.Concat(runs[at+1:], runs[:at])
	}
	tries := max(s.settings().VersionAttempts, 1)
	var next []library.Version
	for _, run := range runs {
		if run[0].Origin.ID == from.Origin.ID {
			continue
		}
		if _, held := s.HeldBack(run[0].Origin.ID); held || !s.HasRoom(ctx, run[0], user) {
			continue
		}
		next = append(next, run[:min(len(run), tries)]...)
	}
	return next
}

// carriesLive reports whether a live remux, whose first source holds
// first, may go on from a source holding next, so that the app's player
// decodes it: of any video when the remux converts it, else of the same
// video codec; and of an audio track in the language played, of the same
// codec when the remux copies it.
func carriesLive(remux Remux, first, next media.Analysis) (int, bool) {
	video, ok := LiveVideo(first)
	other, otherOK := LiveVideo(next)
	if !ok || !otherOK || remux.ConvertVideo == nil && other.Codec != video.Codec {
		return -1, false
	}
	played, ok := streamOf(first, remux.Audio)
	if !ok || played.Type != "audio" {
		return -1, true
	}
	audio, ok := sameLanguage(next, played.Language)
	if !ok || remux.ConvertAudio == nil && audio.Codec != played.Codec {
		return -1, false
	}
	return audio.Index, true
}

// liveSwitch is the hls.Remux.Switch of a live remux reading from: it
// goes on from the first of the channel's other sources that plays as the
// remux's app does (see nextSources and carriesLive), from is held back,
// and the switch is the play session's (see SwitchedTo). The encoding
// bounds its switches. Nil for a channel of one source.
func (s *Service) liveSwitch(remux Remux, first media.Analysis, from library.Version) func(ctx context.Context, n int) (hls.Remux, func(), error) {
	if remux.Alternates == nil {
		return nil
	}
	return func(ctx context.Context, n int) (hls.Remux, func(), error) {
		ctx = ForUser(ctx, remux.User)
		versions := remux.Alternates(ctx)
		if !Linked(versions) {
			return hls.Remux{}, nil, errNoAlternate
		}
		s.holdBack(from)
		tune := s.StartTune(versions)
		defer tune.End()
		for _, next := range s.nextSources(ctx, versions, from, remux.User) {
			analysis, err := s.AnalyzeLive(ctx, next)
			if err != nil {
				tune.Failed(next, err)
				continue
			}
			audio, ok := carriesLive(remux, first, analysis)
			if !ok {
				s.logger.Debug("A source of a linked channel cannot carry its play on", "addon", next.AddonLog)
				continue
			}
			r, release, err := s.liveInput(ctx, remux, next, analysis, audio, false)
			if err != nil {
				tune.Failed(next, err)
				continue
			}
			tune.Played(next)
			r.Switch = s.liveSwitch(remux, first, next)
			s.switches.latest.Put(remux.Session, next)
			s.logger.Info("A channel went on from another of its sources: its stream failed", "channel", remux.Channel, "from", from.AddonLog,
				"to", next.AddonLog, "segment", n)
			return r, release, nil
		}
		return hls.Remux{}, nil, errNoAlternate
	}
}

// Failover is what a relayed channel goes on from once its stream ends:
// Alternates lists the channel's versions in order, nil for none;
// Switched is told each version gone on from.
type Failover struct {
	Alternates func(ctx context.Context) []library.Version
	Switched   func(library.Version)
}

// NoteSwitch tells that a play session went on from version, as a relayed
// channel does (see ServeChannelOn): SwitchedTo names it.
func (s *Service) NoteSwitch(session string, version library.Version) {
	s.switches.latest.Put(session, version)
}

// ServeChannelOn is ServeChannel, a relayed MPEG-TS stream going on from
// the channel's other sources, as failover lists them, once its stream
// stalls or ends while the player reads it: the next source's feed is
// relayed from a keyframe, after its tables, maxSwitches times at most.
// A stream ended for another of the source's streams, as when the user
// opened another channel, ends.
func (s *Service) ServeChannelOn(w http.ResponseWriter, r *http.Request, version library.Version, relay bool, failover Failover) error {
	if failover.Alternates == nil || !relay && s.liveReaders(version.ID) == 0 && !s.limited(r.Context(), version) && s.Redirectable(r.Context(), version) &&
		s.Redirects(r, version) {
		return s.ServeChannel(w, r, version, relay)
	}
	return s.serveFeed(w, r, version, func(ctx context.Context, from library.Version, cause error, switched int) (*feedReader, library.Version, bool) {
		if switched >= maxSwitches {
			return nil, library.Version{}, false
		}
		versions := failover.Alternates(ctx)
		if !Linked(versions) {
			return nil, library.Version{}, false
		}
		// A tuner busy for the moment is no fault of the source's.
		if !errors.Is(cause, ErrTunersBusy) {
			s.holdBack(from)
		}
		tune := s.StartTune(versions)
		defer tune.End()
		user := userOf(ctx)
		first, firstKnown := s.Analyzed(ctx, version.ID)
		for _, next := range s.nextSources(ctx, versions, from, user) {
			if analysis, err := s.AnalyzeLive(ctx, next); err != nil {
				tune.Failed(next, err)
				continue
			} else if Manifest(analysis) {
				continue
			} else if firstKnown {
				if _, ok := carriesLive(Remux{Audio: -1}, first, analysis); !ok {
					continue
				}
			}
			reader, err := s.openFeed(ctx, next)
			if err != nil {
				tune.Failed(next, err)
				continue
			}
			tune.Played(next)
			if failover.Switched != nil {
				failover.Switched(next)
			}
			s.logger.Info("A relayed channel went on from another of its sources: its stream ended", "from", from.AddonLog, "to", next.AddonLog)
			return reader, next, true
		}
		return nil, library.Version{}, false
	})
}

// TestLive tries a channel's stream now, as a start reaches it: its
// source must answer with a live stream, or an HLS playlist, within its
// connections (see openFeed); a feed running is joined. A feed it opened
// is closed at once. A source that answers is held back no more.
func (s *Service) TestLive(ctx context.Context, version library.Version) error {
	if version.Protection.Unsupported() {
		return drmFailure(version.Protection)
	}
	running := s.liveReaders(version.ID) > 0
	reader, err := s.openFeed(ctx, version)
	if err != nil && !errors.Is(err, errManifest) {
		return err
	}
	reader.Close()
	if !running {
		s.closeIdleFeed(version.ID)
	}
	s.linkPlayed(version)
	return nil
}
