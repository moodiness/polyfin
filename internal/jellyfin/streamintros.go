package jellyfin

import (
	"cmp"
	"context"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/audiosegments"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/mediasegments"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/source"
)

// Streamed episodes, those of addons and IPTV sources, have their intro
// and credits looked for in the audio the source cache holds of them (see
// package audiosegments): what a play brought in, listened to as it stops
// and near its end; what a preload read; and the opening of the next
// episode, read ahead near the end of the one before, so that its intro is
// there when its play starts, as apps ask for the segments of an episode
// only then. Only the episodes without an intro or credits from their
// chapters or a database are listened to.

// streamIntros tells whether the settings turn the search in streamed
// episodes' audio on.
func (h *Handler) streamIntros() bool {
	settings := h.Accounts.Settings()
	return h.AudioSegments != nil && settings.SkipButtons && settings.StreamIntros
}

// reportedVersion is the version a playback report names, mediaSource, the
// title's own identifier standing for the version its first media source
// describes, as in PlaybackInfo (see firstWorkingVersion).
func (h *Handler) reportedVersion(ctx context.Context, user accounts.User, item library.Item, mediaSource string) (library.Version, bool) {
	id, ok := parseGUID(mediaSource)
	if !ok {
		return library.Version{}, false
	}
	if id == item.ID {
		id = h.firstWorkingVersion(ctx, user, item)
	}
	version, err := h.Library.Version(ctx, user, item.ID, id)
	return version, err == nil
}

// missingSegments reports whether a version of an episode lacks an intro,
// and credits, from its chapters or a database: those its audio may give.
func (h *Handler) missingSegments(ctx context.Context, user accounts.User, item library.Item, version library.Version) (intro, credits bool) {
	var segments []mediasegments.Segment
	analysis, analyzed := h.Playback.Analyzed(ctx, version.ID)
	if h.Segments.Asks() {
		if title, err := h.segmentTitle(ctx, user, item, analysis.Duration); err == nil {
			segments = h.Segments.Segments(ctx, title)
		}
	}
	if analyzed {
		segments = versionSegments(segments, analysis, item.Runtime, h.songSegments(ctx, user, item, analysis))
	}
	return !hasSegment(segments, mediasegments.Intro), !hasSegment(segments, mediasegments.Outro)
}

// episodeStream is the stream audiosegments listens to for a version of an
// episode: a file of an addon or an IPTV source, not a local folder's,
// which the search in local episodes' audio reads, nor a torrent's, whose
// pieces the source cache does not keep, nor a live stream or a playlist.
// Its size is the file's as analyzed, else as the cache found it, else as
// its addon announces it.
func (h *Handler) episodeStream(ctx context.Context, item library.Item, version library.Version) (audiosegments.Stream, bool) {
	if item.Kind != library.KindEpisode || item.SeasonID == (accounts.ID{}) || version.LocalFolder || version.Torrent != nil {
		return audiosegments.Stream{}, false
	}
	analysis, analyzed := h.Playback.Analyzed(ctx, version.ID)
	if analyzed && (analysis.Duration <= 0 || analysis.Size <= 0 || playback.Manifest(analysis)) {
		return audiosegments.Stream{}, false
	}
	size, length := analysis.Size, analysis.Duration
	if !analyzed {
		size, length = version.Size, cmp.Or(version.Runtime, item.Runtime)
		if cached, ok := h.Playback.CachedSource(version); ok {
			if known, ok := cached.KnownSize(); ok {
				size = known
			}
		}
	}
	return audiosegments.Stream{Version: version.ID, Size: size, Episode: item.ID, Season: item.SeasonID, Number: item.IndexNumber,
		Duration: length, Analyzed: analyzed,
		Read: func(ctx context.Context, read func(context.Context, string, []string) error) (bool, error) {
			return h.Playback.ReadCached(ctx, version, read)
		}}, true
}

// playedStream is the stream of a version of an episode played, its parts
// read again where the play brought more of them into the source cache,
// when it is streamed and lacks an intro or credits from its chapters or
// a database.
func (h *Handler) playedStream(ctx context.Context, user accounts.User, item library.Item, version library.Version) (audiosegments.Stream, bool) {
	stream, ok := h.episodeStream(ctx, item, version)
	if !ok {
		return stream, false
	}
	if intro, credits := h.missingSegments(ctx, user, item, version); !intro && !credits {
		return stream, false
	}
	stream.Again = true
	return stream, true
}

// listenToStream has the version of an episode whose play stopped,
// mediaSource, listened to in the background (see playedStream): what the
// play brought into the source cache.
func (h *Handler) listenToStream(ctx context.Context, user accounts.User, item library.Item, mediaSource string) {
	if !h.streamIntros() || item.Kind != library.KindEpisode {
		return
	}
	go func() {
		defer logPanic(h.Logger, "Listening to a streamed episode ended on a panic")
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), audioLookup)
		defer cancel()
		if version, ok := h.reportedVersion(ctx, user, item, mediaSource); ok {
			if stream, ok := h.playedStream(ctx, user, item, version); ok {
				h.AudioSegments.Listen(stream)
			}
		}
	}()
}

// listenAhead has, near the end of an episode played, current, what its
// play brought into the source cache listened to (see playedStream), then
// the opening of the next episode's version, the one its play would pick,
// read ahead into the cache and listened to, so that its intro is there
// when it starts. The next one is read only when streamed and without an
// intro from its chapters or a database, as far as audiosegments asks,
// within the preloading's speed limit and reserve; never a file holding
// one of its source's connections, which its play takes.
func (h *Handler) listenAhead(ctx context.Context, user accounts.User, current library.Item, mediaSource string, next library.Item, version library.Version) {
	if !h.streamIntros() {
		return
	}
	var streams []audiosegments.Stream
	if played, ok := h.reportedVersion(ctx, user, current, mediaSource); ok {
		if stream, ok := h.playedStream(ctx, user, current, played); ok {
			streams = append(streams, stream)
		}
	}
	if stream, ok := h.episodeStream(ctx, next, version); ok && !version.HoldsConnection {
		if intro, _ := h.missingSegments(ctx, user, next, version); intro {
			stream.Ahead, stream.Again = h.readAhead(version), true
			streams = append(streams, stream)
		}
	}
	h.AudioSegments.Listen(streams...)
}

// readAhead reads the opening of a version's file into the source cache up
// to a time, by its share of the file's size, a tenth more as its bytes
// are not spread evenly in time, within the preloading's speed limit and
// reserve. A version not analyzed, whose length is not known, is not read.
func (h *Handler) readAhead(version library.Version) func(ctx context.Context, upTo time.Duration) error {
	return func(ctx context.Context, upTo time.Duration) error {
		analysis, ok := h.Playback.Analyzed(ctx, version.ID)
		if !ok || analysis.Duration <= 0 || analysis.Size <= 0 {
			return nil
		}
		settings := h.Accounts.Settings()
		n := min(analysis.Size, int64(float64(analysis.Size)*1.1*upTo.Seconds()/analysis.Duration.Seconds()))
		_, err := h.Playback.ReadOpening(ctx, version, n, source.Preloading{Rate: int64(settings.PreloadMbps) * 1e6 / 8,
			Reserve: int64(settings.PreloadReserveGB) * 1e9})
		return err
	}
}

// listenPreloaded has the opening a preload read of an episode's version
// listened to, when it is streamed and has no intro from its chapters or a
// database: once its season's intro is found, it is its own when it plays.
func (h *Handler) listenPreloaded(ctx context.Context, user accounts.User, item library.Item, version library.Version) {
	if !h.streamIntros() {
		return
	}
	if stream, ok := h.episodeStream(ctx, item, version); ok {
		if intro, _ := h.missingSegments(ctx, user, item, version); intro {
			h.AudioSegments.Listen(stream)
		}
	}
}
