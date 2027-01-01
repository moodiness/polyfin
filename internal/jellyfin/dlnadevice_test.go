package jellyfin

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/dlna"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/plays"
)

type delayedDLNAPlayer struct {
	dlna.Player
	before func()
}

func (p *delayedDLNAPlayer) Play(w http.ResponseWriter, r *http.Request, play dlna.Play) {
	p.before()
	p.Player.Play(w, r, play)
}

// The request has passed its signature check but the player has not
// registered a reader yet when the administrator changes the account.
func TestDLNAReassignmentRefusesAPendingRange(t *testing.T) {
	t.Parallel()
	p := playing(t)
	p.remuxable(t)
	player := &delayedDLNAPlayer{Player: p.handler}
	s := shareOverDLNAWithPlayer(t, p.testServer, player)
	s.playbackSetup = p
	s.browse(t, "0", "BrowseDirectChildren", 0, 0)
	s.show(t, s.user)
	s.force(t, takingProfile)
	_, movie := s.movieRes(t)
	other := s.testServer.user("other", nil)
	read := func(viewer accounts.User) *httptest.ResponseRecorder {
		t.Helper()
		player.before = func() { s.show(t, viewer) }
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, movie, nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Range", "bytes=0-63")
		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, req)
		return w
	}
	if w := read(s.user); w.Code != http.StatusPartialContent || w.Body.Len() != 64 {
		t.Fatalf("saving the same viewer refused the range: %d, %d bytes", w.Code, w.Body.Len())
	}
	w := read(other)
	if w.Code != http.StatusForbidden || w.Body.Len() != 0 || p.handler.dlna.ofUser(s.user.ID) != 0 {
		t.Errorf("former viewer's pending range: %d, %d bytes", w.Code, w.Body.Len())
	}
}

func TestDLNAReassignedDeviceStartsAFreshPlayback(t *testing.T) {
	t.Parallel()
	s := sharingOverDLNA(t)
	s.limit(t, s.user, func(c *accounts.UserChanges) { c.MaxPlaybacks = new(1) })
	s.setting(t, func(settings *accounts.Settings) { settings.DLNAMarkPlayed = true })
	s.browse(t, "0", "BrowseDirectChildren", 0, 0)
	s.show(t, s.user)
	s.force(t, takingProfile)
	_, first := s.movieRes(t)
	// A TV reads the index and the start at once. Both ranges must
	// enter the same playback even though the user has just one place.
	var reads sync.WaitGroup
	defer reads.Wait()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var players []*stalledPlayer
	for _, span := range []string{"bytes=0-4095", "bytes=-4096"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, first, nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Range", span)
		w := &stalledPlayer{httptest.NewRecorder(), make(chan struct{}), make(chan struct{}), time.Time{}, ctx.Done()}
		players = append(players, w)
		reads.Go(func() { s.handler.ServeHTTP(w, req) })
	}
	for _, w := range players {
		select {
		case <-w.writing:
		case <-ctx.Done():
			t.Fatal("the TV did not receive both ranges")
		}
	}
	if answer := s.playbackInfo(t, "tv", s.token, s.movie, nil); answer.ErrorCode != "RateLimitExceeded" {
		t.Fatal("another app played while the TV held the user's only place")
	}

	other := s.testServer.user("other", nil)
	token := s.signIn("other", "second")
	s.show(t, other)
	_, second := s.movieRes(t)
	if r, _ := fetch(t, second, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("other viewer's movie: %d", r.StatusCode)
	}
	reads.Wait()
	for _, w := range players {
		if w.Code != http.StatusPartialContent || w.deadline.IsZero() || w.deadline.After(time.Now()) {
			t.Fatalf("the old range was not interrupted: %d, deadline %v", w.Code, w.deadline)
		}
	}
	played := func(who string) bool {
		t.Helper()
		var movie BaseItemDto
		s.get(t, "/Items/"+s.movie, who, &movie)
		return movie.UserData.Played
	}
	eventually(t, "the movie marked for the second viewer", func() bool { return played(token) })
	if played(s.token) {
		t.Error("the second viewer's play marked the movie played for the first viewer")
	}
	live, err := s.testServer.handler.LiveSessions(t.Context())
	if err != nil || len(live) != 1 || live[0].User.ID != other.ID || live[0].Playing.User != other.ID {
		t.Errorf("expected a single active stream for the second viewer, got %d sessions, %v", len(live), err)
	}
}

// Two devices may finish checking the user's other apps at the same time.
// Only one can take the last place.
func TestDLNADevicesCompeteForTheLastPlayback(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	user := s.user("member", func(c *accounts.UserChanges) { c.MaxPlaybacks = new(1) })
	var requests sync.WaitGroup
	start := make(chan struct{})
	for i := range 8 {
		requests.Go(func() {
			play := dlna.Play{Device: dlna.Device{ID: accounts.ID{byte(i + 1)}}, User: user, Item: library.Item{ID: accounts.ID{1}}}
			<-start
			_, done, err := s.handler.beginDLNA(t.Context(), play, dlnaPlayer, accounts.ID{2}, plays.DirectPlay, plays.Converted{}, time.Minute)
			if err == nil {
				done()
			} else if !errors.Is(err, errDLNALimit) {
				t.Error(err)
			}
		})
	}
	close(start)
	requests.Wait()
	if n := s.handler.dlna.ofUser(user.ID); n != 1 {
		t.Errorf("%d devices started at a limit of 1", n)
	}
}

// A player can discover the sidecar in the directory or ask for it while
// reading the video. Both routes must serve the viewer's selected track.
func TestDLNADeviceReadsSelectedCaptions(t *testing.T) {
	t.Parallel()
	d := sharingOverDLNA(t)
	if status := d.configure(t, "/Users/Configuration", d.token, map[string]any{"SubtitleLanguagePreference": "fre", "SubtitleMode": "Always"}); status != http.StatusNoContent {
		t.Fatal(status)
	}
	d.browse(t, "0", "BrowseDirectChildren", 0, 0)
	d.show(t, d.user)
	d.force(t, strings.Replace(takingProfile, "</Profile>", `<SubtitleProfiles><SubtitleProfile format="srt" method="External" /></SubtitleProfiles></Profile>`, 1))
	_, video := d.movieRes(t)
	response, _ := fetch(t, video, map[string]string{"Range": "bytes=0-63", "getCaptionInfo.sec": "1"})
	address := response.Header.Get("CaptionInfo.sec")
	if response.StatusCode != http.StatusPartialContent || address == "" {
		t.Fatalf("caption request: %d, address given %t", response.StatusCode, address != "")
	}
	// Browsing never asks a subtitle addon. Now that playback has
	// selected a track the directory also lists it.
	_, items := parseDIDL(t, d.browse(t, "I"+d.movie, "BrowseMetadata", 0, 0).didl)
	if len(items) != 1 || len(items[0].Res) != 2 || items[0].Res[1].ProtocolInfo != "http-get:*:text/srt:*" {
		t.Fatalf("the movie did not offer SubRip captions: %v", titles(items))
	}
	for _, url := range []string{address, items[0].Res[1].URL} {
		r, body := fetch(t, url, nil)
		if r.StatusCode != http.StatusOK || !bytes.Contains(body, []byte("Bonjour")) {
			t.Fatalf("sidecar: %d, %d bytes", r.StatusCode, len(body))
		}
	}
	d.show(t, d.testServer.user("other", nil))
	if r, _ := fetch(t, address, nil); r.StatusCode != http.StatusForbidden {
		t.Fatalf("previous viewer's captions: %d", r.StatusCode)
	}
}

// A song offered as MP3 may be offered in its original format once the
// server knows it and a profile taking FLAC has been chosen.
func TestDLNAAlbumPlayback(t *testing.T) {
	t.Parallel()
	ffmpeg, flac := tone(t)
	s := newProbingServer(t, 10, filepath.Join(filepath.Dir(ffmpeg), "ffprobe"))
	_, _, views := listening(t, s, newFakeEclipse(t, flac).url)
	user := mustUser(t, s, "listener")
	d := shareOverDLNA(t, s)
	d.browse(t, "0", "BrowseDirectChildren", 0, 0)
	d.show(t, user)
	d.force(t, takingProfile)
	albums, _ := parseDIDL(t, d.browse(t, "M"+views["New Releases"], "BrowseDirectChildren", 0, 0).didl)
	index := slices.Index(titles(albums), "Sine Studies")
	if index < 0 {
		t.Fatalf("albums: %v", titles(albums))
	}
	_, songs := parseDIDL(t, d.browse(t, albums[index].ID, "BrowseDirectChildren", 0, 0).didl)
	if !slices.Equal(titles(songs), []string{"First Light", "Second Wind"}) || len(songs[0].Res) != 1 {
		t.Fatalf("songs: %v", titles(songs))
	}
	mp3 := songs[0].Res[0].URL
	if r, _ := fetch(t, mp3, map[string]string{"TimeSeekRange.dlna.org": "npt=NaN-"}); r.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("invalid time seek: %d", r.StatusCode)
	}
	response, body := fetch(t, mp3, map[string]string{"TimeSeekRange.dlna.org": "npt=2-"})
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "audio/mpeg" || response.Header.Get("TimeSeekRange.DLNA.ORG") != "npt=0:00:02.000-0:00:10.000/0:00:10.000" || len(body) == 0 {
		t.Fatalf("MP3: %d, %v, %d bytes", response.StatusCode, response.Header, len(body))
	}
	d.force(t, `<Profile><Name>FLAC</Name><DirectPlayProfiles><DirectPlayProfile type="Audio" container="flac" audioCodec="flac"/></DirectPlayProfiles></Profile>`)
	_, items := parseDIDL(t, d.browse(t, songs[0].ID, "BrowseMetadata", 0, 0).didl)
	if len(items) != 1 || len(items[0].Res) != 1 || !strings.Contains(items[0].Res[0].ProtocolInfo, "audio/flac:DLNA.ORG_OP=01") {
		t.Fatal("the FLAC profile did not offer the original track with byte ranges")
	}
	response, body = fetch(t, items[0].Res[0].URL, map[string]string{"Range": "bytes=0-3"})
	if response.StatusCode != http.StatusPartialContent || string(body) != "fLaC" {
		t.Fatalf("FLAC: %d, %d bytes", response.StatusCode, len(body))
	}
	if _, err := s.store.UpdateUser(t.Context(), user.ID, accounts.UserChanges{AudioTranscoding: new(false)}, nil); err != nil {
		t.Fatal(err)
	}
	if r, _ := fetch(t, mp3, nil); r.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("conversion disabled: %d", r.StatusCode)
	}
}

// A live stream cannot be sought. The directory and the stream must
// advertise the same capabilities to a player.
func TestDLNALiveChannel(t *testing.T) {
	t.Parallel()
	// End the source with the test even if the server still keeps the
	// idle feed available for a player returning to the channel.
	stream := streaming(tsStream(t), 0)
	provider := newLinkedProvider(t, "News", "Bulletin", "", func(w http.ResponseWriter, r *http.Request) {
		stream(w, r.WithContext(t.Context()))
	})
	s := newTestServer(t, 10)
	user := s.user("member", nil)
	other := s.user("other", nil)
	source, channel := addLinked(t, s, "News", provider)
	seedLiveTSAnalysis(t, s, sourceVersion(t, s, user, channel, source).ID)
	d := shareOverDLNA(t, s)
	d.browse(t, "0", "BrowseDirectChildren", 0, 0)
	d.show(t, user)
	_, channels := parseDIDL(t, d.browse(t, "livetv", "BrowseDirectChildren", 0, 0).didl)
	if len(channels) != 1 || channels[0].ID != "I"+channel.String() || len(channels[0].Res) != 1 {
		t.Fatalf("channels: %v", titles(channels))
	}
	resource := channels[0].Res[0]
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, resource.URL, nil)
	r, err := testClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var packets [2 * 188]byte
	if _, err := io.ReadFull(r.Body, packets[:]); err != nil || r.StatusCode != http.StatusOK || packets[0] != 0x47 || packets[188] != 0x47 {
		t.Fatalf("MPEG-TS: %d, %v", r.StatusCode, err)
	}
	flags := r.Header.Get("ContentFeatures.DLNA.ORG")
	if !strings.HasPrefix(flags, "DLNA.ORG_OP=00;DLNA.ORG_CI=0;") || !strings.HasSuffix(resource.ProtocolInfo, ":"+flags) {
		t.Errorf("live resource: %q, stream: %q", resource.ProtocolInfo, flags)
	}
	// A live channel may never make a second request. Changing the
	// viewer must close the first one's stream and release their place.
	d.show(t, other)
	if _, err := io.Copy(io.Discard, r.Body); err != nil && !errors.Is(err, io.ErrUnexpectedEOF) || ctx.Err() != nil {
		t.Fatalf("the old stream did not end after reassigning the device: %v", err)
	}
	if count := s.handler.dlna.ofUser(user.ID); count != 0 {
		t.Errorf("the old viewer still holds %d playbacks", count)
	}
}

// A TV may keep the ID of a season and ask for it again when the viewer
// returns from an episode.
func TestDLNABrowseASeason(t *testing.T) {
	t.Parallel()
	x := newAddonShows(t, 1, 3)
	d := shareOverDLNA(t, x.testServer)
	d.browse(t, "0", "BrowseDirectChildren", 0, 0)
	d.show(t, x.member)
	shows, _ := parseDIDL(t, d.browse(t, "C"+x.library, "BrowseDirectChildren", 0, 0).didl)
	if len(shows) != 1 {
		t.Fatalf("shows: %v", titles(shows))
	}
	seasons, _ := parseDIDL(t, d.browse(t, shows[0].ID, "BrowseDirectChildren", 0, 0).didl)
	if len(seasons) != 1 {
		t.Fatalf("seasons: %v", titles(seasons))
	}
	season := seasons[0]
	page := d.browse(t, season.ID, "BrowseDirectChildren", 1, 1)
	_, episodes := parseDIDL(t, page.didl)
	if page.total != 3 || len(episodes) != 1 || episodes[0].Title != "Episode 2" || len(episodes[0].Res) != 1 {
		t.Fatalf("page of %s: %v of %d", season.Title, titles(episodes), page.total)
	}
	back, _ := parseDIDL(t, d.browse(t, season.ID, "BrowseMetadata", 0, 0).didl)
	if len(back) != 1 || back[0].ID != season.ID || back[0].Title != season.Title {
		t.Fatalf("returning to %q found %v", season.Title, titles(back))
	}
}
