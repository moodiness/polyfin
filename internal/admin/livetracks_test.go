package admin

import (
	"net/http"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/jellyfin"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/playback"
)

// A track's playback tells its artists and album, its album's artwork when
// it has none of its own, what its file holds as music apps name it, and
// what the app is sent once Polyfin converts it.
func TestLiveSessionsTellWhatATrackPlays(t *testing.T) {
	t.Parallel()
	sessions := &fakeSessions{}
	api := newTestAPI(t, 10, func(o *Options, _ testDeps) { o.Sessions = sessions })
	admin := api.signedIn("root", true)
	album := randomID()
	track := library.Item{ID: randomID(), Kind: library.KindTrack, Name: "Northern Bells", Album: "Harbor Lights", AlbumID: album,
		AlbumPoster: "https://art.example/harbor.jpg", Artists: []library.Credit{{Name: "Lantern Choir"}, {Name: "Tide Band"}}}
	converted := jellyfin.LiveSession{
		User:    accounts.User{ID: randomID(), Name: "alice"},
		Device:  accounts.Device{ID: randomID(), DeviceInfo: accounts.DeviceInfo{DeviceName: "Car", Client: "Music App"}},
		Playing: playback.NowPlaying{PlayState: playback.PlayState{PlayMethod: "Transcode"}},
		Item:    track, Found: true,
		Source: &media.Analysis{Format: "flac", Streams: []media.Stream{{Type: "audio", Codec: "flac", SampleRate: 96_000, BitDepth: 24}}},
		Track:  &jellyfin.TrackConversion{Codec: "mp3", Bitrate: 128_000, Container: "mp3"},
	}
	direct := jellyfin.LiveSession{
		User:    accounts.User{ID: randomID(), Name: "bob"},
		Device:  accounts.Device{ID: randomID(), DeviceInfo: accounts.DeviceInfo{DeviceName: "Phone", Client: "Music App"}},
		Playing: playback.NowPlaying{PlayState: playback.PlayState{PlayMethod: "DirectPlay"}},
		Item:    library.Item{ID: randomID(), Kind: library.KindTrack, Name: "Salt Road", Images: library.Images{Primary: "https://art.example/salt.jpg"}},
		Found:   true,
		Source: &media.Analysis{Format: "mov,mp4,m4a,3gp,3g2,mj2", Bitrate: 256_000,
			Streams: []media.Stream{{Type: "audio", Codec: "aac", SampleRate: 44_100}, {Type: "video", Codec: "mjpeg", AttachedPicture: true}}},
	}
	sessions.sessions = []jellyfin.LiveSession{converted, direct}

	var listed []liveSessionJSON
	if status := admin.raw(http.MethodGet, "/sessions", "", &listed); status != http.StatusOK || len(listed) != 2 {
		t.Fatalf("sessions: %d %+v", status, listed)
	}
	first := listed[0]
	if first.Item == nil || first.Item.Artist != "Lantern Choir, Tide Band" || first.Item.Album != "Harbor Lights" ||
		first.Item.PosterID != album.String() {
		t.Errorf("the converted track: %+v", first.Item)
	}
	if want := (streamJSON{AudioCodec: "flac", Container: "flac", SampleRate: 96_000, BitDepth: 24}); first.Source == nil || *first.Source != want {
		t.Errorf("its source: %+v", first.Source)
	}
	if want := (streamJSON{AudioCodec: "mp3", Container: "mp3", Bitrate: 128_000}); first.Delivery != deliveryConversion ||
		first.Audio == nil || first.Audio.Codec != "mp3" || first.Video != nil || first.Sent == nil || *first.Sent != want {
		t.Errorf("what it is sent: %s %+v %+v", first.Delivery, first.Audio, first.Sent)
	}
	second := listed[1]
	if second.Item == nil || second.Item.PosterID != direct.Item.ID.String() {
		t.Errorf("a track with its own artwork: %+v", second.Item)
	}
	if want := (streamJSON{AudioCodec: "aac", Container: "m4a", SampleRate: 44_100, Bitrate: 256_000}); second.Delivery != deliveryDirectPlay ||
		second.Audio != nil || second.Source == nil || *second.Source != want {
		t.Errorf("a track played as it is: %s %+v %+v", second.Delivery, second.Audio, second.Source)
	}
}
