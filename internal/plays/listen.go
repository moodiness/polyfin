package plays

import (
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// The rules Last.fm sets for a scrobble, which ListenBrainz follows too, and
// which count a listen of a song: it played for half its length or
// ListenAfter, whichever comes first, and it lasts more than ShortestSong.
const (
	ListenAfter  = 4 * time.Minute
	ShortestSong = 30 * time.Second
)

// Listened reports whether a song of length, zero when unknown, that played
// for played counts as a listen: a song of unknown length needs
// ListenAfter.
func Listened(length, played time.Duration) bool {
	need := ListenAfter
	if length > 0 {
		if length <= ShortestSong {
			return false
		}
		need = min(length/2, ListenAfter)
	}
	return played >= need
}

// ListenClock counts how long a song played, from the reports of its app:
// Last is when the last report came, Position where the song was then
// (when PositionKnown), Paused whether it was paused since, and Played the
// time counted.
type ListenClock struct {
	Last          time.Time
	Position      time.Duration
	PositionKnown bool
	Paused        bool
	Played        time.Duration
}

// Advance counts the time the song played until at, where it reached
// position when known. Only time spent playing counts, and no more than
// the song moved meanwhile: a pause the player did not report and a seek
// forward add nothing, and a seek back adds nothing until the song plays
// on.
func (c *ListenClock) Advance(at time.Time, position time.Duration, known bool) {
	if wall := at.Sub(c.Last); wall > 0 && !c.Paused {
		played := wall
		if known && c.PositionKnown {
			played = min(wall, max(position-c.Position, 0))
		}
		c.Played += played
	}
	if at.After(c.Last) {
		c.Last = at
	}
	if known {
		c.Position, c.PositionKnown = position, true
	}
}

// Artist is an artist of a song, by its item and its name.
type Artist struct {
	ID   accounts.ID
	Name string
}

// Listen is a song a user listened to, as it was called then.
type Listen struct {
	User    accounts.ID
	Song    accounts.ID
	Name    string
	AlbumID accounts.ID
	Album   string
	Artists []Artist
	App     string
	Device  string
	Started time.Time
	Ended   time.Time
	// Played is how long it played, by the rule of ListenClock.
	Played time.Duration
}

// ListenOf is the listen a change tells: a song that stopped after it
// played long enough (see Listened). A guest's song, played through a
// share link, is no listen of the user who shared it, and a podcast's
// episode is no listen.
func ListenOf(c Change) (Listen, bool) {
	p, t := c.Playback, c.Playback.Title
	if c.Kind != Stopped || t.Kind != Song || t.Podcast || p.Shared || !Listened(t.Length, p.Listened) {
		return Listen{}, false
	}
	ended := p.Ended
	if ended.Before(p.Started) {
		ended = p.Started
	}
	return Listen{User: p.User, Song: t.Item, Name: t.Name, AlbumID: t.AlbumID, Album: t.Album, Artists: t.Artists, App: p.App,
		Device: p.DeviceName, Started: p.Started, Ended: ended, Played: p.Listened}, true
}
