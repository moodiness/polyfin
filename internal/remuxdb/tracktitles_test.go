package remuxdb

import "testing"

// A described subtitle track whose flags are unset counts as forced, or
// for the hearing impaired, when its title says so, as in an analysis.
func TestDescribedTracksReadTheirTitles(t *testing.T) {
	t.Parallel()
	f := file{Container: "matroska,webm"}
	analysis := f.analysis([]track{
		{Kind: "subtitle", Index: 2, Codec: "subrip", Language: "eng", Title: "English (Forced)"},
		{Kind: "subtitle", Index: 3, Codec: "subrip", Language: "eng", Title: "English SDH"},
	})
	if s := analysis.Streams; len(s) != 2 || !s[0].Forced || s[0].HearingImpaired || !s[1].HearingImpaired || s[1].Forced {
		t.Errorf("described tracks: %+v", s)
	}
}
