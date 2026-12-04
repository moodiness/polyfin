package media

import (
	"encoding/json"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// forcedWords name a forced subtitle track in its title, as many releases
// tell one only there: in English, French, German, Spanish, Italian and
// Portuguese, in lower case.
var forcedWords = map[string]bool{
	"forced": true, "foreign": true,
	"forcé": true, "forcés": true, "forcée": true, "forcées": true, "forcee": true, "forcees": true,
	"erzwungen": true, "erzwungene": true, "erzwungener": true,
	"forzado": true, "forzados": true, "forzada": true, "forzadas": true,
	"forzato": true, "forzati": true, "forzata": true, "forzate": true,
	"forçado": true, "forçados": true, "forçada": true, "forçadas": true, "forcado": true, "forcados": true, "forcada": true, "forcadas": true,
}

// hearingImpairedWords name subtitles for the deaf and hard of hearing in a
// track's title: SDH, HI and CC, and the words the same languages use, as
// "sourds et malentendants", "für Hörgeschädigte", "para sordos", "per
// non udenti" or "para surdos". "Udenti" alone means hearing: only "non
// udenti" counts.
var hearingImpairedWords = map[string]bool{
	"sdh": true, "hi": true, "cc": true,
	"sme": true, "malentendants": true, "malentendant": true, "sourds": true,
	"hörgeschädigte": true, "hörgeschädigten": true, "hoergeschaedigte": true, "gehörlose": true, "gehörlosen": true,
	"sordos": true, "sordi": true,
	"surdos": true, "ensurdecidos": true,
}

// negations cancel the word after them, as in "non forced" or "não
// forçadas".
var negations = map[string]bool{"non": true, "not": true, "no": true, "nicht": true, "pas": true, "não": true, "nao": true}

// titleFlags reads what a subtitle track's title tells of it, word by
// word in any letter case: forced, or for the hearing impaired. A title
// written in decomposed form reads as in composed form, and a letter's
// combining marks stay in its word. A word after a negation counts for
// nothing, but "non udenti" (Italian for "not hearing"). "HI" titling a
// Hindi track is its language, not the flag, and "Hi-Fi" and "Hi-Res" name
// sound; "hearing impaired" counts as SDH does.
func titleFlags(title, language string) (forced, hearingImpaired bool) {
	if title == "" {
		return false, false
	}
	words := strings.FieldsFunc(strings.ToLower(norm.NFC.String(title)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) })
	hindi := language == "hi" || language == "hin"
	for i, word := range words {
		negated := i > 0 && negations[words[i-1]]
		switch {
		case word == "udenti":
			hearingImpaired = hearingImpaired || negated
		case negated:
		case forcedWords[word]:
			forced = true
		case word == "hi" && (hindi || i+1 < len(words) && (words[i+1] == "fi" || words[i+1] == "res")):
		case hearingImpairedWords[word], word == "impaired" && i > 0 && words[i-1] == "hearing" && !(i > 1 && negations[words[i-2]]):
			hearingImpaired = true
		}
	}
	return forced, hearingImpaired
}

// ReadTitle sets, on a subtitle track whose flags are unset, those its
// title tells (see titleFlags). A flag set is kept.
func (s *Stream) ReadTitle() {
	if s.Type != "subtitle" || s.Forced && s.HearingImpaired {
		return
	}
	forced, hearingImpaired := titleFlags(s.Title, s.Language)
	s.Forced = s.Forced || forced
	s.HearingImpaired = s.HearingImpaired || hearingImpaired
}

// UnmarshalJSON reads a stored track as parse reads one: an analysis
// stored before the titles were read gains what they tell (see ReadTitle).
func (s *Stream) UnmarshalJSON(data []byte) error {
	type stored Stream
	if err := json.Unmarshal(data, (*stored)(s)); err != nil {
		return err
	}
	s.ReadTitle()
	return nil
}
