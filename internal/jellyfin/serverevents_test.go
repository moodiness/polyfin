package jellyfin

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/localfiles"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/serverstats"
	"github.com/moodiness/polyfin/internal/tasks"
)

// streamedEvent is an event as a client of the server events reads it.
type streamedEvent struct {
	name, data string
}

// openServerEvents opens the server events at base, with the headers
// given, and returns the answer, whose events come on the channel, closed
// as the stream ends. A refused stream's answer is closed.
func openServerEvents(t *testing.T, base, path string, header http.Header) (*http.Response, <-chan streamedEvent) {
	t.Helper()
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, base+path, nil)
	for name, values := range header {
		request.Header[name] = values
	}
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan streamedEvent, serverEventBuffer)
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		close(events)
		return response, events
	}
	t.Cleanup(func() { response.Body.Close() })
	go func() {
		defer close(events)
		scanner := bufio.NewScanner(response.Body)
		var event streamedEvent
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				event.name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				event.data = strings.TrimPrefix(line, "data: ")
			case line == "":
				events <- event
				event = streamedEvent{}
			}
		}
	}()
	return response, events
}

// withToken is the header of a request made with token.
func withToken(token string) http.Header {
	return http.Header{"Authorization": {`MediaBrowser Token="` + token + `"`}}
}

// nextEvent waits for the stream's next event but its pings and samples
// of the server's load, which come on their own time.
func nextEvent(t *testing.T, events <-chan streamedEvent) streamedEvent {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case event, open := <-events:
			if !open {
				t.Fatal("the stream ended")
			}
			if event.name != "ping" && event.name != "server.stats" {
				return event
			}
		case <-deadline:
			t.Fatal("no event")
		}
	}
}

// streamOpened reads the hello the stream opens with.
func streamOpened(t *testing.T, events <-chan streamedEvent) {
	t.Helper()
	if hello := nextEvent(t, events); hello.name != "hello" {
		t.Fatalf("the stream opened with %+v", hello)
	}
}

// An administrator's token and an API key open the server events, as an
// administrator opens the plugin's; a member is refused, as a request
// without a token is. The legacy headers count only while the settings
// allow them, and a token in the address never does, as on the rest of
// the API but its media routes.
func TestOnlyAdministratorsAndAPIKeysOpenTheServerEvents(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	s.user("root", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	s.user("alice", nil)
	root, alice := s.signIn("root", "dashboard"), s.signIn("alice", "tv")
	_, key, err := s.store.CreateAPIKey(t.Context(), "Tracearr", nil)
	if err != nil {
		t.Fatal(err)
	}
	opens := func(path string, header http.Header) int {
		t.Helper()
		response, _ := openServerEvents(t, s.url, path, header)
		return response.StatusCode
	}
	response, events := openServerEvents(t, s.url, serverEventsPath, withToken(root))
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" ||
		response.Header.Get("Cache-Control") != "no-cache" || response.Header.Get("X-Accel-Buffering") != "no" {
		t.Errorf("with an administrator's token: %d %v", response.StatusCode, response.Header)
	}
	streamOpened(t, events)
	if status := opens(serverEventsPath, withToken(key)); status != http.StatusOK {
		t.Errorf("with an API key: %d", status)
	}
	if status := opens(serverEventsPath, withToken(alice)); status != http.StatusForbidden {
		t.Errorf("with a member's token: %d, want 403", status)
	}
	if status := opens(serverEventsPath, nil); status != http.StatusUnauthorized {
		t.Errorf("without a token: %d, want 401", status)
	}
	legacy := http.Header{"X-Emby-Token": {key}}
	if status := opens(serverEventsPath, legacy); status != http.StatusUnauthorized {
		t.Errorf("X-Emby-Token with legacy authorization off: %d, want 401", status)
	}
	s.setting(t, func(settings *accounts.Settings) { settings.LegacyAuthorization = true })
	if status := opens(serverEventsPath, legacy); status != http.StatusOK {
		t.Errorf("X-Emby-Token with legacy authorization on: %d, want 200", status)
	}
	for _, query := range []string{"?api_key=", "?ApiKey="} {
		if status := opens(serverEventsPath+query+key, nil); status != http.StatusUnauthorized {
			t.Errorf("%s with legacy authorization on: %d, want 401", query, status)
		}
	}
}

// The stream opens with hello, Polyfin's version and the server it stands
// for, then pings, as the plugin's.
func TestTheServerEventsSayHelloThenPing(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	_, key, err := s.store.CreateAPIKey(t.Context(), "Tracearr", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.handler.events.ping = 20 * time.Millisecond
	_, events := openServerEvents(t, s.url, serverEventsPath, withToken(key))
	for _, want := range []streamedEvent{{"hello", `{"version":"1.2.3","server":"jellyfin"}`}, {"ping", "{}"}, {"ping", "{}"}} {
		select {
		case event := <-events:
			if event != want {
				t.Fatalf("event %+v, want %+v", event, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no %s", want.name)
		}
	}
}

// A server whose answers have a write time limit keeps the stream open
// past it: each event has its own.
func TestTheServerWriteTimeoutDoesNotCutTheStream(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	_, key, err := s.store.CreateAPIKey(t.Context(), "Tracearr", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.handler.events.ping = 50 * time.Millisecond
	limited := httptest.NewUnstartedServer(s.handler)
	limited.Config.WriteTimeout = 200 * time.Millisecond
	limited.Start()
	t.Cleanup(limited.Close)
	_, events := openServerEvents(t, limited.URL, serverEventsPath, withToken(key))
	until := time.Now().Add(time.Second)
	for pings := 0; time.Now().Before(until) || pings < 10; {
		select {
		case event, open := <-events:
			if !open {
				t.Fatalf("the stream ended after %d pings", pings)
			}
			if event.name == "ping" {
				pings++
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no ping")
		}
	}
}

// hello tells Polyfin's release as the dotted numbers Tracearr compares
// with the plugin's releases, and 0.0.0.0 for a build without one, as the
// plugin does.
func TestHelloTellsTheReleaseInDottedNumbers(t *testing.T) {
	t.Parallel()
	for version, want := range map[string]string{
		"v0.114.0": "0.114.0", "0.115.0-rc.1": "0.115.0", "1.2.3+build.5": "1.2.3", "1.2.3.4": "1.2.3.4",
		"dev": "0.0.0.0", "": "0.0.0.0", "1.2": "0.0.0.0", "1.x.3": "0.0.0.0",
	} {
		if got := helloVersion(version); got != want {
			t.Errorf("%q: %q, want %q", version, got, want)
		}
	}
}

// A playback reported through the API is told as the plugin tells it: its
// session as /Sessions names it, the title, the user, the state and the
// position, and on its stop whether it completed the title.
func TestPlaybackReportsAreServerEvents(t *testing.T) {
	t.Parallel()
	p := playingOn(t, newTestServer(t, 10))
	_, key, err := p.store.CreateAPIKey(t.Context(), "Tracearr", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, events := openServerEvents(t, p.url, serverEventsPath, withToken(key))
	streamOpened(t, events)
	var sessions []SessionInfo
	if status, body := p.call(http.MethodGet, "/Sessions", `MediaBrowser Token="`+key+`"`, nil); status != http.StatusOK ||
		json.Unmarshal(body, &sessions) != nil || len(sessions) != 1 {
		t.Fatalf("sessions: %d %s", status, body)
	}
	session, user := sessions[0].Id, p.user.ID.String()
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing", map[string]any{"ItemId": p.movie, "PositionTicks": 0})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Progress", map[string]any{"ItemId": p.movie, "PositionTicks": 100_000_000})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Progress", map[string]any{"ItemId": p.movie, "PositionTicks": 200_000_000,
		"IsPaused": true})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Stopped", map[string]any{"ItemId": p.movie, "PositionTicks": 300_000_000})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing", map[string]any{"ItemId": p.remote})
	reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Stopped", map[string]any{"ItemId": p.remote})
	head := fmt.Sprintf(`{"sessionId":"%s","itemId":"%%s","userId":"%s",`, session, user)
	for _, want := range []streamedEvent{
		{"playing", fmt.Sprintf(head, p.movie) + `"state":"playing","positionTicks":0}`},
		{"progress", fmt.Sprintf(head, p.movie) + `"state":"playing","positionTicks":100000000}`},
		{"paused", fmt.Sprintf(head, p.movie) + `"state":"paused","positionTicks":200000000}`},
		{"stopped", fmt.Sprintf(head, p.movie) + `"state":"stopped","positionTicks":300000000,"playedToCompletion":false}`},
		// Without a position, the start tells none, and the stop plays the
		// title through.
		{"playing", fmt.Sprintf(head, p.remote) + `"state":"playing"}`},
		{"stopped", fmt.Sprintf(head, p.remote) + `"state":"stopped","playedToCompletion":true}`},
	} {
		if event := nextEvent(t, events); event != want {
			t.Errorf("event:\n%+v\nwant\n%+v", event, want)
		}
	}
}

// A movie's local trailer and theme video play without an event, as the
// plugin leaves theme media out: the movie's playback comes first.
func TestTrailersAndThemeMediaAreNoServerEvents(t *testing.T) {
	t.Parallel()
	x := newExtrasSetup(t, localfiles.KindMovies, map[string]int{
		"Movie (2008)/Movie (2008).mkv":  4,
		"Movie (2008)/trailer.mp4":       3,
		"Movie (2008)/backdrops/one.mkv": 2,
	}, "Movie (2008)/Movie (2008).mkv", "tt1000")
	p := x.playbackSetup
	var trailers []BaseItemDto
	p.get(t, "/Users/"+p.user.ID.String()+"/Items/"+p.movie+"/LocalTrailers", p.token, &trailers)
	var videos themeMediaResult
	p.get(t, "/Items/"+p.movie+"/ThemeVideos", p.token, &videos)
	if len(trailers) != 1 || len(videos.Items) != 1 {
		t.Fatalf("trailers %+v, theme videos %+v", trailers, videos)
	}
	_, key, err := p.store.CreateAPIKey(t.Context(), "Tracearr", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, events := openServerEvents(t, p.url, serverEventsPath, withToken(key))
	streamOpened(t, events)
	for _, item := range []string{trailers[0].Id, videos.Items[0].Id, p.movie} {
		reportPlayback(t, p.testServer, p.token, "/Sessions/Playing", map[string]any{"ItemId": item, "PositionTicks": 0})
		reportPlayback(t, p.testServer, p.token, "/Sessions/Playing/Stopped", map[string]any{"ItemId": item, "PositionTicks": 10_000_000})
	}
	if event := nextEvent(t, events); event.name != "playing" || !strings.Contains(event.data, `"itemId":"`+p.movie+`"`) {
		t.Errorf("first playback event: %+v, want the movie's", event)
	}
}

// A device's session starts as it signs in and ends as it is signed out,
// named as /Sessions names it.
func TestDeviceSessionsStartAndEndAsServerEvents(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	alice := s.user("alice", nil)
	_, key, err := s.store.CreateAPIKey(t.Context(), "Tracearr", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, events := openServerEvents(t, s.url, serverEventsPath, withToken(key))
	streamOpened(t, events)
	status, body := s.call(http.MethodPost, "/Users/AuthenticateByName", app("phone", ""), map[string]string{"Username": "alice", "Pw": "correct horse"})
	var signedIn AuthenticationResult
	if status != http.StatusOK || json.Unmarshal(body, &signedIn) != nil {
		t.Fatalf("sign-in: %d %s", status, body)
	}
	want := fmt.Sprintf(`{"sessionId":"%s","userId":"%s"}`, signedIn.SessionInfo.Id, alice.ID)
	if event := nextEvent(t, events); event != (streamedEvent{"session.start", want}) {
		t.Errorf("after the sign-in: %+v, want session.start %s", event, want)
	}
	if status, _ := s.call(http.MethodPost, "/Sessions/Logout", app("phone", signedIn.AccessToken), nil); status != http.StatusNoContent {
		t.Fatalf("logout: %d", status)
	}
	if event := nextEvent(t, events); event != (streamedEvent{"session.end", want}) {
		t.Errorf("after the sign-out: %+v, want session.end %s", event, want)
	}
}

// A scheduled task's run is told as it starts and as it ends, named as
// /ScheduledTasks names it.
func TestScheduledTaskRunsAreServerEvents(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	_, key, err := s.store.CreateAPIKey(t.Context(), "Tracearr", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	s.tasks.Register(tasks.Task{Key: "Probe", Category: tasks.CategoryMaintenance,
		Text: map[string]tasks.Text{"en": {Name: "Probe", Description: "Does nothing."}}, Run: func(context.Context) error { return nil }})
	s.tasks.Start(ctx)
	_, events := openServerEvents(t, s.url, serverEventsPath, withToken(key))
	streamOpened(t, events)
	if err := s.tasks.Run(tasks.ID("Probe")); err != nil {
		t.Fatal(err)
	}
	id := tasks.ID("Probe")
	for _, want := range []streamedEvent{
		{"task.started", `{"taskId":"` + id + `","taskName":"Probe","taskCategory":"Maintenance"}`},
		// The plugin's fields come in its order, the state first.
		{"task.completed", `{"state":"Completed","taskId":"` + id + `","taskName":"Probe"}`},
	} {
		if event := nextEvent(t, events); event != want {
			t.Errorf("event %+v, want %+v", event, want)
		}
	}
}

// The titles a scan of a local folder found new are told one by one.
func TestTitlesLocalFoldersAddAreServerEvents(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	_, key, err := s.store.CreateAPIKey(t.Context(), "Tracearr", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, events := openServerEvents(t, s.url, serverEventsPath, withToken(key))
	streamOpened(t, events)
	first, second := accounts.ID{1}, accounts.ID{2}
	s.handler.LocalTitlesAdded([]accounts.ID{first, second})
	for _, item := range []accounts.ID{first, second} {
		if event := nextEvent(t, events); event != (streamedEvent{"library.item.added", `{"itemId":"` + item.String() + `"}`}) {
			t.Errorf("event %+v, want %s added", event, item)
		}
	}
}

// The streams end as the server stops, rather than holding its shutdown.
func TestTheServerEventsEndAsTheServerStops(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	_, key, err := s.store.CreateAPIKey(t.Context(), "Tracearr", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, events := openServerEvents(t, s.url, serverEventsPath, withToken(key))
	streamOpened(t, events)
	ctx, stop := context.WithCancel(t.Context())
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		s.handler.Run(ctx)
	}()
	stop()
	<-ran
	select {
	case _, open := <-events:
		for open {
			_, open = <-events
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the stream is still open")
	}
	if response, _ := openServerEvents(t, s.url, serverEventsPath, withToken(key)); response.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("a stream opened as the server stops: %d", response.StatusCode)
	}
}

// fixedSampler gives the same sample each time, and tells of each on
// samples while it has room.
type fixedSampler struct {
	samples chan struct{}
}

func (f fixedSampler) Sample() (serverstats.Sample, bool) {
	select {
	case f.samples <- struct{}{}:
	default:
	}
	return serverstats.Sample{HostCPU: new(12.5), ProcessCPU: new(3.25), HostMemory: new(40.0), ProcessMemory: new(1.5)}, true
}

// testEvents are server events sampling with sampler every few
// milliseconds, dated at a fixed time.
func testEvents(sampler statsSampler) *serverEvents {
	e := newServerEvents(func() time.Time { return time.Unix(1_700_000_000, 0) }, slog.New(slog.DiscardHandler))
	e.statsEvery = 5 * time.Millisecond
	e.sampler = func() statsSampler { return sampler }
	return e
}

// The server's load is sampled only while a stream is open, and told in
// the plugin's fields; the sampling stops with the last stream.
func TestTheServerLoadIsSampledWhileAStreamIsOpen(t *testing.T) {
	t.Parallel()
	sampler := fixedSampler{samples: make(chan struct{}, 1)}
	e := testEvents(sampler)
	select {
	case <-sampler.samples:
		t.Fatal("sampled without a stream")
	case <-time.After(50 * time.Millisecond):
	}
	stream, _ := e.open()
	want := "event: server.stats\ndata: " +
		`{"at":1700000000,"hostCpuUtilization":12.5,"processCpuUtilization":3.25,"hostMemoryUtilization":40,"processMemoryUtilization":1.5}` + "\n\n"
	select {
	case frame := <-stream.events:
		if string(frame) != want {
			t.Errorf("frame %q, want %q", frame, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no sample")
	}
	e.mu.Lock()
	ended := e.statsEnded
	e.mu.Unlock()
	e.leave(stream)
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the sampling goes on without a stream")
	}
	// Drained, as nothing samples any longer.
	for len(sampler.samples) > 0 {
		<-sampler.samples
	}
	select {
	case <-sampler.samples:
		t.Error("sampled after the last stream")
	case <-time.After(50 * time.Millisecond):
	}
}

// A stream whose client reads nothing while serverEventBuffer events wait
// is closed, and the others keep theirs.
func TestAStreamThatFallsBehindIsClosed(t *testing.T) {
	t.Parallel()
	e := testEvents(fixedSampler{samples: make(chan struct{}, 1)})
	e.statsEvery = time.Hour
	slow, _ := e.open()
	fast, _ := e.open()
	read := 0
	for i := range serverEventBuffer + 1 {
		e.publish("library.item.added", serverEvent{ItemID: fmt.Sprint(i)})
		<-fast.events
		read++
	}
	select {
	case <-slow.fellBehind:
	default:
		t.Fatal("the slow stream is still open")
	}
	if len(slow.events) != serverEventBuffer {
		t.Errorf("the slow stream kept %d events", len(slow.events))
	}
	select {
	case <-fast.fellBehind:
		t.Error("the stream that reads was closed")
	default:
	}
	e.mu.Lock()
	open := slices.Collect(maps.Keys(e.streams))
	e.mu.Unlock()
	if len(open) != 1 || open[0] != fast || read != serverEventBuffer+1 {
		t.Errorf("streams open: %d, read %d", len(open), read)
	}
}

// A converted download is told as it starts, with its device, its title
// and what it is converted to, and as it ends, with the bytes sent.
func TestConvertedDownloadsAreServerEvents(t *testing.T) {
	t.Parallel()
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set: Polyfin converts video with the encoders FFmpeg has")
	}
	ffprobe := filepath.Join(filepath.Dir(ffmpeg), "ffprobe")
	if _, err := os.Stat(ffprobe); err != nil {
		t.Skip("no ffprobe next to POLYFIN_TEST_FFMPEG")
	}
	source := filepath.Join(t.TempDir(), "movie.mkv")
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", "2", "-c:v", "libx264", "-preset", "ultrafast", "-qp", "8",
		"-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "128k", source).CombinedOutput(); err != nil {
		t.Fatalf("make the source: %v: %s", err, out)
	}
	probe, err := exec.Command(ffprobe, "-v", "error", "-show_format", "-show_streams", "-show_chapters", "-of", "json", source).Output()
	if err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 10)
	member := s.user("member", nil)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), downloadAddon(t, &heldFile{path: source}), false); err != nil {
		t.Fatal(err)
	}
	phone := s.signIn("member", "phone")
	var views, page QueryResult
	s.get(t, "/UserViews", phone, &views)
	s.get(t, "/Items?ParentId="+views.Items[0].Id, phone, &page)
	movie := page.Items[0].Id
	versions, err := s.library.Versions(t.Context(), member, mustID(t, movie))
	if err != nil || len(versions) != 1 {
		t.Fatalf("versions: %v %v", versions, err)
	}
	analysis, err := media.Parse(probe)
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := json.Marshal(analysis)
	if _, err := s.pool.Exec(t.Context(), "INSERT INTO media_analyses (version_id, analysis) VALUES ($1, $2)", versions[0].ID, stored); err != nil {
		t.Fatal(err)
	}
	s.handler.Playback.ForgetFile(versions[0].ID)
	s.setting(t, func(settings *accounts.Settings) { settings.ConvertedDownloads = true })
	profile, err := os.ReadFile(filepath.Join(playbackFixtures, "profiles", "streamyfin-download.json"))
	if err != nil {
		t.Fatal(err)
	}
	answer := s.ask(t, phone, movie, profile, map[string]any{"MaxStreamingBitrate": 300_000})
	if len(answer.MediaSources) != 1 || answer.MediaSources[0].TranscodingUrl == "" {
		t.Fatalf("PlaybackInfo: %+v", answer)
	}
	_, key, err := s.store.CreateAPIKey(t.Context(), "Tracearr", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, events := openServerEvents(t, s.url, serverEventsPath, withToken(key))
	streamOpened(t, events)
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.url+answer.MediaSources[0].TranscodingUrl, nil)
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || len(body) == 0 {
		t.Fatalf("download: %d %v", response.StatusCode, err)
	}
	// The bitrate is the converted video's and audio's together.
	described := fmt.Sprintf(`"itemId":"%s","userId":"%s","deviceId":"phone-id","phase":"%%s","bitrate":428000,"width":320,"height":180,`+
		`"videoCodec":"h264","audioCodec":"aac","container":"mp4"`, movie, member.ID)
	for _, want := range []streamedEvent{
		{"download.transcoded", "{" + fmt.Sprintf(described, "started") + "}"},
		{"download.transcoded", "{" + fmt.Sprintf(described, "ended") + fmt.Sprintf(`,"bytesTranscoded":%d}`, len(body))},
	} {
		if event := nextEvent(t, events); event != want {
			t.Errorf("event:\n%+v\nwant\n%+v", event, want)
		}
	}
}
