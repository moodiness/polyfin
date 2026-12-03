package jellyfin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/iptv/tunertest"
	"github.com/moodiness/polyfin/internal/rtsp/rtsptest"
)

// A cable box's channels, listed by the box over RTSP on the local
// network, play as other channels do: FFmpeg converts the stream Polyfin
// reads from the box, through one session, which is torn down once no one
// watches. The box's tuners are the source's limit.
func TestCableBoxChannelsPlay(t *testing.T) {
	t.Parallel()
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	ffprobe := filepath.Join(filepath.Dir(ffmpeg), "ffprobe")
	if _, err := os.Stat(ffprobe); err != nil {
		t.Skip("no ffprobe next to POLYFIN_TEST_FFMPEG")
	}
	// The box starts first, to stop last: after the streams read from it.
	box := rtsptest.Start(t, rtsptest.Options{Tuners: 2, TellTuners: true, Stream: tunertest.Stream(t)})
	list := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, "#EXTM3U\n#EXTINF:0,Zeb HD\n#EXTVLCOPT:network-caching=1000\n%s\n",
			box.URL("freq=330&msys=dvbc&mtype=256qam&sr=6900&pids=0,16,17,18,20,256,257"))
	}))
	t.Cleanup(list.Close)
	s := newProbingServer(t, 10, ffprobe)
	s.handler.Playback.LiveSources(s.iptv.Connections, nil)
	s.user("member", nil)
	token := s.signIn("member", "tv")
	addon, err := s.iptv.Add(t.Context(), addons.Shared(), iptv.NewSource{Name: "Box",
		Account: iptv.Account{Kind: addons.KindM3U, URL: list.URL + "/dvb/m3u/tvhd.m3u"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if limit, err := s.iptv.Connections(t.Context(), addon.ID); err != nil || limit != (iptv.Limit{Connections: 2, Tuners: true}) {
		t.Errorf("the source's limit: %+v, %v", limit, err)
	}
	var channels QueryResult
	s.get(t, "/LiveTv/Channels", token, &channels)
	if len(channels.Items) != 1 || channels.Items[0].Name != "Zeb HD" {
		t.Fatalf("channels: %+v", channels.Items)
	}

	profile, err := os.ReadFile(filepath.Join(playbackFixtures, "profiles", "swiftfin-native.json"))
	if err != nil {
		t.Fatal(err)
	}
	status, body := s.call(http.MethodPost, "/Items/"+channels.Items[0].Id+"/PlaybackInfo", app("tv", token),
		map[string]any{"DeviceProfile": json.RawMessage(profile), "IsPlayback": true, "AutoOpenLiveStream": true})
	var info playbackInfoResponse
	if status != http.StatusOK || json.Unmarshal(body, &info) != nil || len(info.MediaSources) != 1 || info.MediaSources[0].TranscodingUrl == "" {
		t.Fatalf("PlaybackInfo of the channel: %d %s", status, body)
	}
	transcoding := info.MediaSources[0].TranscodingUrl
	base, query, _ := strings.Cut(transcoding, "master.m3u8?")
	if status, body := s.call(http.MethodGet, transcoding, "", nil); status != http.StatusOK {
		t.Fatalf("master playlist: %d %s", status, body)
	}
	status, body = s.call(http.MethodGet, base+"live.m3u8?"+query, "", nil)
	if status != http.StatusOK || !strings.Contains(string(body), "#EXTINF") {
		t.Fatalf("live playlist: %d %s", status, body)
	}
	var segment string
	for line := range strings.Lines(string(body)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			segment = line
			break
		}
	}
	// The segment is named relative to the playlist, or by its path.
	if !strings.HasPrefix(segment, "/") {
		segment = base + segment
	}
	if status, media := s.call(http.MethodGet, strings.TrimPrefix(segment, s.url), "", nil); status != http.StatusOK || len(media) == 0 {
		t.Fatalf("a segment: %d, %d bytes", status, len(media))
	}
	if _, most := box.Sessions(); most != 1 {
		t.Errorf("%d sessions at once, want one", most)
	}

	// The app leaves: once the channel's grace ended, the box's session is
	// torn down.
	parsed, _ := url.ParseQuery(query)
	session := parsed.Get("PlaySessionId")
	if session == "" {
		session = parsed.Get("playSessionId")
	}
	if status, _ := s.call(http.MethodDelete, "/Videos/ActiveEncodings?playSessionId="+url.QueryEscape(session), app("tv", token), nil); status != http.StatusNoContent {
		t.Errorf("stopping the play: %d", status)
	}
	deadline := time.Now().Add(time.Minute)
	for {
		requests := box.Requests()
		now, _ := box.Sessions()
		if now == 0 && requests[len(requests)-1].Method == "TEARDOWN" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no teardown once the play stopped: %d sessions, last request %+v", now, requests[len(requests)-1])
		}
		time.Sleep(250 * time.Millisecond)
	}
}
