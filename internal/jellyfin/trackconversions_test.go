package jellyfin

import (
	"net/http"
	"testing"

	"github.com/moodiness/polyfin/internal/media"
)

// A track's playback tells the admin dashboard what its version holds and
// where it is read from, also when the app names the track alone, as
// /Audio/{id}/universal is asked with no PlaybackInfo; and what the app is
// sent once Polyfin converts it, as one file for a Jellyfin app and for a
// Subsonic app, until the app asks for it as it is again.
func TestLiveSessionsDescribeTheTracksAppsPlay(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	_, password := s.listener("alex", "Car", nil)
	me := signedIn("alex", password)
	ids := s.songIDs(me)
	first, square := ids["First Light"], ids["Square One"]
	token := s.signIn("alex", "phone")
	session := func(device string) LiveSession {
		t.Helper()
		sessions, err := s.handler.LiveSessions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, session := range sessions {
			if session.Device.DeviceName == device {
				return session
			}
		}
		t.Fatalf("no session of %s: %+v", device, sessions)
		return LiveSession{}
	}
	audio := func(analysis *media.Analysis) media.Stream {
		t.Helper()
		if analysis != nil {
			for _, stream := range analysis.Streams {
				if stream.Type == "audio" {
					return stream
				}
			}
		}
		t.Fatalf("no audio described: %+v", analysis)
		return media.Stream{}
	}

	asIs := "/Audio/" + first + "/universal?api_key=" + token + "&container=flac,mp3"
	if response, body := s.fetch(t, asIs); response.StatusCode != http.StatusOK || len(body) == 0 {
		t.Fatalf("the track as it is: %d, %d bytes", response.StatusCode, len(body))
	}
	if status, body := s.testServer.call(http.MethodPost, "/Sessions/Playing", app("phone", token),
		map[string]any{"ItemId": first, "MediaSourceId": first, "PlayMethod": "DirectPlay"}); status != http.StatusNoContent {
		t.Fatalf("the report: %d %s", status, body)
	}
	phone := session("phone")
	if stream := audio(phone.Source); stream.Codec != "flac" || stream.SampleRate != 44100 {
		t.Errorf("the track's source: %+v", stream)
	}
	if phone.Origin.Kind != OriginLocalFolder || phone.Origin.Name != "Records" || phone.Origin.Host != "" {
		t.Errorf("where the track is read: %+v", phone.Origin)
	}
	if phone.Track != nil {
		t.Errorf("the track as it is is told converted: %+v", phone.Track)
	}

	converted := "/Audio/" + first + "/universal?api_key=" + token + "&container=mp3&transcodingContainer=mp3&audioCodec=mp3&maxStreamingBitrate=128000"
	if response, body := s.fetch(t, converted); response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("the track converted: %d %s %q", response.StatusCode, response.Header.Get("Content-Type"), body[:min(len(body), 100)])
	}
	if track := session("phone").Track; track == nil || track.Codec != "mp3" || track.Container != "mp3" ||
		track.Bitrate <= 0 || track.Bitrate > 128_000 {
		t.Errorf("what the Jellyfin app is sent: %+v", track)
	}
	s.fetch(t, asIs)
	if track := session("phone").Track; track != nil {
		t.Errorf("the track asked as it is again is told converted: %+v", track)
	}

	if answer := s.request(http.MethodGet, "stream", with(me, "id", square, "format", "opus"), nil); answer.status != http.StatusOK {
		t.Fatalf("the Subsonic app's song: %d %s", answer.status, answer.body[:min(len(answer.body), 200)])
	}
	car := session("Car")
	if track := car.Track; track == nil || track.Codec != "opus" || track.Container != "opus" || track.Bitrate <= 0 {
		t.Errorf("what the Subsonic app is sent: %+v", track)
	}
	if stream := audio(car.Source); stream.Codec != "mp3" {
		t.Errorf("the Subsonic app's song's source: %+v", stream)
	}
	if car.Origin.Kind != OriginLocalFolder || car.Origin.Host != "" {
		t.Errorf("where the Subsonic app's song is read: %+v", car.Origin)
	}
}
