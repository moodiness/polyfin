package jellyfin

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// listeningClock advances the server's Subsonic clock. Playback reports
// and database writes still run on the normal paths.
func (s subsonicSuite) listeningClock() func(time.Duration) {
	var elapsed atomic.Int64
	s.handler.now = func() time.Time { return time.Now().Add(time.Duration(elapsed.Load())) }
	return func(d time.Duration) { elapsed.Add(int64(d)) }
}

// songIDs are the identifiers of the songs of the music folder, by title.
func (s subsonicSuite) songIDs(me url.Values) map[string]string {
	s.t.Helper()
	ids := map[string]string{}
	for _, song := range listAt(object(s.ok("getRandomSongs", with(me, "size", "50")), "randomSongs"), "song") {
		ids[song["title"].(string)] = song["id"].(string)
	}
	return ids
}

// played decodes audio with FFmpeg and returns how long it lasts, as
// FFmpeg reports in its last time= line once it decoded it all.
func (s subsonicSuite) played(audio []byte) time.Duration {
	s.t.Helper()
	command := exec.Command(s.ffmpeg, "-hide_banner", "-i", "pipe:0", "-f", "null", "-")
	command.Stdin = bytes.NewReader(audio)
	out, err := command.CombinedOutput()
	if err != nil {
		s.t.Fatalf("FFmpeg could not play it: %v: %s", err, out)
	}
	match := regexp.MustCompile(`time=(\d+):(\d+):(\d+(?:\.\d+)?)`).FindAllSubmatch(out, -1)
	if len(match) == 0 {
		s.t.Fatalf("FFmpeg reported no time: %s", out)
	}
	last := match[len(match)-1]
	h, _ := strconv.Atoi(string(last[1]))
	m, _ := strconv.Atoi(string(last[2]))
	sec, _ := strconv.ParseFloat(string(last[3]), 64)
	return time.Duration((float64(h*3600+m*60) + sec) * float64(time.Second))
}

// A song streams through Polyfin as it is, with byte ranges, and is
// converted when the app asks for another format, a lower bitrate or a
// start further on, or when it is above the user's bitrate limit: FFmpeg
// 9.1 plays each. Streams hold the user's playbacks at once per app
// password, are listed among the sessions and as now playing, and a
// download is the file, for a user who may download.
func TestSubsonicStreamsPlayThroughPolyfin(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	alex, password := s.listener("alex", "Car", func(c *accounts.UserChanges) { c.MaxPlaybacks = new(1) })
	me := signedIn("alex", password)
	ids := s.songIDs(me)
	first := ids["First Light"]

	answer := s.request(http.MethodGet, "stream", with(me, "id", first), nil)
	if answer.status != http.StatusOK || answer.header.Get("Content-Type") != "audio/flac" || !bytes.HasPrefix(answer.body, []byte("fLaC")) {
		t.Fatalf("as it is: %d %s %q", answer.status, answer.header.Get("Content-Type"), answer.body[:min(len(answer.body), 16)])
	}
	if length := s.played(answer.body); length < 31*time.Second || length > 33*time.Second {
		t.Errorf("as it is, FFmpeg played %v", length)
	}
	ranged, err := http.NewRequest(http.MethodGet, s.api+"stream?"+with(me, "id", first).Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ranged.Header.Set("Range", "bytes=100-199")
	response, err := http.DefaultClient.Do(ranged)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusPartialContent || !strings.HasPrefix(response.Header.Get("Content-Range"), "bytes 100-199/") {
		t.Errorf("a range: %d %s", response.StatusCode, response.Header.Get("Content-Range"))
	}

	for _, c := range []struct {
		what        string
		params      []string
		contentType string
		from, to    time.Duration
	}{
		{"as MP3 at 128 kb/s", []string{"format", "mp3", "maxBitRate", "128"}, "audio/mpeg", 31 * time.Second, 33 * time.Second},
		{"at 96 kb/s", []string{"maxBitRate", "96"}, "audio/mpeg", 31 * time.Second, 33 * time.Second},
		{"as Opus", []string{"format", "opus"}, "audio/ogg", 31 * time.Second, 33 * time.Second},
		{"from 20 seconds on", []string{"format", "mp3", "timeOffset", "20"}, "audio/mpeg", 11 * time.Second, 13 * time.Second},
	} {
		answer := s.request(http.MethodGet, "stream", with(me, append([]string{"id", first}, c.params...)...), nil)
		if answer.status != http.StatusOK || answer.header.Get("Content-Type") != c.contentType {
			t.Errorf("%s: %d %s %s", c.what, answer.status, answer.header.Get("Content-Type"), answer.body[:min(len(answer.body), 200)])
			continue
		}
		if length := s.played(answer.body); length < c.from || length > c.to {
			t.Errorf("%s, FFmpeg played %v", c.what, length)
		}
	}

	// What the app plays is listed among the sessions and as now playing.
	sessions, err := s.handler.LiveSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, session := range sessions {
		if session.Device.DeviceName == "Car" && session.Device.Client == "Test app" && session.Item.ID.String() == first && session.User.ID == alex.ID {
			found = true
		}
	}
	if !found {
		t.Errorf("sessions: %+v", sessions)
	}
	playing := listAt(object(s.ok("getNowPlaying", me), "nowPlaying"), "entry")
	if len(playing) != 1 || playing[0]["title"] != "First Light" || playing[0]["username"] != "alex" || playing[0]["playerName"] != "Car" {
		t.Errorf("now playing: %v", playing)
	}

	// One playback at once: the app password's device holds it, another
	// device of the user's is refused.
	_, other, err := s.store.CreateAppLink(t.Context(), alex.ID, accounts.AppLinkSubsonic, "Phone")
	if err != nil {
		t.Fatal(err)
	}
	if answer := s.request(http.MethodGet, "stream", with(signedIn("alex", other), "id", first), nil); answer.status != http.StatusTooManyRequests {
		t.Errorf("a second device past the limit: %d", answer.status)
	}
	if answer := s.request(http.MethodGet, "stream", with(me, "id", ids["Second Wind"]), nil); answer.status != http.StatusOK {
		t.Errorf("the device holding its place: %d", answer.status)
	}

	// Above the user's bitrate limit, a song is converted down to it, or
	// refused to a user who may not have songs converted.
	if _, err := s.store.UpdateUser(t.Context(), alex.ID, accounts.UserChanges{MaxBitrate: new(160_000)}, nil); err != nil {
		t.Fatal(err)
	}
	answer = s.request(http.MethodGet, "stream", with(me, "id", first), nil)
	if answer.status != http.StatusOK || answer.header.Get("Content-Type") != "audio/mpeg" {
		t.Errorf("above the limit: %d %s", answer.status, answer.header.Get("Content-Type"))
	} else if length := s.played(answer.body); length < 31*time.Second {
		t.Errorf("above the limit, FFmpeg played %v", length)
	}
	// FLAC takes no bitrate: under a limit, it is MP3.
	for _, params := range [][]string{{"format", "flac"}, {"format", "flac", "maxBitRate", "128"}} {
		if answer := s.request(http.MethodGet, "stream", with(me, append([]string{"id", first}, params...)...), nil); answer.status != http.StatusOK ||
			answer.header.Get("Content-Type") != "audio/mpeg" {
			t.Errorf("FLAC asked for above the limit, %v: %d %s", params, answer.status, answer.header.Get("Content-Type"))
		}
	}
	if _, err := s.store.UpdateUser(t.Context(), alex.ID, accounts.UserChanges{AudioTranscoding: new(false)}, nil); err != nil {
		t.Fatal(err)
	}
	if answer := s.call("stream", with(me, "id", first)); answer.errorCode() != ssUnauthorized {
		t.Errorf("above the limit, without conversions: %s", answer.body[:min(len(answer.body), 200)])
	}
	if _, err := s.store.UpdateUser(t.Context(), alex.ID, accounts.UserChanges{MaxBitrate: new(0)}, nil); err != nil {
		t.Fatal(err)
	}
	// Without conversions, the format the app asks for is not given: the
	// song goes as it is.
	if answer := s.request(http.MethodGet, "stream", with(me, "id", first, "format", "mp3"), nil); answer.header.Get("Content-Type") != "audio/flac" {
		t.Errorf("an MP3 asked for, without conversions: %s", answer.header.Get("Content-Type"))
	}

	// A download is the file, named.
	answer = s.request(http.MethodGet, "download", with(me, "id", first), nil)
	if answer.status != http.StatusOK || !bytes.HasPrefix(answer.body, []byte("fLaC")) ||
		!strings.Contains(answer.header.Get("Content-Disposition"), "First Light.flac") {
		t.Errorf("a download: %d %v", answer.status, answer.header)
	}
	if _, err := s.store.UpdateUser(t.Context(), alex.ID, accounts.UserChanges{ContentDownloading: new(false)}, nil); err != nil {
		t.Fatal(err)
	}
	if answer := s.call("download", with(me, "id", first)); answer.errorCode() != ssUnauthorized {
		t.Errorf("a download without the permission: %s", answer.body[:min(len(answer.body), 200)])
	}

	// Cover art resized for the size asked, to the smallest of the widths
	// Polyfin keeps (120) at or above it: the cover is 256 pixels.
	album := listAt(object(s.ok("getAlbumList2", with(me, "type", "alphabeticalByArtist", "size", "1", "offset", "2")), "albumList2"), "album")
	answer = s.request(http.MethodGet, "getCoverArt", with(me, "id", album[0]["id"].(string), "size", "64"), nil)
	if config, _, err := image.DecodeConfig(bytes.NewReader(answer.body)); err != nil || config.Width != 120 || config.Height != 120 {
		t.Errorf("cover art at 64: %v %+v", err, config)
	}
}

// listens counts the listens kept of song for user, and the latest's
// start.
func (s subsonicSuite) listens(user accounts.ID, song string) (int, time.Time) {
	s.t.Helper()
	var count int
	var latest *time.Time
	if err := s.pool.QueryRow(s.t.Context(), "SELECT count(*), max(started_at) FROM music_listens WHERE user_id = $1 AND song_id = $2",
		user, song).Scan(&count, &latest); err != nil {
		s.t.Fatal(err)
	}
	if latest == nil {
		return count, time.Time{}
	}
	return count, *latest
}

// A scrobble of a song as listened to keeps a listen of it: one Polyfin
// followed is counted at its end, by the listens' rule or, as the app
// says, once; one it did not see play is trusted, dated when it played;
// a scrobble of a song already counted keeps nothing more. A scrobble of
// a song as now playing makes it what the app plays, which a stream of
// another song, read ahead, does not change.
func TestSubsonicScrobblesMakeListens(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	advance := s.listeningClock()
	alex, password := s.listener("alex", "Car", nil)
	me := signedIn("alex", password)
	ids := s.songIDs(me)
	first, second, far := ids["First Light"], ids["Second Wind"], ids["Far Call"]
	nowPlaying := func() []string {
		t.Helper()
		return fieldOf(listAt(object(s.ok("getNowPlaying", me), "nowPlaying"), "entry"), "title")
	}

	// Now playing, then scrobbled as listened to: counted when the next
	// song ends it, once.
	s.ok("scrobble", with(me, "id", first, "submission", "false"))
	if got := nowPlaying(); len(got) != 1 || got[0] != "First Light" {
		t.Errorf("now playing: %v", got)
	}
	// Another member does not see it; an administrator does.
	_, samPassword := s.listener("sam", "Phone", nil)
	if playing := listAt(object(s.ok("getNowPlaying", signedIn("sam", samPassword)), "nowPlaying"), "entry"); len(playing) != 0 {
		t.Errorf("another member's now playing: %v", playing)
	}
	_, rootPassword := s.listener("root", "Desk", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	playing := listAt(object(s.ok("getNowPlaying", signedIn("root", rootPassword)), "nowPlaying"), "entry")
	if len(playing) != 1 || playing[0]["username"] != "alex" || playing[0]["title"] != "First Light" {
		t.Errorf("an administrator's now playing: %v", playing)
	}
	// A stream of another song while the app reports what it plays is
	// read ahead.
	if answer := s.request(http.MethodGet, "stream", with(me, "id", second), nil); answer.status != http.StatusOK {
		t.Fatalf("a stream: %d", answer.status)
	}
	if got := nowPlaying(); len(got) != 1 || got[0] != "First Light" {
		t.Errorf("now playing, the next song read ahead: %v", got)
	}
	s.ok("scrobble", with(me, "id", first))
	if count, _ := s.listens(alex.ID, first); count != 0 {
		t.Errorf("listens while it plays: %d", count)
	}
	s.ok("scrobble", with(me, "id", second, "submission", "false"))
	if got := nowPlaying(); len(got) != 1 || got[0] != "Second Wind" {
		t.Errorf("now playing the next: %v", got)
	}
	if count, _ := s.listens(alex.ID, first); count != 1 {
		t.Errorf("listens once the next plays: %d", count)
	}
	s.ok("scrobble", with(me, "id", first))
	if count, _ := s.listens(alex.ID, first); count != 1 {
		t.Errorf("listens once scrobbled again: %d", count)
	}

	// Played offline, an hour ago: trusted, dated then.
	at := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	s.ok("scrobble", with(me, "id", far, "time", strconv.FormatInt(at.UnixMilli(), 10)))
	if count, started := s.listens(alex.ID, far); count != 1 || !started.Equal(at) {
		t.Errorf("an offline listen: %d at %v, want %v", count, started, at)
	}
	var app, device string
	if err := s.pool.QueryRow(t.Context(), "SELECT app, device FROM music_listens WHERE song_id = $1", far).Scan(&app, &device); err != nil ||
		app != "Test app" || device != "Car" {
		t.Errorf("the listen's app and device: %q %q %v", app, device, err)
	}
	if answer := s.call("scrobble", me); answer.errorCode() != ssMissing {
		t.Errorf("a scrobble of nothing: %s", answer.body)
	}

	// A song Polyfin followed from its stream long enough counts by the
	// rule, half of its 32 seconds: its scrobble afterwards keeps nothing
	// more.
	if answer := s.request(http.MethodGet, "stream", with(signedIn("alex", password), "id", far), nil); answer.status != http.StatusOK {
		t.Fatalf("a stream: %d", answer.status)
	}
	s.ok("scrobble", with(me, "id", far, "submission", "false"))
	advance(16500 * time.Millisecond)
	s.ok("scrobble", with(me, "id", second, "submission", "false"))
	if count, _ := s.listens(alex.ID, far); count != 2 {
		t.Errorf("listens of a song played half its length: %d", count)
	}
	s.ok("scrobble", with(me, "id", far))
	if count, _ := s.listens(alex.ID, far); count != 2 {
		t.Errorf("listens once scrobbled after: %d", count)
	}
}

// At a track change, the app's report of the next song and its scrobble
// of the one that played, sent at once, count one listen: whichever comes
// first, the other finds the play ended.
func TestSubsonicCountsATrackChangeOnce(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	advance := s.listeningClock()
	type device struct {
		user accounts.User
		me   url.Values
	}
	devices := make([]device, 12)
	for i := range devices {
		user, password := s.listener("user"+strconv.Itoa(i), "Car", nil)
		devices[i] = device{user, signedIn(user.Name, password)}
	}
	ids := s.songIDs(devices[0].me)
	first, second := ids["First Light"], ids["Second Wind"]
	for _, d := range devices {
		s.ok("scrobble", with(d.me, "id", first, "submission", "false"))
	}
	// Past half of its 32 seconds, a listen by the rule.
	advance(17 * time.Second)
	var wg sync.WaitGroup
	for _, d := range devices {
		for _, params := range []url.Values{with(d.me, "id", second, "submission", "false"), with(d.me, "id", first)} {
			wg.Go(func() {
				if answer := s.call("scrobble", params); answer.response["status"] != "ok" {
					t.Errorf("a scrobble: %d %s", answer.status, answer.body)
				}
			})
		}
	}
	wg.Wait()
	for _, d := range devices {
		if count, _ := s.listens(d.user.ID, first); count != 1 {
			t.Errorf("%s: %d listens", d.user.Name, count)
		}
	}
}

// A song streamed from its start to an app's cache counts once it played
// its length; the app's scrobble of that play, sent later than its length
// allows, keeps nothing more, while another scrobble of it later still is
// another listen.
func TestSubsonicCountsACachedSongOnce(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	advance := s.listeningClock()
	alex, password := s.listener("alex", "Car", nil)
	me := signedIn("alex", password)
	first := s.songIDs(me)["First Light"]
	started := time.Now()
	if answer := s.request(http.MethodGet, "stream", with(me, "id", first), nil); answer.status != http.StatusOK {
		t.Fatalf("a stream: %d", answer.status)
	}
	advance(34 * time.Second)
	// followSubsonic reports the end on its next tick.
	for deadline := time.Now().Add(5 * time.Second); ; {
		count, _ := s.listens(alex.ID, first)
		if count == 1 {
			break
		}
		if count > 1 || time.Now().After(deadline) {
			t.Fatalf("listens once it played its length: %d", count)
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.ok("scrobble", with(me, "id", first, "time", strconv.FormatInt(started.Add(12*time.Minute).UnixMilli(), 10)))
	if count, _ := s.listens(alex.ID, first); count != 1 {
		t.Errorf("listens once the app scrobbled it late: %d", count)
	}
	s.ok("scrobble", with(me, "id", first, "time", strconv.FormatInt(started.Add(30*time.Minute).UnixMilli(), 10)))
	if count, _ := s.listens(alex.ID, first); count != 2 {
		t.Errorf("listens of another play from the cache: %d", count)
	}
}

// A stream ends within a recheck once its app password no longer opens
// it: revoked, its user disabled, the user's permission or the server's
// setting taken away. What its app plays ends too, converted, as it is
// and as a download.
func TestSubsonicStreamsStopWithTheirPassword(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	s.handler.iptvRecheck = 50 * time.Millisecond
	dir := t.TempDir()
	// 20 minutes: about 48 MB as MP3 at 320 kb/s, more than a connection
	// holds unread.
	s.song(dir, "Long Band/Long Play/01 Long Song.flac", 1200, "title=Long Song", "artist=Long Band", "album=Long Play", "track=1")
	s.scanned("Long", dir)
	revoke := func(user accounts.User) {
		links, err := s.store.AppLinks(t.Context(), user.ID, accounts.AppLinkSubsonic)
		if err != nil || len(links) != 1 {
			t.Fatalf("app passwords: %v %v", links, err)
		}
		if _, err := s.store.RevokeAppLink(t.Context(), links[0].ID, accounts.AppLinkSubsonic, &user.ID); err != nil {
			t.Fatal(err)
		}
	}
	converted := []string{"format", "mp3", "maxBitRate", "320"}
	// The FLAC is about 18.7 MB: a stream as it is or a download that
	// ends sends far less of it.
	for i, c := range []struct {
		what          string
		method        string
		ask           []string
		most          int64
		stop, restore func(user accounts.User)
	}{
		{"revoked", "stream", converted, 16 << 20, revoke, nil},
		{"its user disabled", "stream", converted, 16 << 20, func(user accounts.User) {
			if _, err := s.store.UpdateUser(t.Context(), user.ID, accounts.UserChanges{IsDisabled: new(true)}, nil); err != nil {
				t.Fatal(err)
			}
		}, nil},
		{"the permission taken", "stream", converted, 16 << 20, func(user accounts.User) {
			if _, err := s.store.UpdateUser(t.Context(), user.ID, accounts.UserChanges{SubsonicApps: new(false)}, nil); err != nil {
				t.Fatal(err)
			}
		}, nil},
		{"the setting off", "stream", converted, 16 << 20, func(accounts.User) {
			s.setting(t, func(settings *accounts.Settings) { settings.SubsonicApps = false })
		}, func(accounts.User) {
			s.setting(t, func(settings *accounts.Settings) { settings.SubsonicApps = true })
		}},
		{"revoked, as it is", "stream", nil, 8 << 20, revoke, nil},
		{"revoked, a download", "download", nil, 8 << 20, revoke, nil},
	} {
		device := "Device " + strconv.Itoa(i)
		user, password := s.listener("user"+strconv.Itoa(i), device, nil)
		me := signedIn(user.Name, password)
		var long string
		for _, song := range listAt(object(s.ok("search3", with(me, "query", "Long Song")), "searchResult3"), "song") {
			long, _ = song["id"].(string)
		}
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
			s.api+c.method+"?"+with(me, append([]string{"id", long}, c.ask...)...).Encode(), nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(response.Body, make([]byte, 64<<10)); err != nil {
			t.Fatalf("%s: %d %v", c.what, response.StatusCode, err)
		}
		listed := func() bool {
			sessions, err := s.handler.LiveSessions(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			return slices.ContainsFunc(sessions, func(session LiveSession) bool { return session.Device.DeviceName == device })
		}
		// A download is no playback: it shows in no session.
		if c.method == "stream" && !listed() {
			t.Errorf("%s: not listed while it plays", c.what)
		}
		c.stop(user)
		time.Sleep(time.Second)
		read := make(chan int64, 1)
		go func() {
			n, _ := io.Copy(io.Discard, response.Body)
			read <- n
		}()
		select {
		case n := <-read:
			if n > c.most {
				t.Errorf("%s: %d more bytes", c.what, n)
			}
		case <-time.After(30 * time.Second):
			t.Errorf("%s: the stream goes on", c.what)
		}
		response.Body.Close()
		for deadline := time.Now().Add(2 * time.Second); listed() && time.Now().Before(deadline); {
			time.Sleep(20 * time.Millisecond)
		}
		if listed() {
			t.Errorf("%s: still listed", c.what)
		}
		if c.restore != nil {
			c.restore(user)
		}
	}
}
