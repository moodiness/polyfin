package library

import (
	"strings"

	"github.com/moodiness/polyfin/internal/media"
)

// Quality is what a version's analysis verifies of its picture and sound,
// for the quality badges over posters: only ffprobe's analysis of the
// file counts, never the addon's labels, its name or tracks described
// before a first play, so that a badge tells what Polyfin read in the file.
type Quality struct {
	// Height is the height of the version's video as a 16:9 video's of
	// its width would be, as the web player's version badges count it
	// (see VersionBadges): a wide 4K movie, 3,840 by 1,600, is 4K. 0 when
	// the analysis found no video.
	Height int
	// DolbyVision tells a Dolby Vision video track with its metadata, and
	// Range the HDR of the picture its base layer shows a display without
	// Dolby Vision: HDR10+, HDR10, HLG, or none for SDR or a base layer
	// only Dolby Vision shows.
	DolbyVision bool
	Range       Range
	// Atmos and DTSX tell an audio track of Dolby Atmos, and one of DTS:X,
	// as ffprobe names them in the track's profile.
	Atmos, DTSX bool
}

// Range is the HDR of a picture shown without Dolby Vision, in the order
// of their worth.
type Range int

const (
	NoRange Range = iota
	HLG
	HDR10
	HDR10Plus
)

// The heights from which a version counts as 4K and as 1080p, those of
// the web player's version badges (see resolutionWords).
const (
	UHDHeight    = 1800
	FullHDHeight = 900
)

// AnalysisQuality finds what an analysis verifies (see Quality): of its
// first video track, the one players show, and of every audio track.
func AnalysisQuality(analysis media.Analysis) Quality {
	var q Quality
	for _, stream := range analysis.Streams {
		switch {
		case stream.Type == "video" && !stream.AttachedPicture && q.Height == 0:
			q.Height = max(stream.Height, stream.Width*9/16)
			q.DolbyVision = streamHDR(stream) == "dv"
			q.Range = baseRange(stream)
		case stream.Type == "audio":
			switch trackFormat(stream.Codec, strings.ToLower(stream.Profile)) {
			case "atmos":
				q.Atmos = true
			case "dtsx":
				q.DTSX = true
			}
		}
	}
	return q
}

// baseRange is the HDR a video track shows without Dolby Vision: by its
// transfer function, PQ being HDR10, or HDR10+ with dynamic metadata, and
// HLG HLG; none for a Dolby Vision track whose configuration says its
// base layer is SDR, or that it has none another display shows.
func baseRange(s media.Stream) Range {
	if dv := s.DolbyVision; dv != nil && (dv.Compatibility == 0 || dv.Compatibility == 2) && streamHDR(s) == "dv" {
		return NoRange
	}
	switch s.ColorTransfer {
	case "smpte2084":
		if s.HDR10Plus {
			return HDR10Plus
		}
		return HDR10
	case "arib-std-b67":
		return HLG
	}
	return NoRange
}
