package jellyfin

import (
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/cache"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
)

// TrackConversion is what a device is sent of a track it plays converted,
// as the admin dashboard tells it: the codec, as Jellyfin names it; the
// bitrate in bits per second, 0 for a lossless codec; the sample rate and
// channels, 0 when the source's are kept; and the container, the file's
// extension, or hls for HLS segments.
type TrackConversion struct {
	Codec      string
	Bitrate    int64
	SampleRate int
	Channels   int
	Container  string
}

// A music app is often sent a converted track in one go, made faster than
// it plays, so what it is sent is kept past the request: by device and
// track, until the device asks for the track as it is, or for a day, at
// most maxTrackConversions of them, the least recently used dropped first.
const (
	maxTrackConversions = 10000
	trackConversionsTTL = 24 * time.Hour
)

func newTrackConversions() *cache.Cache[chosenKey, TrackConversion] {
	return cache.New[chosenKey, TrackConversion](maxTrackConversions, trackConversionsTTL)
}

// sendsTrack notes how a device is sent a track: converted to target, in
// container, or as it is when target is nil. A Subsonic app's device is
// its app password.
func (h *Handler) sendsTrack(device, track accounts.ID, target *playback.AudioTarget, container string) {
	if device == (accounts.ID{}) {
		return
	}
	key := chosenKey{device, track}
	if target == nil {
		h.trackConversions.Delete(key)
		return
	}
	h.trackConversions.Put(key, TrackConversion{Codec: target.Codec, Bitrate: target.Bitrate, SampleRate: target.SampleRate,
		Channels: target.Channels, Container: container})
}

// describeTrack completes a session playing a track or an audiobook's
// chapter: what its device is sent of it when converted (see sendsTrack),
// and what its version holds as its addon or folder describes it, until
// it is analyzed (see addonAudio).
func (h *Handler) describeTrack(s *LiveSession) {
	if !s.Found || !library.AudioKind(s.Item.Kind) {
		return
	}
	if conversion, ok := h.trackConversions.Get(chosenKey{s.Device.ID, s.Item.ID}); ok {
		s.Track = &conversion
	}
	if s.Source != nil || h.Library == nil {
		return
	}
	id := s.version
	if id == (accounts.ID{}) {
		id, _ = accounts.ParseID(s.Playing.MediaSourceID)
	}
	if version, known := h.Library.KnownVersion(id); known {
		if described, ok := addonAudio(version); ok {
			s.Source = &described.analysis
		}
	}
}
