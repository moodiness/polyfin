package jellyfin

import (
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/playback"
)

// Jellyfin uses 64 bits for file sizes, but 32 for the bitrate of a
// source and of each track. One outlier can make the whole list unreadable.
func TestVersionListBitratesFitTheJellyfinClient(t *testing.T) {
	t.Parallel()
	p := playing(t)
	a := p.remuxable(t)
	a.Size, a.Bitrate = 9_000_000_000, 3_000_000_000
	for i := range a.Streams {
		if a.Streams[i].Type == "video" {
			a.Streams[i].Bitrate = a.Bitrate
		}
	}
	p.storeAnalysis(t, p.versions[0], a)
	type track struct {
		BitRate int32
	}
	type reply struct {
		MediaStreams []track
		MediaSources []struct {
			Size         int64
			Bitrate      int32
			MediaStreams []track
		}
	}
	for _, path := range []string{"/Items/" + p.movie, "/Items/" + p.movie + "/PlaybackInfo"} {
		status, body := p.call(http.MethodGet, path, app("tv", p.token), nil)
		var response reply
		if err := json.Unmarshal(body, &response); err != nil || status != http.StatusOK || len(response.MediaSources) != 2 {
			t.Fatalf("%s: reading the two versions: status %d, error %v", path, status, err)
		}
		first := response.MediaSources[0]
		if first.Size != a.Size || first.Bitrate != math.MaxInt32 || !slices.Contains(first.MediaStreams, track{BitRate: math.MaxInt32}) {
			t.Errorf("%s: size %d, bitrate %d, tracks %+v", path, first.Size, first.Bitrate, first.MediaStreams)
		}
	}
	if known, ok := p.handler.Playback.Analyzed(t.Context(), p.versions[0].ID); !ok || known.Bitrate != a.Bitrate {
		t.Fatal("the analysis used for playback changed")
	}
}

func TestTheDefaultSubtitleAvoidsBurningIn(t *testing.T) {
	t.Parallel()
	subtitle := func(index int, language string, text, forced, external bool) playback.MediaStream {
		return playback.MediaStream{Type: "Subtitle", Index: index, Language: language, IsTextSubtitleStream: text, IsForced: forced, IsExternal: external}
	}
	video := playback.MediaStream{Type: "Video", Index: 1}
	for name, test := range map[string]struct {
		streams []playback.MediaStream
		want    *int
	}{
		"no subtitles":                          {[]playback.MediaStream{video}, nil},
		"none forced":                           {[]playback.MediaStream{video, subtitle(2, "fre", false, false, false)}, new(-1)},
		"a forced file from an addon":           {[]playback.MediaStream{subtitle(0, "fre", true, true, true), video}, new(-1)},
		"a forced image track":                  {[]playback.MediaStream{video, subtitle(2, "fre", false, true, false)}, new(2)},
		"a forced text track after the image":   {[]playback.MediaStream{video, subtitle(2, "fre", false, true, false), subtitle(3, "fre", true, true, false)}, new(3)},
		"a forced text track in another tongue": {[]playback.MediaStream{video, subtitle(2, "fre", false, true, false), subtitle(3, "eng", true, true, false)}, new(2)},
		"a text track not forced":               {[]playback.MediaStream{video, subtitle(2, "fre", false, true, false), subtitle(3, "fre", true, false, false)}, new(2)},
	} {
		got := newTrackPreferences(defaultUserConfiguration()).subtitle(test.streams, nil)
		if (got == nil) != (test.want == nil) || got != nil && *got != *test.want {
			t.Errorf("%s: %v, want %v", name, deref(got), deref(test.want))
		}
	}
}

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}
