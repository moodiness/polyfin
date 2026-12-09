package activity

import (
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/plays"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// Playbacks are logged as Jellyfin logs them, from their starts and stops
// alone: an episode named after its series, a song or an audiobook after
// its artist and as audio, as a theme song is, a channel by its name and
// as video. A guest's playback through a share link has its own entry.
func TestPlaybacksAreLoggedFromTheirStartsAndStops(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	store := New(migrated.New(t), func() accounts.Settings { return accounts.Settings{Language: "en"} },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	user := accounts.ID{1}
	change := func(kind string, title plays.Title, shared bool) {
		store.Played(ctx, plays.Change{Kind: kind, Playback: plays.Playback{User: user, UserName: "sam", DeviceName: "Living room",
			Title: title, Started: time.Now(), Shared: shared}})
	}
	episode := plays.Title{Item: accounts.ID{2}, Kind: plays.Episode, Name: "In Bloom", SeriesName: "Glass Garden"}
	song := plays.Title{Item: accounts.ID{3}, Kind: plays.Song, Name: "First Light", Artist: "Tone Quartet"}
	book := plays.Title{Item: accounts.ID{4}, Kind: plays.Audiobook, Name: "The Long Road", Artist: "A. Writer"}
	channel := plays.Title{Item: accounts.ID{5}, Kind: plays.Channel, Name: "News 24", ChannelID: accounts.ID{5}, ChannelName: "News 24"}
	theme := plays.Title{Item: accounts.ID{6}, Name: "Theme", Audio: true}
	trailer := plays.Title{Item: accounts.ID{7}, Name: "Trailer"}

	change(plays.Started, episode, false)
	change(plays.Paused, episode, false)
	change(plays.Resumed, episode, false)
	change(plays.Progressed, episode, false)
	change(plays.Stopped, episode, false)
	change(plays.Started, song, false)
	change(plays.Stopped, book, false)
	change(plays.Started, channel, false)
	change(plays.Started, theme, false)
	change(plays.Started, trailer, false)
	change(plays.Started, episode, true)
	change(plays.Stopped, episode, true)

	page, err := store.Entries(ctx, Query{Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(page.Entries)
	type logged struct{ Type, Name, Item string }
	var got []logged
	for _, e := range page.Entries {
		l := logged{Type: e.Type, Name: e.Name}
		if e.ItemID != nil {
			l.Item = *e.ItemID
		}
		if e.UserID == nil || *e.UserID != user {
			t.Errorf("%+v is about %v, want %v", l, e.UserID, user)
		}
		got = append(got, l)
	}
	want := []logged{
		{"VideoPlayback", "sam is playing Glass Garden - In Bloom on Living room", episode.Item.String()},
		{"VideoPlaybackStopped", "sam stopped playing Glass Garden - In Bloom on Living room", episode.Item.String()},
		{"AudioPlayback", "sam is playing Tone Quartet - First Light on Living room", song.Item.String()},
		{"AudioPlaybackStopped", "sam has finished playing A. Writer - The Long Road on Living room", book.Item.String()},
		{"VideoPlayback", "sam is playing News 24 on Living room", channel.Item.String()},
		{"AudioPlayback", "sam is playing Theme on Living room", theme.Item.String()},
		{"VideoPlayback", "sam is playing Trailer on Living room", trailer.Item.String()},
	}
	if !slices.Equal(got, want) {
		t.Errorf("logged:\n%+v\nwant:\n%+v", got, want)
	}
}
