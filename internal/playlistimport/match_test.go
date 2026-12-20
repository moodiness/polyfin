package playlistimport

import (
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// song is a song as the library describes it.
func song(id byte, title string, artists []string, length time.Duration, isrc string, local bool) library.Item {
	credits := make([]library.Credit, len(artists))
	for i, name := range artists {
		credits[i] = library.Credit{Name: name}
	}
	return library.Item{ID: accounts.ID{id}, Name: title, Artists: credits, Runtime: length, ISRC: isrc, LocalFolder: local, Album: "Night Ferry"}
}

// Names are compared folded: letter case, accents, punctuation, "&" and
// "and", and the artists a title or a name features.
func TestNamesAreComparedFolded(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ a, b string }{
		{"Café Noir", "cafe noir"},
		{"Rock & Roll Night", "rock and roll night"},
		{"Don't Stop!", "dont stop"},
		{"Paper Lanterns (feat. Amber Club)", "Paper Lanterns"},
		{"Paper Lanterns [ft. Amber Club]", "Paper Lanterns"},
		{"Paper Lanterns featuring Amber Club", "paper lanterns"},
		{"Ｆｕｌｌ Ｗｉｄｔｈ", "full width"},
	} {
		if titleKey(c.a) != titleKey(c.b) {
			t.Errorf("%q and %q differ: %q, %q", c.a, c.b, titleKey(c.a), titleKey(c.b))
		}
	}
	if titleKey("Paper Lanterns (Live)") == titleKey("Paper Lanterns") {
		t.Error("a live version is the same title")
	}
	if looseKey("Paper Lanterns - Remastered 2011") != looseKey("Paper Lanterns (Live)") {
		t.Error("versions are not left out of the loose key")
	}
	keys := artistKeys("Velmor & Amber Club feat. Tide Choir")
	for _, name := range []string{"velmor", "amber club", "tide choir", "velmor and amber club feat tide choir"} {
		if !keys[name] {
			t.Errorf("%q not among %v", name, keys)
		}
	}
}

// Matching is strict first: the same ISRC whatever the names; else the
// same title and artist within a few seconds; likely a little further,
// without a length, or another version of the title; possible only when
// too far apart; nothing for another artist.
func TestEntriesMatchSongs(t *testing.T) {
	t.Parallel()
	entry := Entry{Title: "Paper Lanterns (feat. Amber Club)", Artist: "Velmor, Amber Club", Duration: 215 * time.Second}
	for _, c := range []struct {
		name  string
		entry Entry
		song  library.Item
		want  rank
	}{
		{"same names and length", entry, song(1, "Paper Lanterns", []string{"Velmor"}, 214*time.Second, "", false), rankMatched},
		{"a featured artist names the song", entry, song(1, "PAPER LANTERNS", []string{"Amber Club"}, 217*time.Second, "", false), rankMatched},
		{"three seconds off", entry, song(1, "Paper Lanterns", []string{"Velmor"}, 218*time.Second, "", false), rankMatched},
		{"eight seconds off", entry, song(1, "Paper Lanterns", []string{"Velmor"}, 223*time.Second, "", false), rankLikely},
		{"a minute off", entry, song(1, "Paper Lanterns", []string{"Velmor"}, 275*time.Second, "", false), rankWeak},
		{"no length", entry, song(1, "Paper Lanterns", []string{"Velmor"}, 0, "", false), rankLikely},
		{"another version", entry, song(1, "Paper Lanterns (Live)", []string{"Velmor"}, 215*time.Second, "", false), rankLikely},
		{"another artist", entry, song(1, "Paper Lanterns", []string{"Tide Choir"}, 215*time.Second, "", false), rankNone},
		{"another title", entry, song(1, "Glass Harbour", []string{"Velmor"}, 215*time.Second, "", false), rankNone},
		{"the same ISRC under other names", Entry{Title: "Lanternes", Artist: "Velmor", ISRC: "USAB12600001"},
			song(1, "Paper Lanterns", []string{"Somebody"}, time.Minute, "USAB12600001", false), rankMatched},
		{"another ISRC, the same names", Entry{Title: "Paper Lanterns", Artist: "Velmor", ISRC: "USAB12600001", Duration: 215 * time.Second},
			song(1, "Paper Lanterns", []string{"Velmor"}, 215*time.Second, "USAB12600002", false), rankLikely},
		{"no artist, the same title and length", Entry{Title: "Paper Lanterns", Duration: 215 * time.Second},
			song(1, "Paper Lanterns", []string{"Velmor"}, 216*time.Second, "", false), rankLikely},
		{"no artist, no length", Entry{Title: "Paper Lanterns"}, song(1, "Paper Lanterns", []string{"Velmor"}, 216*time.Second, "", false), rankWeak},
	} {
		if got := wantedOf(c.entry).rankOf(&c.song); got != c.want {
			t.Errorf("%s: rank %d, want %d", c.name, got, c.want)
		}
	}
}

// What a dash or brackets add to a title that names the same recording,
// a remaster or the release the song comes from, does not count; other
// versions stay likely, whichever dash a service writes.
func TestRemastersAreTheSameRecording(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		entry, song string
		want        rank
	}{
		{"Paper Lanterns - Remastered 2011", "Paper Lanterns", rankMatched},
		{"Paper Lanterns - 2017 Remaster", "Paper Lanterns (Remastered)", rankMatched},
		{"Paper Lanterns", "Paper Lanterns [Digitally Remastered Version]", rankMatched},
		{"Paper Lanterns \u2013 From the Motion Picture \"Night Ferry\"", "Paper Lanterns", rankMatched},
		{"Paper Lanterns - Remastered 2011", "Paper Lanterns - Live", rankLikely},
		{"Paper Lanterns - Single Version, 2017 Remaster", "Paper Lanterns", rankLikely},
		{"Paper Lanterns \u2010 Radio Edit", "Paper Lanterns", rankLikely},
		{"Paper Lanterns \u2212 Acoustic", "Paper Lanterns (Remastered)", rankLikely},
	} {
		w := wantedOf(Entry{Title: c.entry, Artist: "Velmor", Duration: 215 * time.Second})
		if got := w.rankOf(new(song(1, c.song, []string{"Velmor"}, 216*time.Second, "", false))); got != c.want {
			t.Errorf("%q for %q: rank %d, want %d", c.song, c.entry, got, c.want)
		}
	}
}

// A title of symbols only, such as an emoji, matches the same symbols
// written with or without a variation selector; other symbols by the
// same artist, as long, are likely the song on the same album, and
// possible on another, never matched.
func TestTitlesOfSymbolsMatch(t *testing.T) {
	t.Parallel()
	heart := Entry{Title: "\u2764\ufe0f", Artist: "Velmor;Amber Club;Tide Choir", Album: "Night Ferry", Duration: 189 * time.Second}
	elsewhere := song(1, "\u2661", []string{"Velmor"}, 189*time.Second, "", false)
	elsewhere.Album = "Glass Harbour"
	for _, c := range []struct {
		name  string
		entry Entry
		song  library.Item
		want  rank
	}{
		{"the same symbol", heart, song(1, "\u2764", []string{"Velmor, Amber Club & Tide Choir"}, 190*time.Second, "", false), rankMatched},
		{"another symbol on the same album", heart, song(1, "\u2661", []string{"Amber Club"}, 187*time.Second, "", false), rankLikely},
		{"another symbol on another album", heart, elsewhere, rankWeak},
		{"another symbol, longer", heart, song(1, "\u2661", []string{"Velmor"}, 200*time.Second, "", false), rankNone},
		{"another symbol, another artist", heart, song(1, "\u2661", []string{"Somebody"}, 189*time.Second, "", false), rankNone},
		{"a title of words", heart, song(1, "Heart", []string{"Velmor"}, 189*time.Second, "", false), rankNone},
		{"words for symbols", Entry{Title: "Heart", Artist: "Velmor", Duration: 189 * time.Second},
			song(1, "\u2661", []string{"Velmor"}, 189*time.Second, "", false), rankNone},
		{"a version alone for symbols", Entry{Title: "(Remastered)", Artist: "Velmor", Duration: 189 * time.Second},
			song(1, "\u2661", []string{"Velmor"}, 189*time.Second, "", false), rankNone},
		{"another symbol without artist", Entry{Title: "\u2764", Album: "Night Ferry", Duration: 189 * time.Second},
			song(1, "\u2661", []string{"Velmor"}, 189*time.Second, "", false), rankNone},
	} {
		if got := wantedOf(c.entry).rankOf(&c.song); got != c.want {
			t.Errorf("%s: rank %d, want %d", c.name, got, c.want)
		}
	}
	// Two other symbols as long on the album: the user chooses.
	w := wantedOf(Entry{Title: "\u2728", Artist: "Velmor", Album: "Night Ferry", Duration: 53 * time.Second})
	sparkle, planet := song(1, "*\u2727", []string{"Velmor"}, 54*time.Second, "", false), song(2, "\u29b5", []string{"Velmor"}, 54*time.Second, "", false)
	if m := matchedOf(w.candidates([]*library.Item{&planet, &sparkle, &planet})); m.Status != StatusNotFound || len(m.Candidates) != 2 ||
		m.Candidates[0].Match != "possible" {
		t.Errorf("two other symbols: %+v", m)
	}
	if m := matchedOf(w.candidates([]*library.Item{&sparkle})); m.Status != StatusLikely {
		t.Errorf("one other symbol: %+v", m)
	}
}

// Among songs that match as well, a music folder's comes first, then the
// closest length; the best is chosen when it matches or likely, and the
// others stay candidates.
func TestTheBestCandidateIsChosen(t *testing.T) {
	t.Parallel()
	w := wantedOf(Entry{Title: "Paper Lanterns", Artist: "Velmor", Duration: 215 * time.Second})
	addon := song(1, "Paper Lanterns", []string{"Velmor"}, 215*time.Second, "", false)
	local := song(2, "Paper Lanterns", []string{"Velmor"}, 217*time.Second, "", true)
	live := song(3, "Paper Lanterns (Live)", []string{"Velmor"}, 215*time.Second, "", true)
	other := song(4, "Paper Lanterns", []string{"Tide Choir"}, 215*time.Second, "", true)
	m := matchedOf(w.candidates([]*library.Item{&addon, &live, &other, &local, &addon}))
	if m.Status != StatusMatched || m.Item == nil || *m.Item != local.ID {
		t.Fatalf("chosen %+v", m)
	}
	if len(m.Candidates) != 3 || m.Candidates[1].Item != addon.ID || m.Candidates[2].Item != live.ID || m.Candidates[2].Match != StatusLikely ||
		!m.Candidates[0].Local || m.Candidates[0].Artist != "Velmor" {
		t.Errorf("candidates %+v", m.Candidates)
	}
	weak := matchedOf(w.candidates([]*library.Item{new(song(5, "Paper Lanterns", []string{"Velmor"}, 400*time.Second, "", false))}))
	if weak.Status != StatusNotFound || weak.Item != nil || len(weak.Candidates) != 1 || weak.Candidates[0].Match != "possible" {
		t.Errorf("a possible song alone: %+v", weak)
	}
}

// The addons are asked for an entry's first artist and its title, without
// the artists it features.
func TestSearchTerms(t *testing.T) {
	t.Parallel()
	if got := searchTerm(Entry{Title: "Paper Lanterns (feat. Amber Club)", Artist: "Velmor & Tide Choir"}); got != "Velmor Paper Lanterns" {
		t.Errorf("term %q", got)
	}
	if got := searchTerm(Entry{Title: "Paper Lanterns"}); got != "Paper Lanterns" {
		t.Errorf("term without artist %q", got)
	}
}

// Searches wider than the first: the title without what a dash or
// brackets add to it, the album, then the title alone; none twice, and
// none of the title alone when it is symbols.
func TestWiderSearches(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		entry Entry
		want  []widerSearch
	}{
		{Entry{Title: "Paper Lanterns (feat. Amber Club) - Remastered 2011", Artist: "Velmor;Amber Club", Album: "Night Ferry (Deluxe)"},
			[]widerSearch{{term: "Velmor Paper Lanterns"}, {term: "Velmor Night Ferry", album: true}, {term: "Paper Lanterns"}}},
		{Entry{Title: "Night Ferry", Artist: "Velmor", Album: "Night Ferry"},
			[]widerSearch{{term: "Velmor Night Ferry", album: true}, {term: "Night Ferry"}}},
		{Entry{Title: "\u2764\ufe0f", Artist: "Velmor", Album: "Night Ferry"}, []widerSearch{{term: "Velmor Night Ferry", album: true}}},
		{Entry{Title: "Paper Lanterns - Live"}, []widerSearch{{term: "Paper Lanterns"}}},
		{Entry{Title: "Paper Lanterns"}, nil},
	} {
		if got := widerSearches(c.entry); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %+v, want %+v", c.entry, got, c.want)
		}
	}
}
