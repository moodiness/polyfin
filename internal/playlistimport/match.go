package playlistimport

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/moodiness/polyfin/internal/library"
)

// Matching an entry to a song.
//
// Strict first: the same ISRC when both have one; else the same title and
// artist, names folded (letter case, accents, punctuation, "&" for
// "and", and the artists a title or a name features left out), with
// lengths within strictDiff. An entry matched so is "matched".
//
// "Likely" is the same title and artist with a length a little further
// (within likelyDiff), or unknown on either side, or a title that differs
// only by what brackets or a dash add to it ("(Remastered)", "- Live"),
// or an entry without artist whose title and length match. A song found
// otherwise under the same titles and artist, too long or too short, is
// a candidate the user may choose, never chosen.
//
// Among songs that match as well, a song of a music folder comes first,
// then the one whose length is closest, then the one of the same album.

// rank is how a song matches an entry.
type rank int

const (
	rankNone rank = iota
	// rankWeak is a candidate the user may choose, never chosen.
	rankWeak
	rankLikely
	rankMatched
)

const (
	// strictDiff is how far apart the lengths of an entry and a song
	// matched may be: services round them, and files differ by their
	// silence.
	strictDiff = 3 * time.Second
	// likelyDiff is how far apart they may be for a likely match.
	likelyDiff = 10 * time.Second
	// maxCandidates is how many songs an entry keeps to choose from.
	maxCandidates = 5
)

var (
	// featuring is a title's or name's mention of the artists it
	// features: in brackets, or to its end.
	featuring = regexp.MustCompile(`(?i)\s*[(\[]\s*(?:feat\.?|ft\.?|featuring|with)\s[^)\]]*[)\]]|\s+(?:feat\.?|ft\.?|featuring)\s.*$`)
	// version is what brackets or a dash (a hyphen, an en or em dash)
	// add to a title: "(Remastered 2011)", "[Live]", "- Radio Edit".
	version = regexp.MustCompile(`\s*[(\[][^)\]]*[)\]]|\s+[-\x{2013}\x{2014}]\s+.*$`)
	// artistSeparator separates the artists a name gives together.
	artistSeparator = regexp.MustCompile(`(?i)\s*(?:[,;/+&×]|\s(?:x|and|feat\.?|ft\.?|featuring|vs\.?|with)\s)\s*`)
)

// fold is text compared: lower case, without accents nor apostrophes,
// "&" read "and", and anything else but letters and digits a single
// space.
func fold(text string) string {
	var b strings.Builder
	space := false
	for _, r := range norm.NFKD.String(strings.ToLower(strings.ReplaceAll(text, "&", " and "))) {
		switch {
		case unicode.Is(unicode.Mn, r), r == '\'', r == '\u2019', r == '\u02BC':
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		default:
			space = true
		}
	}
	return b.String()
}

// titleKey is a title folded without the artists it features.
func titleKey(title string) string { return fold(featuring.ReplaceAllString(title, "")) }

// looseKey is a title folded without what brackets or a dash add to it:
// the key the songs of music folders are first chosen by.
func looseKey(title string) string {
	if loose := fold(version.ReplaceAllString(featuring.ReplaceAllString(title, ""), "")); loose != "" {
		return loose
	}
	return titleKey(title)
}

// artistKeys are the artists names give, folded: each name whole, and
// each artist it names together.
func artistKeys(names ...string) map[string]bool {
	keys := map[string]bool{}
	for _, name := range names {
		if whole := fold(name); whole != "" {
			keys[whole] = true
		}
		for _, part := range artistSeparator.Split(name, -1) {
			if key := fold(part); key != "" {
				keys[key] = true
			}
		}
	}
	return keys
}

// firstArtist is the first artist a name gives, as written: what a search
// names.
func firstArtist(name string) string {
	return strings.TrimSpace(artistSeparator.Split(name, 2)[0])
}

// wanted is what an entry is matched by.
type wanted struct {
	title, loose string
	artists      map[string]bool
	duration     time.Duration
	isrc         string
	album        string
}

func wantedOf(e Entry) wanted {
	w := wanted{title: titleKey(e.Title), loose: looseKey(e.Title), duration: e.Duration, isrc: e.ISRC, album: fold(e.Album)}
	if e.Artist != "" {
		w.artists = artistKeys(e.Artist)
	}
	return w
}

// songArtists are the artists a song names, folded.
func songArtists(song library.Item) map[string]bool {
	names := make([]string, 0, len(song.Artists)+len(song.AlbumArtists))
	for _, c := range song.Artists {
		names = append(names, c.Name)
	}
	if len(names) == 0 {
		for _, c := range song.AlbumArtists {
			names = append(names, c.Name)
		}
	}
	return artistKeys(names...)
}

// rankOf is how song matches w.
func (w wanted) rankOf(song library.Item) rank {
	sameISRC := w.isrc != "" && song.ISRC != "" && strings.EqualFold(w.isrc, song.ISRC)
	if sameISRC {
		return rankMatched
	}
	title := w.title != "" && w.title == titleKey(song.Name)
	if !title && (w.loose == "" || w.loose != looseKey(song.Name)) {
		return rankNone
	}
	known := w.duration > 0 && song.Runtime > 0
	diff := (w.duration - song.Runtime).Abs()
	if len(w.artists) == 0 {
		switch {
		case !title:
			return rankNone
		case known && diff <= strictDiff:
			return rankLikely
		}
		return rankWeak
	}
	if !overlap(w.artists, songArtists(song)) {
		return rankNone
	}
	r := rankWeak
	switch {
	case !known:
		r = rankLikely
	case diff <= strictDiff && title:
		r = rankMatched
	case diff <= likelyDiff:
		r = rankLikely
	}
	// Two ISRCs that differ are two recordings: the same names make the
	// song likely at most.
	if r == rankMatched && w.isrc != "" && song.ISRC != "" {
		r = rankLikely
	}
	return r
}

func overlap(a, b map[string]bool) bool {
	for key := range a {
		if b[key] {
			return true
		}
	}
	return false
}

// candidate is a song an entry may be matched to, and how.
type candidate struct {
	song library.Item
	rank rank
}

// better orders candidates, best first: by rank, a music folder's first,
// the closest length, the same album.
func (w wanted) better(a, b candidate) int {
	if c := cmp.Compare(b.rank, a.rank); c != 0 {
		return c
	}
	if a.song.LocalFolder != b.song.LocalFolder {
		if a.song.LocalFolder {
			return -1
		}
		return 1
	}
	if w.duration > 0 {
		if c := cmp.Compare((w.duration - a.song.Runtime).Abs(), (w.duration - b.song.Runtime).Abs()); c != 0 {
			return c
		}
	}
	sameA, sameB := w.album != "" && fold(a.song.Album) == w.album, w.album != "" && fold(b.song.Album) == w.album
	switch {
	case sameA && !sameB:
		return -1
	case sameB && !sameA:
		return 1
	}
	return 0
}

// candidates ranks songs for w, best first, those that match not at all
// left out, each song once, maxCandidates at most.
func (w wanted) candidates(songs []library.Item) []candidate {
	var found []candidate
	for _, song := range songs {
		if r := w.rankOf(song); r > rankNone && !slices.ContainsFunc(found, func(c candidate) bool { return c.song.ID == song.ID }) {
			found = append(found, candidate{song: song, rank: r})
		}
	}
	slices.SortStableFunc(found, w.better)
	return found[:min(len(found), maxCandidates)]
}

// searchTerm is what the music addons are asked for an entry: its first
// artist and its title, without the artists it features.
func searchTerm(e Entry) string {
	title := strings.TrimSpace(featuring.ReplaceAllString(e.Title, ""))
	if artist := firstArtist(e.Artist); artist != "" {
		return artist + " " + title
	}
	return title
}
