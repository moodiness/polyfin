package jellyfin

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/activity"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/plays"
)

// loggedPlays follows the playbacks reported into the server's activity
// log, as main does.
func loggedPlays(o *Options, _ *pgxpool.Pool) {
	log := o.Activity
	o.Plays = plays.NewTracker(func(c plays.Change) { log.Played(context.Background(), c) })
}

// playbackTypes are the types of the activity log's entries of playbacks,
// a guest's through a share link included.
var playbackTypes = []string{"VideoPlayback", "VideoPlaybackStopped", "AudioPlayback", "AudioPlaybackStopped", activity.SharedPlayback}

// loggedPlayback is an entry of a playback in the activity log.
type loggedPlayback struct {
	Type, Item, Name string
}

// playbacksLogged lists the activity log's entries of playbacks, oldest
// first.
func playbacksLogged(t *testing.T, s testServer) []loggedPlayback {
	t.Helper()
	page, err := s.activity.Entries(t.Context(), activity.Query{Types: playbackTypes, Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(page.Entries, func(a, b activity.Entry) int { return int(a.ID - b.ID) })
	logged := make([]loggedPlayback, 0, len(page.Entries))
	for _, e := range page.Entries {
		l := loggedPlayback{Type: e.Type, Name: e.Name}
		if e.ItemID != nil {
			l.Item = *e.ItemID
		}
		logged = append(logged, l)
	}
	return logged
}

// reportPlayback sends an app's playback report.
func reportPlayback(t *testing.T, s testServer, token, path string, body map[string]any) {
	t.Helper()
	if status, data := s.call(http.MethodPost, path, app("tv", token), body); status != http.StatusNoContent {
		t.Fatalf("%s: %d %s", path, status, data)
	}
}

// A channel's play is in the activity log, its start and its stop, named
// after the channel, as Jellyfin logs Live TV.
func TestChannelPlaysAreInTheActivityLog(t *testing.T) {
	t.Parallel()
	s := newProbingServer(t, 10, "ffprobe-not-installed", loggedPlays)
	s.user("member", nil)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), newTVAddon(t, false, "").url, false); err != nil {
		t.Fatal(err)
	}
	token := s.signIn("member", "tv")
	var channels QueryResult
	s.get(t, "/LiveTv/Channels", token, &channels)
	if len(channels.Items) == 0 || channels.Items[0].Name != "One" {
		t.Fatalf("channels: %+v", channels.Items)
	}
	channel := channels.Items[0].Id
	reportPlayback(t, s, token, "/Sessions/Playing", map[string]any{"ItemId": channel, "PlayMethod": "DirectPlay"})
	reportPlayback(t, s, token, "/Sessions/Playing/Stopped", map[string]any{"ItemId": channel})
	logged := playbacksLogged(t, s)
	if len(logged) != 2 || logged[0].Type != "VideoPlayback" || logged[1].Type != "VideoPlaybackStopped" {
		t.Fatalf("logged: %+v, want the channel's start and stop", logged)
	}
	for _, l := range logged {
		if l.Item != channel || !strings.Contains(l.Name, "member") || !strings.Contains(l.Name, "One") || !strings.Contains(l.Name, "tv") {
			t.Errorf("logged %+v, want the channel %s named One, played by member on tv", l, channel)
		}
	}
}

// A playback Polyfin learns of from a progress report, as when it started
// after the app's start report, is logged as started.
func TestAPlaybackLearnedFromItsProgressIsLogged(t *testing.T) {
	t.Parallel()
	p := playingOn(t, newProbingServer(t, 10, "ffprobe-not-installed", loggedPlays))
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Progress", map[string]any{"ItemId": p.movie, "PositionTicks": 600_000_000})
	if logged := playbacksLogged(t, p.testServer); len(logged) != 1 || logged[0].Type != "VideoPlayback" || logged[0].Item != p.movie ||
		!strings.Contains(logged[0].Name, "Movie") {
		t.Errorf("logged after a progress report: %+v, want the movie's start", logged)
	}
}

// A Jellyfin app's start and stop reports are logged once each, however
// many progress reports come between.
func TestAppReportsLogEachStartAndStopOnce(t *testing.T) {
	t.Parallel()
	p := playingOn(t, newProbingServer(t, 10, "ffprobe-not-installed", loggedPlays))
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing", map[string]any{"ItemId": p.movie, "PositionTicks": 0})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Progress", map[string]any{"ItemId": p.movie, "PositionTicks": 100_000_000})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Progress", map[string]any{"ItemId": p.movie, "PositionTicks": 200_000_000,
		"IsPaused": true})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Stopped", map[string]any{"ItemId": p.movie, "PositionTicks": 300_000_000})
	want := []loggedPlayback{{Type: "VideoPlayback", Item: p.movie}, {Type: "VideoPlaybackStopped", Item: p.movie}}
	logged := playbacksLogged(t, p.testServer)
	if !slices.EqualFunc(logged, want, func(a, b loggedPlayback) bool { return a.Type == b.Type && a.Item == b.Item }) {
		t.Errorf("logged: %+v, want one start and one stop of the movie", logged)
	}
}

// A guest's playback through a share link has its own entry, and no
// other.
func TestAGuestsPlaybackIsLoggedAsTheShareLinksAlone(t *testing.T) {
	t.Parallel()
	s := sharing(t, loggedPlays)
	token, _ := s.link(t, 1)
	status, session := s.start(t, token)
	if status != http.StatusOK {
		t.Fatalf("start: %d %s", status, session)
	}
	base := "/share/" + token + "/play/" + session
	if status, _ := s.guest(t, http.MethodPost, base+"/progress", map[string]any{"position": 3000, "paused": false}); status != http.StatusNoContent {
		t.Errorf("progress: %d", status)
	}
	if status, _ := s.guest(t, http.MethodPost, base+"/stop", nil); status != http.StatusNoContent {
		t.Errorf("stop: %d", status)
	}
	if logged := playbacksLogged(t, s.testServer); len(logged) != 1 || logged[0].Type != activity.SharedPlayback {
		t.Errorf("logged: %+v, want the share link's entry alone", logged)
	}
}

// A music app's playback through the Subsonic API is logged as audio,
// named after its artist, on the app's link.
func TestSubsonicPlaysAreInTheActivityLog(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	_, password := s.listener("alex", "Car", nil)
	me := signedIn("alex", password)
	ids := s.songIDs(me)
	first, second := ids["First Light"], ids["Second Wind"]
	s.ok("scrobble", with(me, "id", first, "submission", "false"))
	s.ok("scrobble", with(me, "id", second, "submission", "false"))
	want := []loggedPlayback{{Type: "AudioPlayback", Item: first}, {Type: "AudioPlaybackStopped", Item: first}, {Type: "AudioPlayback", Item: second}}
	var logged []loggedPlayback
	eventually(t, "the songs' plays logged", func() bool {
		logged = playbacksLogged(t, s.testServer)
		return len(logged) >= len(want)
	})
	if !slices.EqualFunc(logged, want, func(a, b loggedPlayback) bool { return a.Type == b.Type && a.Item == b.Item }) {
		t.Fatalf("logged: %+v, want %+v", logged, want)
	}
	if name := logged[0].Name; !strings.Contains(name, "Tone Quartet - First Light") || !strings.Contains(name, "Car") {
		t.Errorf("the first song logged as %q", name)
	}
}

// sameEntries reports whether logged are the entries of want, by type and
// title.
func sameEntries(logged, want []loggedPlayback) bool {
	return slices.EqualFunc(logged, want, func(a, b loggedPlayback) bool { return a.Type == b.Type && a.Item == b.Item })
}

// A stop of what the device does not play, as after Polyfin restarted,
// is logged once, however often the app reports it.
func TestAStopOfWhatTheDeviceDoesNotPlayIsLogged(t *testing.T) {
	t.Parallel()
	p := playingOn(t, newProbingServer(t, 10, "ffprobe-not-installed", loggedPlays))
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Stopped", map[string]any{"ItemId": p.movie, "PositionTicks": 600_000_000})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Stopped", map[string]any{"ItemId": p.movie, "PositionTicks": 600_000_000})
	if logged := playbacksLogged(t, p.testServer); !sameEntries(logged, []loggedPlayback{{Type: "VideoPlaybackStopped", Item: p.movie}}) {
		t.Errorf("logged: %+v, want the movie's stop once", logged)
	}
}

// A late stop of the title the device played before another ends nothing:
// the other plays on, and each stop is logged once.
func TestALateStopOfTheTitleBeforeIsLoggedOnce(t *testing.T) {
	t.Parallel()
	p := playingOn(t, newProbingServer(t, 10, "ffprobe-not-installed", loggedPlays))
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing", map[string]any{"ItemId": p.movie, "PositionTicks": 0})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing", map[string]any{"ItemId": p.remote, "PositionTicks": 0})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Stopped", map[string]any{"ItemId": p.movie, "PositionTicks": 100_000_000})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Progress", map[string]any{"ItemId": p.movie, "PositionTicks": 100_000_000})
	if sessions := p.sessions(t, p.token, ""); len(sessions) != 1 || sessions[0].NowPlayingItem == nil || sessions[0].NowPlayingItem.Id != p.remote {
		t.Error("the session no longer shows the second title")
	}
	if remote := mustID(t, p.remote); !p.handler.Plays.Playing(remote) {
		t.Error("the title playing was ended by the late stop, or the last progress, of the one before")
	}
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Stopped", map[string]any{"ItemId": p.remote, "PositionTicks": 100_000_000})
	want := []loggedPlayback{{Type: "VideoPlayback", Item: p.movie}, {Type: "VideoPlaybackStopped", Item: p.movie},
		{Type: "VideoPlayback", Item: p.remote}, {Type: "VideoPlaybackStopped", Item: p.remote}}
	if logged := playbacksLogged(t, p.testServer); !sameEntries(logged, want) {
		t.Errorf("logged: %+v, want %+v", logged, want)
	}
}

// The app's last progress report, after its stop, starts nothing, and
// leaves nothing playing to be ended later; a start after the stop is a
// new playback.
func TestAProgressAfterTheStopIsNoNewPlayback(t *testing.T) {
	t.Parallel()
	p := playingOn(t, newProbingServer(t, 10, "ffprobe-not-installed", loggedPlays))
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing", map[string]any{"ItemId": p.movie, "PositionTicks": 0})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Stopped", map[string]any{"ItemId": p.movie, "PositionTicks": 100_000_000})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Progress", map[string]any{"ItemId": p.movie, "PositionTicks": 100_000_000})
	want := []loggedPlayback{{Type: "VideoPlayback", Item: p.movie}, {Type: "VideoPlaybackStopped", Item: p.movie}}
	if logged := playbacksLogged(t, p.testServer); !sameEntries(logged, want) {
		t.Errorf("logged after a progress trailing the stop: %+v, want %+v", logged, want)
	}
	if p.handler.Plays.Playing(mustID(t, p.movie)) {
		t.Error("a progress trailing the stop left the movie playing")
	}
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing", map[string]any{"ItemId": p.movie, "PositionTicks": 100_000_000})
	want = append(want, loggedPlayback{Type: "VideoPlayback", Item: p.movie})
	if logged := playbacksLogged(t, p.testServer); !sameEntries(logged, want) {
		t.Errorf("logged after a start following the stop: %+v, want %+v", logged, want)
	}
}

// A channel's stream that sends nothing to an IPTV app is no playback: the
// next stream tried, or none, is the request's only playback.
func TestIPTVStreamsThatSendNothingAreNoPlayback(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var told []plays.Change
	tracker := plays.NewTracker(func(c plays.Change) {
		mu.Lock()
		told = append(told, c)
		mu.Unlock()
	})
	s := newPlaylistServer(t, newPlaylistProvider(t, nil), func(o *Options, _ *pgxpool.Pool) { o.Plays = tracker })
	alice, link := s.viewer(t, "alice", nil)
	channels, err := s.library.Channels(t.Context(), alice)
	if err != nil || len(channels) == 0 {
		t.Fatalf("channels: %+v %v", channels, err)
	}
	seedTSAnalysis(t, s.testServer, alice, channels[0].ID, 360)
	response, _ := getIPTV(t, s.url+"/iptv/"+link+"/channels/"+channels[0].ID.String()+".ts", nil)
	if response.StatusCode < http.StatusBadRequest {
		t.Fatalf("a stream whose source sends nothing: %d", response.StatusCode)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(told) != 0 {
		t.Errorf("playbacks told of a stream that sent nothing: %+v", told)
	}
}
