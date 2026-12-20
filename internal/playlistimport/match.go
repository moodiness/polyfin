package playlistimport

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// Matching an entry to a song.
//
// Strict first: the same ISRC when both have one; else the same title and
// artist, names folded (letter case, accents, punctuation, "&" for
// "and", and the artists a title or a name features left out, and what
// brackets or a dash add to a title that names the same recording, such
// as "- Remastered 2011"), with lengths within strictDiff. An entry
// matched so is "matched".
//
// "Likely" is the same title and artist with a length a little further
// (within likelyDiff), or unknown on either side, or a title that differs
// only by what brackets or a dash add to it ("(Live)", "- Radio Edit"),
// or an entry without artist whose title and length match, or a title
// of symbols only (such as an emoji) that the song writes with other
// symbols, by the same artist, on the same album and as long, unless
// two such songs fit. A song found otherwise under the same titles and
// artist, too long or too short, is a candidate the user may choose,
// never chosen.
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
	// version is what brackets or a dash (a hyphen, a minus sign, or
	// another of Unicode's dashes) add to a title: "(Remastered 2011)",
	// "[Live]", "- Radio Edit".
	version = regexp.MustCompile(`\s*[(\[][^)\]]*[)\]]|\s+[-\x{2010}-\x{2015}\x{2212}]\s+.*$`)
	// sameRecording is what version adds, folded, that names the same
	// recording: a remaster ("Remastered 2011", "2017 Remaster",
	// "Digitally Remastered Version"), or the release it comes from
	// ("From the Motion Picture …").
	sameRecording = regexp.MustCompile(`^(?:(?:\d{4} )?(?:digital(?:ly)? )?remaster(?:ed)?(?: \d{4})?(?: version)?|from .+)$`)
	// artistSeparator separates the artists a name gives together.
	artistSeparator = regexp.MustCompile(`(?i)\s*(?:[,;/+&×]|\s(?:x|and|feat\.?|ft\.?|featuring|vs\.?|with)\s)\s*`)
)

// fold is text compared: lower case, without accents nor apostrophes,
// "&" read "and", and anything else but letters and digits a single
// space.
func fold(text string) string {
	var b strings.Builder
	b.Grow(len(text))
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

// Most titles name neither a featured artist nor a version. Avoid a
// regexp replacement (and a copy of the title) when neither can occur.
func withoutFeatures(title string) string {
	if !strings.ContainsAny(title, "fFwW") {
		return title
	}
	return featuring.ReplaceAllString(title, "")
}

func mayHaveVersion(title string) bool {
	return strings.ContainsAny(title, "([-‐‑‒–—―−")
}

// titleKey is a title folded without the artists it features.
func titleKey(title string) string { return fold(withoutFeatures(title)) }

// recordingKey folds a title already stripped of featured artists,
// removing only the versions that name the same recording.
func recordingKey(title string) string {
	return fold(version.ReplaceAllStringFunc(title, func(added string) string {
		if sameRecording.MatchString(fold(added)) {
			return ""
		}
		return added
	}))
}

// looseTitle is a title without the artists it features nor what
// brackets or a dash add to it, as written; the title whole when nothing
// is left.
func looseTitle(title string) string {
	title = strings.TrimSpace(withoutFeatures(title))
	if loose := strings.TrimSpace(version.ReplaceAllString(title, "")); fold(loose) != "" {
		return loose
	}
	return title
}

// looseKey is a title folded without what brackets or a dash add to it:
// the key the songs of music folders are first chosen by.
func looseKey(title string) string {
	title = withoutFeatures(title)
	if mayHaveVersion(title) {
		if loose := fold(version.ReplaceAllString(title, "")); loose != "" {
			return loose
		}
	}
	return fold(title)
}

// symbols is a title of symbols only, such as an emoji, as compared:
// without its spaces, variation selectors and joiners, which the same
// symbols are written with or without. Empty for a title that holds a
// letter or a digit.
func symbols(title string) string {
	title = withoutFeatures(title)
	if fold(title) != "" {
		return ""
	}
	var b strings.Builder
	for _, r := range norm.NFKC.String(title) {
		if !unicode.IsSpace(r) && !unicode.Is(unicode.Variation_Selector, r) && r != '\u200D' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// artistKeys are the artists names give, folded: each name whole, and
// each artist it names together.
func artistKeys(names ...string) map[string]bool {
	keys := map[string]bool{}
	for _, name := range names {
		if whole := fold(name); whole != "" {
			keys[whole] = true
		}
		parts := artistSeparator.Split(name, -1)
		if len(parts) == 1 {
			continue
		}
		for _, part := range parts {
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
	title, recording, loose, symbols string
	artists                          map[string]bool
	duration                         time.Duration
	isrc                             string
	album, looseAlbum                string
}

func wantedOf(e Entry) wanted {
	title := withoutFeatures(e.Title)
	key := fold(title)
	w := wanted{title: key, recording: key, loose: key, duration: e.Duration, isrc: strings.ToUpper(e.ISRC)}
	if mayHaveVersion(title) {
		w.recording, w.loose = recordingKey(title), looseKey(e.Title)
	}
	if key == "" {
		w.symbols = symbols(e.Title)
	}
	if e.Album != "" {
		w.album, w.looseAlbum = fold(e.Album), looseKey(e.Album)
	}
	if e.Artist != "" {
		w.artists = artistKeys(e.Artist)
	}
	return w
}

// hasArtist checks the whole credit before splitting shared credits.
func (w wanted) hasArtist(song *library.Item) bool {
	credits := song.Artists
	if len(credits) == 0 {
		credits = song.AlbumArtists
	}
	for _, c := range credits {
		if w.artists[fold(c.Name)] {
			return true
		}
		for _, part := range artistSeparator.Split(c.Name, -1) {
			if w.artists[fold(part)] {
				return true
			}
		}
	}
	return false
}

// rankOf is how song matches w.
func (w wanted) rankOf(song *library.Item) rank {
	sameISRC := w.isrc != "" && song.ISRC != "" && strings.EqualFold(w.isrc, song.ISRC)
	if sameISRC {
		return rankMatched
	}
	name := withoutFeatures(song.Name)
	key := fold(name)
	title := w.title != "" && w.title == key
	if !title && w.recording != "" {
		recording := key
		if mayHaveVersion(name) {
			recording = recordingKey(name)
		}
		title = w.recording == recording
	}
	if w.symbols != "" {
		other := symbols(song.Name)
		if other == "" {
			return rankNone
		}
		if other != w.symbols {
			return w.otherSymbols(song)
		}
		title = true
	}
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
	if !w.hasArtist(song) {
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

// otherSymbols is how a song whose title is other symbols matches w, a
// title of symbols only: services and addons write some symbols each
// their own way (a heart filled or not, a planet or a circle), so the
// same artist's song as long is likely the one on the same album, and
// possible on another; never matched.
func (w wanted) otherSymbols(song *library.Item) rank {
	if len(w.artists) == 0 || w.duration <= 0 || song.Runtime <= 0 || (w.duration-song.Runtime).Abs() > strictDiff ||
		!w.hasArtist(song) {
		return rankNone
	}
	if w.looseAlbum != "" && w.looseAlbum == looseKey(song.Album) {
		return rankLikely
	}
	return rankWeak
}

// sameAlbum reports whether an album an addon found is the one w names:
// its title the same once what brackets or a dash add to it is left
// out, and its artist one of w's, when it names one.
func (w wanted) sameAlbum(title, artist string) bool {
	return w.looseAlbum != "" && looseKey(title) == w.looseAlbum && (artist == "" || len(w.artists) == 0 || overlap(w.artists, artistKeys(artist)))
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
	song *library.Item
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
// left out, each song once, maxCandidates at most. Songs titled with
// other symbols are likely only while one title fits: two (a sparkle and
// a planet as long, say) leave the choice to the user.
func (w wanted) candidates(songs []*library.Item) []candidate {
	var found []candidate
	others := map[string]bool{}
	seen := map[accounts.ID]bool{}
	for _, song := range songs {
		if seen[song.ID] {
			continue
		}
		if r := w.rankOf(song); r > rankNone {
			seen[song.ID] = true
			found = append(found, candidate{song: song, rank: r})
			if w.symbols != "" && r == rankLikely {
				if other := symbols(song.Name); other != w.symbols {
					others[other] = true
				}
			}
		}
	}
	if len(others) > 1 {
		for i, c := range found {
			if others[symbols(c.song.Name)] && c.rank == rankLikely {
				found[i].rank = rankWeak
			}
		}
	}
	slices.SortStableFunc(found, w.better)
	return found[:min(len(found), maxCandidates)]
}

// searchTerm is what the music addons are asked for an entry: its first
// artist and its title, without the artists it features.
func searchTerm(e Entry) string {
	return withArtist(e, strings.TrimSpace(withoutFeatures(e.Title)))
}

// withArtist is text after an entry's first artist, when it names one.
func withArtist(e Entry, text string) string {
	if artist := firstArtist(e.Artist); artist != "" {
		return artist + " " + text
	}
	return text
}

// widerSearch is a search wider than searchTerm's: of songs, or, when
// album is set, of the album an entry names, whose songs are then read
// from its page.
type widerSearch struct {
	term  string
	album bool
}

// widerSearches are the searches asked, one after the other, for an
// entry that searchTerm found nothing likely for:
//
//   - its first artist and its title without what brackets or a dash
//     add to it, when they add something ("- Remastered 2011");
//   - its first artist and its album, without what brackets or a dash
//     add to it, for the songs of that album: a song named after its
//     album, or titled with symbols another way, is seldom among the
//     songs the search finds;
//   - its title alone, without what brackets or a dash add to it, when
//     it has an artist and a title of words: the artist's name as
//     written may lead the search away.
func widerSearches(e Entry) []widerSearch {
	var wider []widerSearch
	seen := map[string]bool{strings.ToLower(searchTerm(e)): true}
	addSong := func(term string) {
		if key := strings.ToLower(term); !seen[key] {
			seen[key] = true
			wider = append(wider, widerSearch{term: term})
		}
	}
	title := looseTitle(e.Title)
	addSong(withArtist(e, title))
	if e.Album != "" {
		wider = append(wider, widerSearch{term: withArtist(e, looseTitle(e.Album)), album: true})
	}
	if e.Artist != "" && fold(title) != "" {
		addSong(title)
	}
	return wider
}
