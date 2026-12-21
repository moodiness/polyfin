package plays

import (
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// listensOf lists the listens changes tell.
func listensOf(changes []Change) []Listen {
	var found []Listen
	for _, c := range changes {
		if l, ok := ListenOf(c); ok {
			found = append(found, l)
		}
	}
	return found
}

// songOf is a song of length, zero when unknown.
func songOf(length time.Duration) Title {
	return Title{Item: accounts.ID{0x41}, Kind: Song, Name: "Low Tide", Artist: "Sine Quartet", Length: length,
		Artists: []Artist{{ID: accounts.ID{0x42}, Name: "Sine Quartet"}}, AlbumID: accounts.ID{0x43}, Album: "Tone Studies"}
}

// A song is a listen once it played for half its length or 4 minutes,
// whichever comes first, as a scrobble; a song of 30 seconds or less never
// is, and one of unknown length needs 4 minutes.
func TestASongIsListenedToByTheRuleOfScrobbles(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name           string
		length, played time.Duration
		want           bool
	}{
		{"half of a short song", 3 * time.Minute, 90 * time.Second, true},
		{"less than half", 3 * time.Minute, 80 * time.Second, false},
		{"4 minutes of a long song", 20 * time.Minute, 4 * time.Minute, true},
		{"under 4 minutes of a long song", 20 * time.Minute, 230 * time.Second, false},
		{"a song of 30 seconds played whole", 30 * time.Second, 30 * time.Second, false},
		{"unknown length, 4 minutes", 0, 4 * time.Minute, true},
		{"unknown length, 3 minutes", 0, 3 * time.Minute, false},
	} {
		c := newClock()
		tracker, told := c.tracker(t)
		song := songOf(test.length)
		tracker.Report(report(ReportStart, song, 0, false, ""))
		for played := time.Duration(0); played < test.played; {
			step := min(10*time.Second, test.played-played)
			c.advance(step)
			played += step
			tracker.Report(report(ReportProgress, song, played, false, ""))
		}
		tracker.Report(report(ReportStop, song, test.played, false, ""))
		listens := listensOf(*told)
		if got := len(listens) == 1; got != test.want {
			t.Errorf("%s: listened %v, want %v", test.name, got, test.want)
			continue
		}
		if test.want && (listens[0].Played != test.played || listens[0].Song != song.Item || listens[0].Album != "Tone Studies" ||
			len(listens[0].Artists) != 1 || listens[0].User != alice) {
			t.Errorf("%s: %+v", test.name, listens[0])
		}
	}
}

// Only the time a song plays counts: a pause, reported or not, and a seek
// forward add nothing; after a seek back, the song counts as it plays on.
func TestOnlyTheTimeASongPlaysCounts(t *testing.T) {
	t.Parallel()
	c := newClock()
	tracker, told := c.tracker(t)
	song := songOf(4 * time.Minute)
	tracker.Report(report(ReportStart, song, 0, false, ""))
	c.advance(60 * time.Second)
	tracker.Report(report(ReportProgress, song, 60*time.Second, true, ""))
	// Paused ten minutes, as reported.
	c.advance(10 * time.Minute)
	tracker.Report(report(ReportProgress, song, 60*time.Second, false, ""))
	// A pause the app did not report: the position stays.
	c.advance(5 * time.Minute)
	tracker.Report(report(ReportProgress, song, 60*time.Second, false, ""))
	// A seek forward to the end.
	c.advance(10 * time.Second)
	tracker.Report(report(ReportStop, song, 230*time.Second, false, ""))
	if listens := listensOf(*told); len(listens) != 0 {
		t.Errorf("listens of a song played 70 seconds of 4 minutes: %+v", listens)
	}
	// Played again, seeking back after 100 seconds, then 30 more.
	*told = nil
	tracker.Report(report(ReportStart, song, 0, false, ""))
	c.advance(100 * time.Second)
	tracker.Report(report(ReportProgress, song, 100*time.Second, false, ""))
	tracker.Report(report(ReportProgress, song, 0, false, ""))
	c.advance(30 * time.Second)
	tracker.Report(report(ReportStop, song, 30*time.Second, false, ""))
	listens := listensOf(*told)
	if len(listens) != 1 || listens[0].Played != 130*time.Second {
		t.Errorf("listens of a song played 130 seconds of 4 minutes, a seek back between: %+v", listens)
	}
}

// A song started again, as one repeated, is a listen of its own; a song
// a device left for another without a stop counts until then; a guest's
// song through a share link, an audiobook and a podcast's episode are no
// listens.
func TestRepeatsCountAndGuestsDoNot(t *testing.T) {
	t.Parallel()
	c := newClock()
	tracker, told := c.tracker(t)
	song := songOf(3 * time.Minute)
	for range 2 {
		tracker.Report(report(ReportStart, song, 0, false, ""))
		c.advance(3 * time.Minute)
		tracker.Report(report(ReportProgress, song, 3*time.Minute, false, ""))
	}
	next := songOf(3 * time.Minute)
	next.Item = accounts.ID{0x44}
	tracker.Report(report(ReportStart, next, 0, false, ""))
	c.advance(time.Minute)
	tracker.Report(report(ReportStop, next, time.Minute, false, ""))
	listens := listensOf(*told)
	if len(listens) != 2 || listens[0].Song != song.Item || listens[1].Song != song.Item || !listens[1].Started.After(listens[0].Started) {
		t.Errorf("listens: %+v, want the song twice, the next one not", listens)
	}

	*told = nil
	guest := report(ReportStart, song, 0, false, "")
	guest.Shared = true
	tracker.Report(guest)
	c.advance(3 * time.Minute)
	guest.Kind, guest.Position = ReportStop, 3*time.Minute
	tracker.Report(guest)
	if listens := listensOf(*told); len(listens) != 0 {
		t.Errorf("a guest's song: %+v, want no listen", listens)
	}

	book := Title{Item: accounts.ID{0x45}, Kind: Audiobook, Name: "Chapter One", Length: 30 * time.Minute}
	episode := songOf(20 * time.Minute)
	episode.Item, episode.Podcast = accounts.ID{0x46}, true
	for _, title := range []Title{book, episode} {
		*told = nil
		tracker.Report(report(ReportStart, title, 0, false, ""))
		c.advance(5 * time.Minute)
		tracker.Report(report(ReportStop, title, 5*time.Minute, false, ""))
		if listens := listensOf(*told); len(listens) != 0 {
			t.Errorf("%s played 5 minutes: %+v, want no listen", title.Name, listens)
		}
	}
}

func TestServerTimedSongKeepsTheTimeBetweenSamples(t *testing.T) {
	t.Parallel()
	c := newClock()
	tracker, told := c.tracker(t)
	song := songOf(32 * time.Second)
	started := c.at()
	// A busy server delivers the first sample a second late. Its position
	// still came from the same clock as the start and stop.
	for _, point := range []struct{ kind, position, delay int }{
		{ReportStart, 0, 0}, {ReportProgress, 8, 1}, {ReportProgress, 12, 0}, {ReportProgress, 9, 4}, {ReportStop, 16, 0},
	} {
		position := time.Duration(point.position) * time.Second
		when := started.Add(position)
		c.now = when.Add(time.Duration(point.delay) * time.Second)
		tracker.ReportAt(report(point.kind, song, position, false, ""), when)
	}
	if got := listensOf(*told); len(got) != 1 || got[0].Played != 16*time.Second {
		t.Fatalf("delayed progress changed listening time: %+v", got)
	}
}
