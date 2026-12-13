package jellyfin

import (
	"net/http"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/mediasegments"
)

// An episode of an anime as releases often cut it in chapters numbered
// only: a cold open of 99 s, the opening song of 90 s, the two halves, and
// the ending song with its title card, 95 s.
var numberedCut = lasting(1_435_267, chapter("Chapter 01", 0, 99_099), chapter("Chapter 02", 99_099, 189_106),
	chapter("Chapter 03", 189_106, 843_009), chapter("Chapter 04", 843_009, 1_340_089), chapter("Chapter 05", 1_340_089, 1_435_267))

// Chapters numbered only give the intro and the credits a song's length
// tells: within the first third, then the last, the chapter closest to a
// minute and a half of each, so that a cold open as long plays. Chapters
// with a name, the middle third and an unknown length give none.
func TestSongChapters(t *testing.T) {
	t.Parallel()
	song := func(kind mediasegments.Type, from, to int64) mediasegments.Segment {
		return mediasegments.Segment{Type: kind, Start: ms(from), End: ms(to), Origin: mediasegments.Origin{Found: mediasegments.InChapters}}
	}
	renamed := func(analysis media.Analysis, names ...string) media.Analysis {
		analysis.Chapters = slices.Clone(analysis.Chapters)
		for i, name := range names {
			analysis.Chapters[i].Title = name
		}
		return analysis
	}
	songs := []mediasegments.Segment{song(mediasegments.Intro, 99_099, 189_106), song(mediasegments.Outro, 1_340_089, 1_435_267)}
	for _, test := range []struct {
		name     string
		analysis media.Analysis
		want     []mediasegments.Segment
	}{
		{"a cold open, then the song", numberedCut, songs},
		{"the cold open shorter than a song", lasting(1_435_309, chapter("Chapter 01", 0, 80_080), chapter("Chapter 02", 80_080, 170_045),
			chapter("Chapter 03", 170_045, 686_060), chapter("Chapter 04", 686_060, 1_340_589), chapter("Chapter 05", 1_340_589, 1_435_309)),
			[]mediasegments.Segment{song(mediasegments.Intro, 80_080, 170_045), song(mediasegments.Outro, 1_340_589, 1_435_309)}},
		{"numbers, times and other languages", renamed(numberedCut, "", "02", "00:03:09.106", "Chapitre 4", "Kapitel 5"), songs},
		{"a chapter named", renamed(numberedCut, "Chapter 01", "Chapter 02", "Part A"), nil},
		{"a song in the middle third", lasting(1_440_000, chapter("Chapter 1", 0, 600_000), chapter("Chapter 2", 600_000, 690_000),
			chapter("Chapter 3", 690_000, 1_440_000)), nil},
		{"chapters of a movie", lasting(7_200_000, chapter("Chapter 1", 0, 400_000), chapter("Chapter 2", 400_000, 7_200_000)), nil},
		{"an unknown length", media.Analysis{Chapters: numberedCut.Chapters}, nil},
	} {
		if got := songChapters(test.analysis); !slices.Equal(got, test.want) {
			t.Errorf("%s: got %v, want %v", test.name, got, test.want)
		}
	}
}

// An anime's episode whose version has chapters numbered only takes their
// songs as its intro and credits, after its chapters' names and the
// databases: the database's intro wins, and the song gives the credits the
// database times past the version's end. The version says it has segments
// with no database asked. An episode of another series takes none, its
// chapters a minute and a half long being as likely its story.
func TestNumberedChaptersGiveAnAnimesSongs(t *testing.T) {
	t.Parallel()
	intro, credits := spanMS("Intro", 99_099, 189_106), spanMS("Outro", 1_340_089, 1_434_267)
	for _, test := range []struct {
		name      string
		setup     func(t *testing.T) skipSetup
		want      []span
		databases bool
	}{
		{"an anime, no database", func(t *testing.T) skipSetup { return skippingWith(t, animeSegmentMapping(t)) },
			[]span{intro, credits}, false},
		{"an anime, the database's intro", func(t *testing.T) skipSetup {
			return skippingWith(t, animeSegmentMapping(t), mediasegments.TheIntroDB)
		}, []span{spanMS("Intro", 321_400, 400_400), credits}, true},
		{"another series", func(t *testing.T) skipSetup { return skipping(t) }, nil, false},
	} {
		p := test.setup(t)
		versions := p.versions(t, p.third)
		p.storeAnalysis(t, versions[0], numberedCut)
		if got := spans(p.segments(t, "/MediaSegments/"+versions[0].ID.String())); !slices.Equal(got, test.want) {
			t.Errorf("%s: got %v, want %v", test.name, got, test.want)
		}
		if test.databases || test.want == nil {
			continue
		}
		p.listed(t, p.user, p.third)
		var episode BaseItemDto
		if status := p.get(t, "/Items/"+p.third, p.token, &episode); status != http.StatusOK || episode.MediaSources == nil {
			t.Fatalf("%s: episode %d", test.name, status)
		}
		if source := (*episode.MediaSources)[0]; !source.HasSegments {
			t.Errorf("%s: the version says it has no segments: %+v", test.name, source)
		}
	}
}
