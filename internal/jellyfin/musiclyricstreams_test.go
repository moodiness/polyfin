package jellyfin

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/playback"
)

// playbackStreams asks a song's PlaybackInfo as a music app does, a GET
// without a device profile, and returns the types of its source's streams
// and its source's Lyric stream.
func (l *lyricsServer) playbackStreams(t *testing.T, name string) ([]string, *playback.MediaStream) {
	t.Helper()
	status, body := l.call(http.MethodGet, "/Items/"+l.songs[name]+"/PlaybackInfo?userId="+l.userID(t), app("web", l.token), nil)
	if status != http.StatusOK {
		t.Fatalf("PlaybackInfo of %s: %d %s", name, status, body)
	}
	var info struct{ MediaSources []MediaSourceInfo }
	if err := json.Unmarshal(body, &info); err != nil {
		t.Fatal(err)
	}
	if len(info.MediaSources) != 1 {
		t.Fatalf("PlaybackInfo of %s: %s", name, body)
	}
	return streamTypes(info.MediaSources[0].MediaStreams)
}

func (l *lyricsServer) userID(t *testing.T) string {
	t.Helper()
	var me UserDto
	l.get(t, "/Users/Me", l.token, &me)
	return me.Id
}

func streamTypes(streams []playback.MediaStream) ([]string, *playback.MediaStream) {
	var types []string
	var lyric *playback.MediaStream
	for i, s := range streams {
		types = append(types, s.Type)
		if s.Type == "Lyric" {
			lyric = &streams[i]
		}
	}
	return types, lyric
}

func TestSongsWithLyricsListALyricStream(t *testing.T) {
	t.Parallel()
	l := newLyricsServer(t)

	// A song whose lyrics are known lists a Lyric stream after its audio,
	// in PlaybackInfo and in its details, as Jellyfin lists a lyrics file.
	if status, _, _ := l.lyricLines(t, "First Light"); status != http.StatusOK {
		t.Fatalf("lyrics: %d", status)
	}
	types, lyric := l.playbackStreams(t, "First Light")
	if len(types) != 2 || types[0] != "Audio" || lyric == nil {
		t.Fatalf("PlaybackInfo of a song with lyrics: streams %v", types)
	}
	if lyric.Index != 1 || lyric.Path != "" || lyric.IsExternal || lyric.IsDefault {
		t.Errorf("Lyric stream: %+v", *lyric)
	}
	var details BaseItemDto
	l.get(t, "/Items/"+l.songs["First Light"], l.token, &details)
	if details.MediaStreams == nil || details.MediaSources == nil || len(*details.MediaSources) != 1 {
		t.Fatalf("details: %+v", details)
	}
	if types, lyric := streamTypes(*details.MediaStreams); lyric == nil || len(types) != 2 {
		t.Errorf("details' streams: %v", types)
	}
	if types, lyric := streamTypes((*details.MediaSources)[0].MediaStreams); lyric == nil || len(types) != 2 {
		t.Errorf("details' source streams: %v", types)
	}

	// PlaybackInfo looks a song up, without waiting for LRCLIB: the
	// song's next PlaybackInfo lists its lyrics.
	l.playbackStreams(t, "Second Wind")
	deadline := time.Now().Add(10 * time.Second)
	for l.count("Second Wind") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("PlaybackInfo did not look the song up")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for {
		if _, lyric := l.playbackStreams(t, "Second Wind"); lyric != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a song looked up by PlaybackInfo lists no Lyric stream")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// An instrumental lists none, and neither does any song while lyrics
	// are turned off.
	if status, _, _ := l.lyricLines(t, "Rude Words"); status != http.StatusNotFound {
		t.Fatalf("instrumental: %d", status)
	}
	if types, lyric := l.playbackStreams(t, "Rude Words"); lyric != nil {
		t.Errorf("an instrumental lists %v", types)
	}
	l.setting(t, func(s *accounts.Settings) { s.Lyrics = false })
	if types, lyric := l.playbackStreams(t, "First Light"); lyric != nil {
		t.Errorf("lyrics turned off: %v", types)
	}
}
