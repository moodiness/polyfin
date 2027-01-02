package jellyfin

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/preferences"
)

// A TV may only accept ASS burned into the video. Playing without the
// subtitle then must not turn it off for the rest of the series when
// the TV reports the index PlaybackInfo gave it.
func TestOmittedSubtitleDoesNotTurnOffTheSeries(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, method          string
		noSession, remembered bool
		asked                 *int
		offered, reported     int
		progress              []int
		want                  int
	}{
		{name: "echo", method: "Encode", offered: -1, reported: -1, want: 3},
		{name: "echo without a session", method: "Encode", noSession: true, offered: -1, reported: -1, want: 3},
		{name: "previous language choice", method: "Encode", remembered: true, offered: -1, reported: -1, want: 4},
		{name: "selected then disabled", method: "Encode", offered: -1, reported: -1, progress: []int{3, -1}, want: -1},
		{name: "disabled without a session", method: "Embed", noSession: true, offered: 3, reported: -1, want: -1},
		{name: "asked for off", method: "Encode", asked: new(-1), offered: -1, reported: -1, want: -1},
		{name: "playable", method: "Embed", offered: 3, reported: 3, want: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := skipping(t)
			pilot := p.pilot(t)
			first, next := p.versions(t, pilot)[0], p.versions(t, p.episode)[0]
			streams := testTracks([]string{"eng", "jpn"}, []string{"fre", "spa"})
			streams[3].Codec, streams[3].Default, streams[4].Codec = "ass", true, "ass"
			p.storeTracks(t, first, streams)
			p.storeTracks(t, next, streams)
			if status := p.configure(t, "/Users/Configuration", p.token, map[string]any{
				"SubtitleMode": "Default", "RememberSubtitleSelections": true, "RememberAudioSelections": true,
			}); status != http.StatusNoContent {
				t.Fatalf("configuration returned %d", status)
			}
			if tc.remembered {
				choice := preferences.TrackChoice{Subtitle: preferences.SubtitleChoice{Language: "spa"}}
				if err := p.handler.PutTrackChoice(t.Context(), p.user.ID, first.SeriesID, choice); err != nil {
					t.Fatal(err)
				}
			}
			tv := app("tv", p.token)
			info := func(id, source, method string, asked *int, audio, subtitle int) playbackInfoResponse {
				t.Helper()
				profile := playback.DeviceProfile{
					DirectPlayProfiles: []playback.DirectPlayProfile{{Type: "Video", Container: "mkv", VideoCodec: "h264", AudioCodec: "aac"}},
					SubtitleProfiles:   []playback.SubtitleProfile{{Format: "ass", Method: method}, {Format: "ssa", Method: method}},
				}
				body := map[string]any{"UserId": p.user.ID.String(), "MediaSourceId": source, "DeviceProfile": profile}
				if asked != nil {
					body["SubtitleStreamIndex"] = *asked
				}
				code, data := p.call(http.MethodPost, "/Items/"+id+"/PlaybackInfo", tv, body)
				var response playbackInfoResponse
				if err := json.Unmarshal(data, &response); err != nil || code != http.StatusOK || len(response.MediaSources) != 1 || response.PlaySessionId == "" {
					t.Fatalf("PlaybackInfo returned %d, %d sources, error %v", code, len(response.MediaSources), err)
				}
				s := response.MediaSources[0]
				if !s.SupportsDirectPlay || !sameIndex(s.DefaultAudioStreamIndex, &audio) || !sameIndex(s.DefaultSubtitleStreamIndex, &subtitle) {
					t.Errorf("%s: direct play %v, audio %v, subtitle %v, want direct play with %d and %d", method, s.SupportsDirectPlay,
						deref(s.DefaultAudioStreamIndex), deref(s.DefaultSubtitleStreamIndex), audio, subtitle)
				}
				return response
			}
			offer := info(pilot, first.ID.String(), tc.method, tc.asked, 1, tc.offered)
			report := func(path string, state map[string]any) {
				t.Helper()
				if code, _ := p.call(http.MethodPost, "/Sessions/Playing"+path, tv, state); code != http.StatusNoContent {
					t.Fatalf("playback report returned %d", code)
				}
			}
			state := map[string]any{"ItemId": pilot, "MediaSourceId": offer.MediaSources[0].Id, "PositionTicks": 600_000_000,
				"AudioStreamIndex": 2, "SubtitleStreamIndex": tc.reported, "PlayMethod": "DirectPlay"}
			if !tc.noSession {
				state["PlaySessionId"] = offer.PlaySessionId
			}
			report("", state)
			// The session must still show what actually plays.
			playing := p.handler.sessions.All()
			if len(playing) != 1 {
				t.Fatalf("got %d plays, want one", len(playing))
			}
			for _, play := range playing {
				if !sameIndex(play.SubtitleStreamIndex, &tc.reported) {
					t.Errorf("playing subtitle %v, want %d", deref(play.SubtitleStreamIndex), tc.reported)
				}
			}
			// A later report may add the session or name the same file
			// by its version ID. Reconsider the tracks on an audio change.
			if tc.asked == nil && tc.method == "Encode" {
				if tc.remembered || tc.noSession {
					state["ItemId"] = first.ID.String()
					report("/Progress", state)
					state["ItemId"] = pilot
				}
				state["AudioStreamIndex"] = 1
				if tc.noSession {
					state["PlaySessionId"] = offer.PlaySessionId
				} else {
					state["MediaSourceId"] = first.ID.String()
				}
				report("/Progress", state)
				state["AudioStreamIndex"] = 2
				report("/Progress", state)
			}
			for _, index := range tc.progress {
				report("/Progress", map[string]any{"ItemId": pilot, "SubtitleStreamIndex": index})
			}
			// A simultaneous change of audio must survive either way.
			info(p.episode, next.ID.String(), "Embed", nil, 2, tc.want)
		})
	}
}

func TestOmittedSubtitleMatchesOnlyItsPlay(t *testing.T) {
	t.Parallel()
	grant := playback.Grant{User: accounts.ID{1}, Device: accounts.ID{2}, Version: accounts.ID{3}}
	item, other := accounts.ID{4}, accounts.ID{5}
	for _, tc := range []struct {
		name                        string
		user, device, title, source accounts.ID
		session                     string
		want                        bool
	}{
		{"version", grant.User, grant.Device, item, grant.Version, "first", true},
		{"alias", grant.User, grant.Device, item, item, "first", true},
		{"another viewer", other, grant.Device, item, grant.Version, "first", false},
		{"another device", grant.User, other, item, grant.Version, "first", false},
		{"another title", grant.User, grant.Device, other, grant.Version, "first", false},
		{"another source", grant.User, grant.Device, item, other, "first", false},
		{"unknown session", grant.User, grant.Device, item, grant.Version, "unknown", false},
		{"no session", grant.User, grant.Device, item, grant.Version, "", true},
		{"another source without session", grant.User, grant.Device, item, other, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := newTrackChoices()
			m.offered(grant, item, item, "first", true)
			state := playback.PlayState{Item: tc.title, MediaSourceID: tc.source.String(), PlaySessionID: tc.session, SubtitleStreamIndex: new(-1)}
			if got := m.fallbackFor(tc.user, tc.device, tc.title, playbackStarted, state, playback.NowPlaying{}) != nil; got != tc.want {
				t.Fatalf("omitted %v, want %v", got, tc.want)
			}
		})
	}
}

func TestOmittedSubtitleDoesNotOverrideANewerOffer(t *testing.T) {
	t.Parallel()
	grant := playback.Grant{User: accounts.ID{1}, Device: accounts.ID{2}, Version: accounts.ID{3}}
	item := accounts.ID{4}
	m := newTrackChoices()
	m.offered(grant, item, item, "first", true)
	m.offered(grant, item, item, "second", false)
	state := playback.PlayState{Item: item, MediaSourceID: item.String(), SubtitleStreamIndex: new(-1)}
	if m.fallbackFor(grant.User, grant.Device, item, playbackStarted, state, playback.NowPlaying{}) != nil {
		t.Fatal("a player without a session should use only the last offer")
	}
	state.PlaySessionID = "first"
	if m.fallbackFor(grant.User, grant.Device, item, playbackStarted, state, playback.NowPlaying{}) == nil {
		t.Fatal("a later preview discarded a named offer")
	}
}

// Some players only supply the media source once playback is underway,
// then send just the track indices with progress or stop reports.
func TestOmittedSubtitleSurvivesSparseReports(t *testing.T) {
	t.Parallel()
	grant := playback.Grant{User: accounts.ID{1}, Device: accounts.ID{2}, Version: accounts.ID{3}}
	item := accounts.ID{4}
	m := newTrackChoices()
	m.offered(grant, item, item, "first", true)
	before := playback.NowPlaying{}
	report := func(event playbackEvent, state playback.PlayState, want bool) {
		t.Helper()
		state.SubtitleFallback = m.fallbackFor(grant.User, grant.Device, item, event, state, before)
		if got := state.SubtitleFallback != nil; got != want {
			t.Fatalf("omitted %v, want %v", got, want)
		}
		before = playback.NowPlaying{User: grant.User, PlayState: state}
	}
	report(playbackStarted, playback.PlayState{Item: item, PlaySessionID: "first"}, true)
	if m.fallbackFor(grant.User, grant.Device, item, playbackProgressed, playback.PlayState{Item: accounts.ID{5}}, before) != nil {
		t.Fatal("the fallback followed a different version of the same title")
	}
	m.offered(grant, item, item, "preview", false)
	report(playbackProgressed, playback.PlayState{Item: grant.Version}, true)
	report(playbackProgressed, playback.PlayState{Item: item, MediaSourceID: grant.Version.String(), SubtitleStreamIndex: new(-1)}, true)
	report(playbackStopped, playback.PlayState{SubtitleStreamIndex: new(-1)}, true)
}
