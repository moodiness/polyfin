package library

import (
	"testing"

	"github.com/moodiness/polyfin/internal/media"
)

// What an analysis verifies comes from its first video track and from
// every audio track: a wide 4K movie is 4K, Dolby Vision is told apart
// from the HDR its base layer shows without it, and the sound formats
// come from ffprobe's profiles. Cover art is no video.
func TestAnalysisQualityReadsWhatTheFileHolds(t *testing.T) {
	t.Parallel()
	video := func(width, height int, transfer string) media.Stream {
		return media.Stream{Type: "video", Codec: "hevc", Width: width, Height: height, ColorTransfer: transfer}
	}
	dolbyVision := func(compatibility int) media.Stream {
		s := video(3840, 2160, "smpte2084")
		s.DolbyVision = &media.DolbyVision{Profile: 8, Compatibility: compatibility, RPU: true, BL: true}
		return s
	}
	hdr10Plus := video(3840, 2160, "smpte2084")
	hdr10Plus.HDR10Plus = true
	cover := video(600, 900, "")
	cover.AttachedPicture = true
	atmos := media.Stream{Type: "audio", Codec: "truehd", Profile: "Dolby TrueHD + Dolby Atmos", Channels: 8}
	streamedAtmos := media.Stream{Type: "audio", Codec: "eac3", Profile: "Dolby Digital Plus + Dolby Atmos", Channels: 6}
	dtsx := media.Stream{Type: "audio", Codec: "dts", Profile: "DTS-HD MA + DTS:X", Channels: 8}
	stereo := media.Stream{Type: "audio", Codec: "aac", Channels: 2}
	// Sound without objects, as FFmpeg 9.1 reads it.
	masterAudio := media.Stream{Type: "audio", Codec: "dts", Profile: "DTS-HD MA", Channels: 8}
	trueHD := media.Stream{Type: "audio", Codec: "truehd", Channels: 8}
	plus := media.Stream{Type: "audio", Codec: "eac3", Channels: 6}
	for _, c := range []struct {
		name    string
		streams []media.Stream
		want    Quality
	}{
		{"nothing", nil, Quality{}},
		{"sound alone", []media.Stream{stereo}, Quality{}},
		{"SDR 1080p", []media.Stream{video(1920, 1080, "bt709"), stereo}, Quality{Height: 1080}},
		{"wide 4K", []media.Stream{video(3840, 1600, "bt709")}, Quality{Height: 2160}},
		{"HDR10", []media.Stream{video(3840, 2160, "smpte2084")}, Quality{Height: 2160, Range: HDR10}},
		{"HDR10+", []media.Stream{hdr10Plus}, Quality{Height: 2160, Range: HDR10Plus}},
		{"HLG", []media.Stream{video(1920, 1080, "arib-std-b67")}, Quality{Height: 1080, Range: HLG}},
		{"Dolby Vision over HDR10", []media.Stream{dolbyVision(1)}, Quality{Height: 2160, DolbyVision: true, Range: HDR10}},
		{"Dolby Vision alone", []media.Stream{dolbyVision(0)}, Quality{Height: 2160, DolbyVision: true}},
		{"Dolby Vision over SDR", []media.Stream{dolbyVision(2)}, Quality{Height: 2160, DolbyVision: true}},
		{"cover art first", []media.Stream{cover, video(1280, 720, "bt709")}, Quality{Height: 720}},
		{"the first video only", []media.Stream{video(1280, 720, "bt709"), video(3840, 2160, "smpte2084")}, Quality{Height: 720}},
		{"Atmos", []media.Stream{video(1920, 1080, ""), stereo, atmos}, Quality{Height: 1080, Atmos: true}},
		{"streamed Atmos", []media.Stream{streamedAtmos}, Quality{Atmos: true}},
		{"DTS:X and Atmos", []media.Stream{dtsx, atmos}, Quality{Atmos: true, DTSX: true}},
		{"DTS-HD MA is not DTS:X", []media.Stream{masterAudio}, Quality{}},
		{"Dolby TrueHD is not Atmos", []media.Stream{trueHD}, Quality{}},
		{"E-AC-3 is not Atmos", []media.Stream{plus}, Quality{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := AnalysisQuality(media.Analysis{Streams: c.streams}); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
