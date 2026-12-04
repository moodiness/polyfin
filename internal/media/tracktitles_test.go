package media

import (
	"encoding/json"
	"testing"
)

// A subtitle track whose flags are unset is forced, or for the hearing
// impaired, when its title says so, in English and in the languages whose
// releases title tracks so; flags set stay, and other tracks are left.
func TestTrackTitlesTellForcedAndHearingImpaired(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		title, language string
		forced, hi      bool
	}{
		{"English", "eng", false, false},
		{"Forced", "eng", true, false},
		{"English (Forced)", "eng", true, false},
		{"Foreign Parts Only", "eng", true, false},
		{"English [SDH]", "eng", false, true},
		{"English HI", "eng", false, true},
		{"CC", "eng", false, true},
		{"Forced SDH", "eng", true, true},
		{"Non forced", "eng", false, false},
		{"Français forcés", "fre", true, false},
		{"Français (sourds et malentendants)", "fre", false, true},
		{"VFF SME", "fre", false, true},
		{"Deutsch (erzwungen)", "ger", true, false},
		{"Deutsch für Hörgeschädigte", "ger", false, true},
		{"Español (Forzados)", "spa", true, false},
		{"Español para sordos", "spa", false, true},
		{"Italiano forzati", "ita", true, false},
		{"Italiano per non udenti", "ita", false, true},
		{"Udenti", "ita", false, false},
		{"Português (Forçadas)", "por", true, false},
		{"Português para surdos", "por", false, true},
		{"HI", "hin", false, false},
		{"Highlights", "eng", false, false},
		{"Force majeure", "fre", false, false},
		{"Português (não forçadas)", "por", false, false},
		{"Portugues (nao forcadas)", "por", false, false},
		{"Franc\u0327ais force\u0301", "fre", true, false},
		{"Tie\u0302\u0301ng Vie\u0323\u0302t (hi\u0300)", "vie", false, false},
		{"Hi-Fi", "eng", false, false},
		{"English Hi-Res", "eng", false, false},
		{"English (Hearing Impaired)", "eng", false, true},
		{"English (not hearing impaired)", "eng", false, false},
	} {
		stream := Stream{Type: "subtitle", Title: test.title, Language: test.language}
		stream.ReadTitle()
		if stream.Forced != test.forced || stream.HearingImpaired != test.hi {
			t.Errorf("%q: forced %v, hearing impaired %v; want %v, %v", test.title, stream.Forced, stream.HearingImpaired, test.forced, test.hi)
		}
	}

	// ffprobe's flags are kept, a title read where they are unset, and an
	// audio track titled so is no subtitle.
	analysis, err := parse([]byte(`{"format":{"format_name":"matroska,webm"},"streams":[
		{"index":0,"codec_type":"audio","codec_name":"aac","tags":{"title":"Forced"}},
		{"index":1,"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"eng","title":"English (Forced)"}},
		{"index":2,"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"eng","title":"English"},"disposition":{"hearing_impaired":1}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if s := analysis.Streams; s[0].Forced || !s[1].Forced || s[1].HearingImpaired || !s[2].HearingImpaired || s[2].Forced {
		t.Errorf("analyzed: %+v", s)
	}

	// An analysis stored before the titles were read gains their flags as
	// it is read.
	var stored Analysis
	if err := json.Unmarshal([]byte(`{"streams":[{"index":1,"type":"subtitle","title":"English SDH"},{"index":2,"type":"subtitle","title":"Forced"}]}`), &stored); err != nil {
		t.Fatal(err)
	}
	if s := stored.Streams; !s[0].HearingImpaired || s[0].Forced || !s[1].Forced || s[1].HearingImpaired || s[1].Index != 2 {
		t.Errorf("stored: %+v", s)
	}
}
