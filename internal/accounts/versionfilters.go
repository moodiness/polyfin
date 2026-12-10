package accounts

import (
	"errors"
	"slices"

	"github.com/moodiness/polyfin/internal/localization"
)

// MaxVersionLanguages bounds the audio languages VersionFilters keeps.
const MaxVersionLanguages = 20

// ErrInvalidVersionLanguages reports VersionFilters.AudioLanguages with more
// than MaxVersionLanguages languages, or one FilterLanguage refuses.
var ErrInvalidVersionLanguages = errors.New("invalid audio languages kept")

// FilterLanguage reports whether VersionFilters.AudioLanguages may keep a
// language, given by one of its ISO 639 codes: one a track can be tagged
// with, not none, several or undetermined ("und", "mul", see
// localization.Undetermined), nor uncoded ("mis").
func FilterLanguage(language string) bool {
	code := localization.LanguageCode(language)
	return localization.KnownLanguage(code) && !localization.Undetermined(code) && code != "mis"
}

// VersionFilters hide more of a title's versions for a user, or for the
// members of a group who follow it in SectionVersions, on top of the
// server's version rules (see Settings.HiddenReleases): they never show a
// version the server's rules hide. The first four read a version as the
// server's rules of the same name do; AudioLanguages keeps only the
// versions known to carry one of these languages, by ISO 639-2/B code,
// whatever their region, those whose language is unknown and those whose
// labels say they have several without naming them. When the filters
// would hide every version the server's rules leave, none is hidden. The
// zero value hides nothing, every user's and group's default.
type VersionFilters struct {
	HiddenReleases []string `json:"hiddenReleases,omitempty"`
	HiddenCodecs   []string `json:"hiddenCodecs,omitempty"`
	LargerGB       int      `json:"largerGb,omitempty"`
	Words          []string `json:"words,omitempty"`
	AudioLanguages []string `json:"audioLanguages,omitempty"`
}

// Hides reports whether the filters may hide a version.
func (f VersionFilters) Hides() bool {
	return len(f.HiddenReleases) > 0 || len(f.HiddenCodecs) > 0 || f.LargerGB > 0 || len(f.Words) > 0 ||
		len(f.AudioLanguages) > 0
}

// equal reports whether f and o hide the same versions, as they are kept.
func (f VersionFilters) equal(o VersionFilters) bool {
	return slices.Equal(f.HiddenReleases, o.HiddenReleases) && slices.Equal(f.HiddenCodecs, o.HiddenCodecs) &&
		f.LargerGB == o.LargerGB && slices.Equal(f.Words, o.Words) && slices.Equal(f.AudioLanguages, o.AudioLanguages)
}

// normalized checks the filters as the server's rules are checked, with
// their errors, and keeps them as Settings keeps those: the kinds of
// releases in the order of ReleaseKinds, the codecs in that of
// VersionCodecs, the words trimmed, each once whatever its letter case,
// and the languages by their ISO 639-2/B code, a region given with one
// ("fr-CA") left out, each once, in the order given. Nothing hidden is
// kept as nil.
func (f VersionFilters) normalized() (VersionFilters, error) {
	var result VersionFilters
	for i, kind := range f.HiddenReleases {
		if !slices.Contains(ReleaseKinds, kind) || slices.Contains(f.HiddenReleases[:i], kind) {
			return VersionFilters{}, ErrInvalidHiddenReleases
		}
	}
	for _, kind := range ReleaseKinds {
		if slices.Contains(f.HiddenReleases, kind) {
			result.HiddenReleases = append(result.HiddenReleases, kind)
		}
	}
	if !validVersionCodecs(f.HiddenCodecs) {
		return VersionFilters{}, ErrInvalidHiddenVersionCodecs
	}
	for _, codec := range VersionCodecs {
		if slices.Contains(f.HiddenCodecs, codec) {
			result.HiddenCodecs = append(result.HiddenCodecs, codec)
		}
	}
	if f.LargerGB < 0 || f.LargerGB > MaxHideVersionsLargerGB {
		return VersionFilters{}, ErrInvalidHideVersionsLarger
	}
	result.LargerGB = f.LargerGB
	words, err := canonicalHiddenVersionWords(f.Words)
	if err != nil {
		return VersionFilters{}, err
	}
	if len(words) > 0 {
		result.Words = words
	}
	if len(f.AudioLanguages) > MaxVersionLanguages {
		return VersionFilters{}, ErrInvalidVersionLanguages
	}
	for _, language := range f.AudioLanguages {
		code := localization.LanguageCode(language)
		if !FilterLanguage(code) {
			return VersionFilters{}, ErrInvalidVersionLanguages
		}
		if !slices.Contains(result.AudioLanguages, code) {
			result.AudioLanguages = append(result.AudioLanguages, code)
		}
	}
	return result, nil
}
