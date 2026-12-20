package playback

import (
	"iter"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SubtitleTags is what a subtitle file's name tells past its video's: its
// language as written ("fr", "fre", "French"), its title (the words that
// are neither a language nor a flag), and whether it is forced, for the
// hearing impaired, or the one to show by default. The subtitle files
// beside local files and those inside torrents are read alike.
type SubtitleTags struct {
	Language, Title                  string
	Forced, HearingImpaired, Default bool
}

// ReadSubtitleTags reads the words of a subtitle file's name past its
// video's, separated by dots, in any order and letter case: "forced" or
// "foreign", "sdh", "hi" or "cc" for the hearing impaired, "default", and
// the first word naming a language; the others make its title.
func ReadSubtitleTags(rest string) SubtitleTags {
	var tags SubtitleTags
	var title []string
	for word := range strings.SplitSeq(rest, ".") {
		word = strings.TrimSpace(word)
		switch strings.ToLower(word) {
		case "":
		case "forced", "foreign":
			tags.Forced = true
		case "sdh", "hi", "cc":
			tags.HearingImpaired = true
		case "default":
			tags.Default = true
		default:
			if tags.Language == "" && KnownLanguage(word) {
				tags.Language = word
			} else {
				title = append(title, word)
			}
		}
	}
	tags.Title = strings.Join(title, " ")
	return tags
}

// SubtitleNamed reports whether name, a subtitle file's name without its
// extension, begins with video, a video's name without its extension,
// followed by a dot or nothing, in any letter case, as Jellyfin matches
// the files beside a video; rest is what follows, which ReadSubtitleTags
// reads.
func SubtitleNamed(video, name string) (rest string, ok bool) {
	if len(name) < len(video) || !strings.EqualFold(name[:len(video)], video) {
		return "", false
	}
	rest = name[len(video):]
	if rest != "" && rest[0] != '.' {
		return "", false
	}
	return rest, true
}

// VideoStem names a video among those of a folder as SubtitleNamed
// compares names, in any letter case: its name without its extension,
// folded (see foldRune), and how long that name was before.
type VideoStem struct {
	Folded string
	length int
}

// foldRune returns the first, in Unicode's order, of the letters r is
// equal to in any letter case, so that two names strings.EqualFold tells
// equal are written the same once each of their letters went through it.
func foldRune(r rune) rune {
	if r < utf8.RuneSelf {
		if 'a' <= r && r <= 'z' {
			r -= 'a' - 'A'
		}
		return r
	}
	first := r
	for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
		first = min(first, other)
	}
	return first
}

// FoldVideoStem makes a key for a video's name without its extension.
func FoldVideoStem(name string) VideoStem {
	return VideoStem{strings.Map(foldRune, name), len(name)}
}

// SubtitlePrefixes yields the possible video names of a subtitle file
// without its extension, shortest first, with the remaining tags. A
// letter may change length when folded, so track the dots in both names.
func SubtitlePrefixes(name string) iter.Seq2[VideoStem, string] {
	return func(yield func(VideoStem, string) bool) {
		folded := strings.Map(foldRune, name)
		for i, j := 0, 0; ; i, j = i+1, j+1 {
			dot := strings.IndexByte(name[i:], '.')
			if dot < 0 {
				yield(VideoStem{folded, len(name)}, "")
				return
			}
			i, j = i+dot, j+strings.IndexByte(folded[j:], '.')
			if !yield(VideoStem{folded[:j], i}, name[i:]) {
				return
			}
		}
	}
}
