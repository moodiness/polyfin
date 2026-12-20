package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
)

// linkedProvider serves an M3U list of one channel in a category, with
// guide identifier guide when set, whose stream answers as answer does;
// streams counts the requests of its stream.
type linkedProvider struct {
	url     string
	streams atomic.Int32
}

func newLinkedProvider(t *testing.T, category, name, guide string, answer http.HandlerFunc) *linkedProvider {
	t.Helper()
	p := &linkedProvider{}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/get.php" {
			id := ""
			if guide != "" {
				id = ` tvg-id="` + guide + `"`
			}
			_, _ = fmt.Fprintf(w, "#EXTM3U\n#EXTINF:-1%s group-title=%q,%s\n%s/live/zeb.ts\n", id, category, name, server.URL)
			return
		}
		p.streams.Add(1)
		answer(w, r)
	}))
	t.Cleanup(server.Close)
	p.url = server.URL
	return p
}

// The answers of the providers' streams.
var (
	missing = func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
	failing = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }
	webPage = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<!DOCTYPE html><html><body>Welcome</body></html>"+string(make([]byte, 2048)))
	}
	noTuner = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-HDHomeRun-Error", "805 All Tuners In Use")
		w.WriteHeader(http.StatusServiceUnavailable)
	}
)

// streaming answers stream as a live source does, a piece at a time, for
// at most bytes of it (0 for no end), then ends.
func streaming(stream []byte, bytes int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		sent := 0
		for r.Context().Err() == nil {
			for at := 0; at < len(stream) && r.Context().Err() == nil; at += 32 << 10 {
				piece := stream[at:min(at+32<<10, len(stream))]
				if bytes > 0 && sent+len(piece) > bytes {
					return
				}
				if _, err := w.Write(piece); err != nil {
					return
				}
				sent += len(piece)
				w.(http.Flusher).Flush()
				time.Sleep(20 * time.Millisecond)
			}
		}
	}
}

// addLinked adds a server's source of provider, named name, and returns
// it with its channel's item identifier.
func addLinked(t *testing.T, s testServer, name string, provider *linkedProvider) (accounts.ID, accounts.ID) {
	t.Helper()
	addon, err := s.iptv.Add(t.Context(), addons.Shared(), iptv.NewSource{Name: name, Account: iptv.Account{Kind: addons.KindM3U,
		URL: provider.url + "/get.php"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	_, channels, err := s.iptv.ListChannels(t.Context(), addons.Shared(), addon.ID, iptv.ChannelFilter{})
	if err != nil || len(channels) != 1 {
		t.Fatalf("%s's channels: %+v %v", name, channels, err)
	}
	return addon.ID, channels[0].ID
}

// sourceVersion is the version of a linked channel's source.
func sourceVersion(t *testing.T, s testServer, user accounts.User, channel, source accounts.ID) library.Version {
	t.Helper()
	versions, err := s.library.Versions(library.ForRecordings(t.Context()), user, channel)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range versions {
		if v.Origin.Addon == source {
			return v
		}
	}
	t.Fatalf("no version of %v among %+v", source, versions)
	return library.Version{}
}

// seedLiveTSAnalysis seeds a live MPEG-TS analysis of a version.
func seedLiveTSAnalysis(t *testing.T, s testServer, version accounts.ID) {
	t.Helper()
	seedVersionShape(t, s, version, nil)
}

// seedVersionShape seeds a live MPEG-TS analysis of a version, as change
// makes it when set.
func seedVersionShape(t *testing.T, s testServer, version accounts.ID, change func(*media.Analysis)) {
	t.Helper()
	seedAnalysisIn(t, s, "media_analyses", version, change)
}

// seedKeptShape keeps a live MPEG-TS analysis of a version as a play keeps
// it: in live_stream_shapes, which an encoding opened again forgets.
func seedKeptShape(t *testing.T, s testServer, version accounts.ID) {
	t.Helper()
	seedAnalysisIn(t, s, "live_stream_shapes", version, nil)
}

// seedAnalysisIn writes a live MPEG-TS analysis of a version, as change
// makes it when set, into table.
func seedAnalysisIn(t *testing.T, s testServer, table string, version accounts.ID, change func(*media.Analysis)) {
	t.Helper()
	probe, err := os.ReadFile(filepath.Join(playbackFixtures, "probes", "h264-aac-mp4.json"))
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := media.Parse(probe)
	if err != nil {
		t.Fatal(err)
	}
	analysis.Format, analysis.Duration, analysis.Remote = "mpegts", 0, true
	if change != nil {
		change(&analysis)
	}
	data, _ := json.Marshal(analysis)
	if _, err := s.pool.Exec(t.Context(), "INSERT INTO "+table+" (version_id, analysis) VALUES ($1, $2)", version, data); err != nil {
		t.Fatal(err)
	}
}

// A start of a linked channel tries its sources in order: past one whose
// stream answers an HTTP error, one that answers a page, and one whose
// tuners are all in use, the fourth plays. The two that failed are held
// back, and the next start does not ask them; the tuner, busy for the
// moment only, is asked again. Apps list the channel once, as its first
// source numbers and groups it.
func TestALinkedChannelFailsOverAsItStarts(t *testing.T) {
	t.Parallel()
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, _ := s.viewer(t, "alice", nil)
	token := s.signIn("alice", "tv")
	alpha := newLinkedProvider(t, "Alpha News", "Zeb One", "", failing)
	beta := newLinkedProvider(t, "Beta News", "Zeb One HD", "", webPage)
	gamma := newLinkedProvider(t, "Gamma News", "Zeb Tuner", "", noTuner)
	delta := newLinkedProvider(t, "Delta News", "Zeb Delta", "", streaming([]byte{0x47}, 0))
	alphaID, lead := addLinked(t, s.testServer, "Alpha", alpha)
	_, betaChannel := addLinked(t, s.testServer, "Beta", beta)
	gammaID, gammaChannel := addLinked(t, s.testServer, "Gamma", gamma)
	deltaID, deltaChannel := addLinked(t, s.testServer, "Delta", delta)
	if _, err := s.iptv.SetLinks(t.Context(), alphaID, lead, []accounts.ID{lead, betaChannel, gammaChannel, deltaChannel}); err != nil {
		t.Fatal(err)
	}
	var channels QueryResult
	s.get(t, "/LiveTv/Channels", token, &channels)
	names := make([]string, 0, len(channels.Items))
	for _, c := range channels.Items {
		names = append(names, c.Name)
	}
	if !slices.Equal(names, []string{`Zeb "One"`, "Orbe Junior", "Zeb One"}) {
		t.Errorf("the channels listed: %q", names)
	}
	if programmes := s.get(t, "/LiveTv/Channels/"+betaChannel.String(), token, nil); programmes != http.StatusNotFound {
		t.Errorf("a channel linked to another, by its identifier: %d", programmes)
	}
	played := sourceVersion(t, s.testServer, alice, lead, deltaID)
	seedLiveTSAnalysis(t, s.testServer, played.ID)
	failed := sourceVersion(t, s.testServer, alice, lead, alphaID)

	answer := s.playbackInfo(t, "tv", token, lead.String(), map[string]any{"IsPlayback": true})
	if len(answer.MediaSources) != 1 || answer.MediaSources[0].ETag != played.ID.String() {
		t.Fatalf("the start: %+v", answer)
	}
	if alpha.streams.Load() != 1 || beta.streams.Load() != 1 || gamma.streams.Load() != 1 {
		t.Errorf("sources asked: %d %d %d", alpha.streams.Load(), beta.streams.Load(), gamma.streams.Load())
	}
	until, held := s.handler.Playback.HeldBack(failed.Origin.ID)
	if remaining := time.Until(until); !held || remaining > 5*time.Minute || remaining < 4*time.Minute {
		t.Errorf("the source that failed is held back until %v (%v)", until, held)
	}
	if _, held := s.handler.Playback.HeldBack(sourceVersion(t, s.testServer, alice, lead, gammaID).Origin.ID); held {
		t.Error("a source whose tuners were in use is held back")
	}

	// Again: the sources held back are not asked; the busy tuner is.
	answer = s.playbackInfo(t, "tv", token, lead.String(), map[string]any{"IsPlayback": true})
	if len(answer.MediaSources) != 1 || answer.MediaSources[0].ETag != played.ID.String() {
		t.Fatalf("the second start: %+v", answer)
	}
	if alpha.streams.Load() != 1 || beta.streams.Load() != 1 || gamma.streams.Load() != 2 {
		t.Errorf("sources asked again: %d %d %d", alpha.streams.Load(), beta.streams.Load(), gamma.streams.Load())
	}
}

// A user's channel rule applies to each source of a linked channel: one
// whose category it hides is never asked for them, the next plays; the
// channel is listed once, and hidden whole when the rule hides its first
// source. The playlist of IPTV apps lists it once too, with the guide of
// the first of its sources that has one.
func TestChannelRulesApplyToEachLinkedSource(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, nil)
	s := newPlaylistServer(t, provider)
	member, link := s.viewer(t, "member", nil)
	token := s.signIn("member", "tv")
	other, _ := s.viewer(t, "other", nil)
	alpha := newLinkedProvider(t, "Alpha News", "Zeb Alpha", "", missing)
	beta := newLinkedProvider(t, "Hidden News", "Zeb Hidden", "", streaming([]byte{0x47}, 0))
	gamma := newLinkedProvider(t, "Gamma News", "Zeb Gamma", "", streaming([]byte{0x47}, 0))
	alphaID, lead := addLinked(t, s.testServer, "Alpha", alpha)
	betaID, betaChannel := addLinked(t, s.testServer, "Beta", beta)
	gammaID, gammaChannel := addLinked(t, s.testServer, "Gamma", gamma)
	zeb := lineupChannel(t, s, `Zeb "One"`)
	// The playlist's own Zeb, with its guide, is the last source.
	if _, err := s.iptv.SetLinks(t.Context(), alphaID, lead, []accounts.ID{lead, betaChannel, gammaChannel, zeb.ID}); err != nil {
		t.Fatal(err)
	}
	s.limit(t, member, func(c *accounts.UserChanges) {
		c.LiveTvChannels = &accounts.ChannelRule{Mode: accounts.ChannelsExcept, Groups: []string{channelChoice(t, s.testServer, true, "Hidden News")}}
	})
	for _, source := range []accounts.ID{betaID, gammaID} {
		seedLiveTSAnalysis(t, s.testServer, sourceVersion(t, s.testServer, other, lead, source).ID)
	}
	member, err := s.store.User(t.Context(), member.ID)
	if err != nil {
		t.Fatal(err)
	}
	versions, err := s.library.Versions(t.Context(), member, lead)
	if err != nil || len(versions) != 3 || slices.ContainsFunc(versions, func(v library.Version) bool { return v.Origin.Addon == betaID }) {
		t.Fatalf("the member's sources: %+v %v", versions, err)
	}
	played := sourceVersion(t, s.testServer, member, lead, gammaID)
	answer := s.playbackInfo(t, "tv", token, lead.String(), map[string]any{"IsPlayback": true})
	if len(answer.MediaSources) != 1 || answer.MediaSources[0].ETag != played.ID.String() || beta.streams.Load() != 0 {
		t.Errorf("the member's start: %+v, the hidden source asked %d times", answer, beta.streams.Load())
	}

	// The guide is the first source's that has one: the playlist's Zeb.
	_, body := getIPTV(t, s.url+"/iptv/"+link+"/playlist.m3u", nil)
	_, entries := parseM3U(t, string(body))
	var listed []string
	for _, e := range entries {
		listed = append(listed, e.name)
	}
	if !slices.Equal(listed, []string{"Orbe Junior", "Zeb Alpha"}) {
		t.Errorf("the playlist lists %q", listed)
	}
	programmes := guidePrograms(t, s.testServer, token)
	if tonight, ok := programmes["Zeb Tonight"]; !ok || tonight.ChannelId == nil || *tonight.ChannelId != lead.String() {
		t.Errorf("the linked channel's guide: %+v", programmes)
	}

	// A source the rule hides gives neither the guide nor a play.
	s.limit(t, member, func(c *accounts.UserChanges) {
		c.LiveTvChannels = &accounts.ChannelRule{Mode: accounts.ChannelsExcept,
			Groups: []string{channelChoice(t, s.testServer, true, "Hidden News"), channelChoice(t, s.testServer, true, "News")}}
	})
	if tonight, ok := guidePrograms(t, s.testServer, token)["Zeb Tonight"]; ok {
		t.Errorf("a hidden source gives the linked channel its guide: %+v", tonight)
	}
	member, err = s.store.User(t.Context(), member.ID)
	if err != nil {
		t.Fatal(err)
	}
	if versions, err := s.library.Versions(t.Context(), member, lead); err != nil || slices.ContainsFunc(versions, func(v library.Version) bool {
		return v.Origin.Addon == betaID || v.Origin.Addon == s.source
	}) {
		t.Errorf("the member's sources with two hidden: %+v %v", versions, err)
	}

	// A rule hiding the first source's category hides the channel whole.
	s.limit(t, member, func(c *accounts.UserChanges) {
		c.LiveTvChannels = &accounts.ChannelRule{Mode: accounts.ChannelsExcept, Groups: []string{channelChoice(t, s.testServer, true, "Alpha News")}}
	})
	var channels QueryResult
	s.get(t, "/LiveTv/Channels", token, &channels)
	if len(channels.Items) != 1 || channels.Items[0].Name != "Orbe Junior" {
		t.Errorf("the channels of a member whose rule hides the first source: %+v", channels.Items)
	}
}

// A linked channel an IPTV app plays as MPEG-TS goes on from its next
// source once its stream ends, in the same answer: the app reads on, the
// source that ended is held back, and the dashboard names the source the
// play went on from.
func TestARelayedLinkedChannelGoesOnFromItsNextSource(t *testing.T) {
	t.Parallel()
	stream := tsStream(t)
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, link := s.viewer(t, "alice", nil)
	alpha := newLinkedProvider(t, "Alpha News", "Zeb Alpha", "", streaming(stream, 256<<10))
	beta := newLinkedProvider(t, "Beta News", "Zeb Beta", "", streaming(stream, 0))
	alphaID, lead := addLinked(t, s.testServer, "Alpha", alpha)
	betaID, betaChannel := addLinked(t, s.testServer, "Beta", beta)
	if _, err := s.iptv.SetLinks(t.Context(), alphaID, lead, []accounts.ID{lead, betaChannel}); err != nil {
		t.Fatal(err)
	}
	first, next := sourceVersion(t, s.testServer, alice, lead, alphaID), sourceVersion(t, s.testServer, alice, lead, betaID)
	seedLiveTSAnalysis(t, s.testServer, first.ID)
	seedLiveTSAnalysis(t, s.testServer, next.ID)
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.url+"/iptv/"+link+"/channels/"+lead.String()+".ts", nil)
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	// Past what the first source sent, the app reads on.
	read, err := io.CopyN(io.Discard, response.Body, 768<<10)
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("read %d bytes: %d %v", read, response.StatusCode, err)
	}
	if beta.streams.Load() != 1 {
		t.Errorf("the next source was asked %d times", beta.streams.Load())
	}
	if _, held := s.handler.Playback.HeldBack(first.Origin.ID); !held {
		t.Error("the source that ended is not held back")
	}
	sessions, err := s.handler.LiveSessions(t.Context())
	if err != nil || len(sessions) != 1 || sessions[0].Switched != next.Name+" (Beta)" {
		t.Errorf("the session: %+v %v", sessions, err)
	}
}

// A linked channel FFmpeg converts into HLS goes on from its next source
// once its stream ends: the live playlist carries on after a
// discontinuity, the segments after it play, the source that ended is
// held back, and the play session tells the source it went on from.
func TestAConvertedLinkedChannelGoesOnFromItsNextSource(t *testing.T) {
	t.Parallel()
	stream := tsStream(t)
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, _ := s.viewer(t, "alice", nil)
	token := s.signIn("alice", "tv")
	alpha := newLinkedProvider(t, "Alpha News", "Zeb Alpha", "", streaming(stream, 1<<20))
	beta := newLinkedProvider(t, "Beta News", "Zeb Beta", "", streaming(stream, 0))
	alphaID, lead := addLinked(t, s.testServer, "Alpha", alpha)
	betaID, betaChannel := addLinked(t, s.testServer, "Beta", beta)
	if _, err := s.iptv.SetLinks(t.Context(), alphaID, lead, []accounts.ID{lead, betaChannel}); err != nil {
		t.Fatal(err)
	}
	first, next := sourceVersion(t, s.testServer, alice, lead, alphaID), sourceVersion(t, s.testServer, alice, lead, betaID)
	seedLiveTSAnalysis(t, s.testServer, first.ID)
	seedLiveTSAnalysis(t, s.testServer, next.ID)

	source := livePlaybackInfo(t, s.testServer, token, lead.String(), "swiftfin-native")
	if source.TranscodingUrl == "" {
		t.Fatalf("the linked channel is not converted: %+v", source)
	}
	base := s.url + source.TranscodingUrl[:strings.Index(source.TranscodingUrl, "master.m3u8")]
	query := source.TranscodingUrl[strings.Index(source.TranscodingUrl, "?"):]
	var uris []string
	var breaks []int
	deadline := time.Now().Add(time.Minute)
	for len(breaks) == 0 || len(uris) <= breaks[0] {
		if time.Now().After(deadline) {
			t.Fatalf("no discontinuity in the live playlist: %q", uris)
		}
		status, _, playlist := fetchText(t, base+"live.m3u8"+query)
		if status == http.StatusOK {
			uris, breaks = segmentsOf(playlist)
			// Read as a player does, to keep the play going.
			if len(uris) > 0 {
				fetchSegment(t, base+uris[len(uris)-1])
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	if segment := fetchSegment(t, base+uris[breaks[0]]); segment == "" {
		t.Error("the segment after the discontinuity is empty")
	}
	if beta.streams.Load() == 0 {
		t.Error("the next source was not asked")
	}
	if _, held := s.handler.Playback.HeldBack(first.Origin.ID); !held {
		t.Error("the source that ended is not held back")
	}
	session := source.TranscodingUrl[strings.Index(source.TranscodingUrl, "PlaySessionId=")+len("PlaySessionId="):]
	session = session[:strings.Index(session, "&")]
	if switched, ok := s.handler.Playback.SwitchedTo(session); !ok || switched.ID != next.ID {
		t.Errorf("the play session went on from %+v (%v), want %v", switched, ok, next.ID)
	}
	if status, _ := s.call(http.MethodDelete, "/Videos/ActiveEncodings?playSessionId="+session, app("tv", token), nil); status != http.StatusNoContent {
		t.Errorf("stopping: %d", status)
	}
}

// Each source of a linked channel is reached as it is on its own: one on
// the local network plays its local stream, while one on the internet is
// confined to public addresses, its stream naming a local one never asked
// for, even once the first source failed.
func TestALinkedChannelReachesEachSourceAsItsOwn(t *testing.T) {
	t.Parallel()
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, _ := s.viewer(t, "alice", nil)
	token := s.signIn("alice", "tv")
	alpha := newLinkedProvider(t, "Alpha News", "Zeb Alpha", "", failing)
	beta := newLinkedProvider(t, "Beta News", "Zeb Beta", "", streaming([]byte{0x47}, 0))
	alphaID, lead := addLinked(t, s.testServer, "Alpha", alpha)
	betaID, betaChannel := addLinked(t, s.testServer, "Beta", beta)
	if _, err := s.iptv.SetLinks(t.Context(), alphaID, lead, []accounts.ID{lead, betaChannel}); err != nil {
		t.Fatal(err)
	}
	// Beta was last read from the internet.
	if _, err := s.pool.Exec(t.Context(), "UPDATE addons SET network = 'public' WHERE id = $1", betaID); err != nil {
		t.Fatal(err)
	}
	first, next := sourceVersion(t, s.testServer, alice, lead, alphaID), sourceVersion(t, s.testServer, alice, lead, betaID)
	if first.Confined || !next.Confined {
		t.Fatalf("confined: the local source %v, the one on the internet %v", first.Confined, next.Confined)
	}
	seedLiveTSAnalysis(t, s.testServer, next.ID)
	status, _ := s.call(http.MethodPost, "/Items/"+lead.String()+"/PlaybackInfo", app("tv", token), map[string]any{"IsPlayback": true})
	if alpha.streams.Load() != 1 || beta.streams.Load() != 0 {
		t.Errorf("the start (%d) asked the local source %d times, the confined one's local stream %d times",
			status, alpha.streams.Load(), beta.streams.Load())
	}
}

// linkedSource is a source of a linked channel: its provider, its
// identifier and its channel's item identifier.
type linkedSource struct {
	provider    *linkedProvider
	id, channel accounts.ID
}

// linkAll adds a server's source of each provider, named Source 1, Source
// 2 and so on, and links their channels in that order.
func linkAll(t *testing.T, s testServer, providers ...*linkedProvider) []linkedSource {
	t.Helper()
	sources := make([]linkedSource, len(providers))
	channels := make([]accounts.ID, len(providers))
	for i, p := range providers {
		id, channel := addLinked(t, s, fmt.Sprintf("Source %d", i+1), p)
		sources[i], channels[i] = linkedSource{p, id, channel}, channel
	}
	if _, err := s.iptv.SetLinks(t.Context(), sources[0].id, channels[0], channels); err != nil {
		t.Fatal(err)
	}
	return sources
}

// firstThen answers the first request of a stream as first does, the
// next ones as then does.
func firstThen(first, then http.HandlerFunc) http.HandlerFunc {
	var asked atomic.Int32
	return func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) == 1 {
			first(w, r)
			return
		}
		then(w, r)
	}
}

// openAppChannel opens a channel's stream as an IPTV app does, and reads
// n bytes of it.
func openAppChannel(t *testing.T, s playlistServer, link string, channel accounts.ID, n int64) *http.Response {
	t.Helper()
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.url+"/iptv/"+link+"/channels/"+channel.String()+".ts", nil)
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if read, err := io.CopyN(io.Discard, response.Body, n); err != nil || response.StatusCode != http.StatusOK {
		response.Body.Close()
		t.Fatalf("read %d bytes: %d %v", read, response.StatusCode, err)
	}
	return response
}

// leaveAppChannel closes an IPTV app's stream, and waits for its play to
// end.
func leaveAppChannel(t *testing.T, s playlistServer, response *http.Response) {
	t.Helper()
	response.Body.Close()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if sessions, err := s.handler.LiveSessions(t.Context()); err == nil && len(sessions) == 0 {
			break
		}
	}
	// The handler returns once the play left the sessions.
	time.Sleep(300 * time.Millisecond)
}

// A source whose stream fails as an IPTV app starts a linked channel is
// held back as soon as the next one plays, not once the app left, and
// stays held back after.
func TestAnIPTVAppStartHoldsBackAFailedSourceAtOnce(t *testing.T) {
	t.Parallel()
	stream := tsStream(t)
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, link := s.viewer(t, "alice", nil)
	sources := linkAll(t, s.testServer, newLinkedProvider(t, "Alpha News", "Zeb Alpha", "", failing),
		newLinkedProvider(t, "Beta News", "Zeb Beta", "", streaming(stream, 0)))
	lead := sources[0].channel
	first, next := sourceVersion(t, s.testServer, alice, lead, sources[0].id), sourceVersion(t, s.testServer, alice, lead, sources[1].id)
	seedLiveTSAnalysis(t, s.testServer, next.ID)
	response := openAppChannel(t, s, link, lead, 256<<10)
	if _, held := s.handler.Playback.HeldBack(first.Origin.ID); !held {
		t.Error("while the app plays from the next source, the one that failed at the start is not held back")
	}
	leaveAppChannel(t, s, response)
	if _, held := s.handler.Playback.HeldBack(first.Origin.ID); !held {
		t.Error("once the app left, the source that failed at the start is not held back")
	}
}

// The source whose stream ended during an IPTV app's play of a linked
// channel stays held back once the app left.
func TestAnIPTVAppPlayKeepsTheSourceThatEndedHeldBack(t *testing.T) {
	t.Parallel()
	stream := tsStream(t)
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, link := s.viewer(t, "alice", nil)
	sources := linkAll(t, s.testServer, newLinkedProvider(t, "Alpha News", "Zeb Alpha", "", streaming(stream, 256<<10)),
		newLinkedProvider(t, "Beta News", "Zeb Beta", "", streaming(stream, 0)))
	lead := sources[0].channel
	first, next := sourceVersion(t, s.testServer, alice, lead, sources[0].id), sourceVersion(t, s.testServer, alice, lead, sources[1].id)
	seedLiveTSAnalysis(t, s.testServer, first.ID)
	seedLiveTSAnalysis(t, s.testServer, next.ID)
	response := openAppChannel(t, s, link, lead, 768<<10)
	if _, held := s.handler.Playback.HeldBack(first.Origin.ID); !held {
		t.Fatal("the source that ended is not held back during the play")
	}
	leaveAppChannel(t, s, response)
	if _, held := s.handler.Playback.HeldBack(first.Origin.ID); !held {
		t.Error("once the app left, the source that ended during the play is no longer held back")
	}
}

// A source whose stream fails as an IPTV app starts a linked channel, its
// shape known from an earlier play, is gone on from in the same answer,
// and held back: the next start does not ask it again.
func TestAnIPTVAppStartGoesOnFromASourceWhoseStreamFails(t *testing.T) {
	t.Parallel()
	stream := tsStream(t)
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, link := s.viewer(t, "alice", nil)
	alpha := newLinkedProvider(t, "Alpha News", "Zeb Alpha", "", failing)
	sources := linkAll(t, s.testServer, alpha, newLinkedProvider(t, "Beta News", "Zeb Beta", "", streaming(stream, 0)))
	lead := sources[0].channel
	first, next := sourceVersion(t, s.testServer, alice, lead, sources[0].id), sourceVersion(t, s.testServer, alice, lead, sources[1].id)
	seedLiveTSAnalysis(t, s.testServer, first.ID)
	seedLiveTSAnalysis(t, s.testServer, next.ID)
	response := openAppChannel(t, s, link, lead, 256<<10)
	if _, held := s.handler.Playback.HeldBack(first.Origin.ID); !held {
		t.Error("the source whose stream failed is not held back during the play")
	}
	leaveAppChannel(t, s, response)
	response = openAppChannel(t, s, link, lead, 256<<10)
	defer response.Body.Close()
	if asked := alpha.streams.Load(); asked != 1 {
		t.Errorf("the source whose stream failed at the first start was asked %d times over two starts, want once", asked)
	}
}

// A relayed linked channel goes on from its next source playing as its
// app does: past one of another video codec, never asked, and 3 times at
// most, the fifth source never asked.
func TestARelayedLinkedChannelGoesOnFromSourcesOfItsCodec3TimesAtMost(t *testing.T) {
	t.Parallel()
	stream := tsStream(t)
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, link := s.viewer(t, "alice", nil)
	providers := []*linkedProvider{newLinkedProvider(t, "News", "Zeb 1", "", streaming(stream, 256<<10)),
		newLinkedProvider(t, "News", "Zeb 2", "", streaming(stream, 0))}
	for n := 3; n <= 6; n++ {
		providers = append(providers, newLinkedProvider(t, "News", fmt.Sprintf("Zeb %d", n), "", streaming(stream, 256<<10)))
	}
	sources := linkAll(t, s.testServer, providers...)
	lead := sources[0].channel
	for i, source := range sources {
		var change func(*media.Analysis)
		if i == 1 {
			// The second source's video is HEVC: the app's player may
			// not decode it.
			change = func(a *media.Analysis) {
				for j := range a.Streams {
					if a.Streams[j].Type == "video" {
						a.Streams[j].Codec = "hevc"
					}
				}
			}
		}
		seedVersionShape(t, s.testServer, sourceVersion(t, s.testServer, alice, lead, source.id).ID, change)
	}
	// A regression past the other codec would relay the endless HEVC
	// source: the read ends in time either way.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.url+"/iptv/"+link+"/channels/"+lead.String()+".ts", nil)
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	// The stream ends once the fourth source played to its end.
	if _, err := io.Copy(io.Discard, response.Body); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("the stream: %d %v", response.StatusCode, err)
	}
	var asked []int32
	for _, p := range providers {
		asked = append(asked, p.streams.Load())
	}
	if !slices.Equal(asked, []int32{1, 0, 1, 1, 1, 0}) {
		t.Errorf("the sources were asked %v times, want [1 0 1 1 1 0]: past the other codec, 3 switches", asked)
	}
}

// A linked channel FFmpeg converts goes on from its next source playing
// as its app does: past one without an audio track, never asked.
func TestAConvertedLinkedChannelPassesOverASourceWithoutItsAudio(t *testing.T) {
	t.Parallel()
	stream := tsStream(t)
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, _ := s.viewer(t, "alice", nil)
	token := s.signIn("alice", "tv")
	sources := linkAll(t, s.testServer, newLinkedProvider(t, "News", "Zeb 1", "", streaming(stream, 1<<20)),
		newLinkedProvider(t, "News", "Zeb 2", "", streaming(stream, 0)), newLinkedProvider(t, "News", "Zeb 3", "", streaming(stream, 0)))
	lead := sources[0].channel
	for i, source := range sources {
		var change func(*media.Analysis)
		if i == 1 {
			change = func(a *media.Analysis) {
				a.Streams = slices.DeleteFunc(a.Streams, func(s media.Stream) bool { return s.Type == "audio" })
			}
		}
		seedVersionShape(t, s.testServer, sourceVersion(t, s.testServer, alice, lead, source.id).ID, change)
	}
	source := livePlaybackInfo(t, s.testServer, token, lead.String(), "swiftfin-native")
	if source.TranscodingUrl == "" {
		t.Fatalf("the linked channel is not converted: %+v", source)
	}
	base := s.url + source.TranscodingUrl[:strings.Index(source.TranscodingUrl, "master.m3u8")]
	query := source.TranscodingUrl[strings.Index(source.TranscodingUrl, "?"):]
	var uris []string
	var breaks []int
	for deadline := time.Now().Add(time.Minute); len(breaks) == 0 || len(uris) <= breaks[0]; time.Sleep(500 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no discontinuity in the live playlist: %q", uris)
		}
		status, _, playlist := fetchText(t, base+"live.m3u8"+query)
		if status == http.StatusOK {
			if uris, breaks = segmentsOf(playlist); len(uris) > 0 {
				fetchSegment(t, base+uris[len(uris)-1])
			}
		}
	}
	if asked := sources[1].provider.streams.Load(); asked != 0 {
		t.Errorf("the source without audio was asked %d times", asked)
	}
	if sources[2].provider.streams.Load() == 0 {
		t.Error("the third source was not asked")
	}
	session := source.TranscodingUrl[strings.Index(source.TranscodingUrl, "PlaySessionId=")+len("PlaySessionId="):]
	session = session[:strings.Index(session, "&")]
	if status, _ := s.call(http.MethodDelete, "/Videos/ActiveEncodings?playSessionId="+session, app("tv", token), nil); status != http.StatusNoContent {
		t.Errorf("stopping: %d", status)
	}
}

// Two users converting a linked channel alike each go on from the sources
// their own channel rule shows: once the first source ends, the user whose
// rule hides the second is not switched onto it, while the other is.
func TestALinkedConversionGoesOnFromTheSourcesEachUsersRuleShows(t *testing.T) {
	t.Parallel()
	stream := tsStream(t)
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, _ := s.viewer(t, "alice", nil)
	member, _ := s.viewer(t, "member", nil)
	aliceToken := s.signIn("alice", "tv")
	memberToken := s.signIn("member", "tv")
	// The first source plays once, then fails: the member, with no other
	// source, has nothing to go on from.
	sources := linkAll(t, s.testServer, newLinkedProvider(t, "Alpha News", "Zeb Alpha", "", firstThen(streaming(stream, 3<<20), failing)),
		newLinkedProvider(t, "Hidden News", "Zeb Beta", "", streaming(stream, 0)))
	beta, lead := sources[1].provider, sources[0].channel
	s.limit(t, member, func(c *accounts.UserChanges) {
		c.LiveTvChannels = &accounts.ChannelRule{Mode: accounts.ChannelsExcept, Groups: []string{channelChoice(t, s.testServer, true, "Hidden News")}}
	})
	for _, source := range sources {
		seedLiveTSAnalysis(t, s.testServer, sourceVersion(t, s.testServer, alice, lead, source.id).ID)
	}
	aliceSource := livePlaybackInfo(t, s.testServer, aliceToken, lead.String(), "swiftfin-native")
	memberSource := livePlaybackInfo(t, s.testServer, memberToken, lead.String(), "swiftfin-native")
	if aliceSource.TranscodingUrl == "" || memberSource.TranscodingUrl == "" {
		t.Fatalf("not converted: %+v %+v", aliceSource, memberSource)
	}
	urls := func(source MediaSourceInfo) (string, string) {
		return s.url + source.TranscodingUrl[:strings.Index(source.TranscodingUrl, "master.m3u8")], source.TranscodingUrl[strings.Index(source.TranscodingUrl, "?"):]
	}
	aliceBase, aliceQuery := urls(aliceSource)
	memberBase, memberQuery := urls(memberSource)
	// play reads a user's live playlist and its last segment, as a player
	// does, and returns its segments.
	play := func(base, query string) (uris []string, breaks []int) {
		if status, _, playlist := fetchText(t, base+"live.m3u8"+query); status == http.StatusOK {
			if uris, breaks = segmentsOf(playlist); len(uris) > 0 {
				fetchSegment(t, base+uris[len(uris)-1])
			}
		}
		return uris, breaks
	}
	var memberURIs []string
	var memberBreaks []int
	memberPlayed := false
	var switched time.Time
	// Once alice went on from the second source, the member's play is
	// watched for 10 seconds more.
	for deadline := time.Now().Add(90 * time.Second); switched.IsZero() || time.Since(switched) < 10*time.Second; time.Sleep(500 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("alice's play did not go on from the second source")
		}
		uris, breaks := play(memberBase, memberQuery)
		if len(uris) > 0 {
			memberURIs, memberBreaks, memberPlayed = uris, breaks, true
		}
		play(aliceBase, aliceQuery)
		if switched.IsZero() && beta.streams.Load() > 0 {
			switched = time.Now()
		}
	}
	if !memberPlayed {
		t.Fatal("the member's play never started")
	}
	if len(memberBreaks) > 0 && len(memberURIs) > memberBreaks[len(memberBreaks)-1] {
		t.Errorf("the member's play went on from the source their rule hides: %d segments, discontinuities at %v", len(memberURIs), memberBreaks)
	}
	for _, play := range []struct {
		source MediaSourceInfo
		token  string
	}{{aliceSource, aliceToken}, {memberSource, memberToken}} {
		session := play.source.TranscodingUrl[strings.Index(play.source.TranscodingUrl, "PlaySessionId=")+len("PlaySessionId="):]
		session = session[:strings.Index(session, "&")]
		if status, _ := s.call(http.MethodDelete, "/Videos/ActiveEncodings?playSessionId="+session, app("tv", play.token), nil); status != http.StatusNoContent {
			t.Errorf("stopping: %d", status)
		}
	}
}

// A converted start of a linked channel whose first source is dead, its
// shape kept from an earlier play, goes on from the next source: the
// app's first playlist answers.
func TestAConvertedStartOfADeadSourceGoesOnFromTheNextSource(t *testing.T) {
	t.Parallel()
	stream := tsStream(t)
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, _ := s.viewer(t, "alice", nil)
	token := s.signIn("alice", "tv")
	sources := linkAll(t, s.testServer, newLinkedProvider(t, "Alpha News", "Zeb Alpha", "", failing),
		newLinkedProvider(t, "Beta News", "Zeb Beta", "", streaming(stream, 0)))
	lead := sources[0].channel
	first, next := sourceVersion(t, s.testServer, alice, lead, sources[0].id), sourceVersion(t, s.testServer, alice, lead, sources[1].id)
	seedKeptShape(t, s.testServer, first.ID)
	seedKeptShape(t, s.testServer, next.ID)
	source := livePlaybackInfo(t, s.testServer, token, lead.String(), "swiftfin-native")
	if source.TranscodingUrl == "" || source.ETag != first.ID.String() {
		t.Fatalf("PlaybackInfo did not convert the first source: %+v", source)
	}
	base := s.url + source.TranscodingUrl[:strings.Index(source.TranscodingUrl, "master.m3u8")]
	query := source.TranscodingUrl[strings.Index(source.TranscodingUrl, "?"):]
	if status, _, body := fetchText(t, base+"live.m3u8"+query); status != http.StatusOK {
		t.Errorf("the app's first playlist answered %d %.120q: the start did not go on from the next source", status, body)
	}
	if asked := sources[1].provider.streams.Load(); asked != 1 {
		t.Errorf("the next source was asked %d times, want once", asked)
	}
	session := source.TranscodingUrl[strings.Index(source.TranscodingUrl, "PlaySessionId=")+len("PlaySessionId="):]
	session = session[:strings.Index(session, "&")]
	if status, _ := s.call(http.MethodDelete, "/Videos/ActiveEncodings?playSessionId="+session, app("tv", token), nil); status != http.StatusNoContent {
		t.Errorf("stopping: %d", status)
	}
}

// PlaybackInfo answering a held-back source from its kept analysis, never
// reaching it, keeps it held back: a source that fails again is held back
// longer.
func TestPlaybackInfoKeepsAnUnreachedSourceHeldBack(t *testing.T) {
	t.Parallel()
	stream := tsStream(t)
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, link := s.viewer(t, "alice", nil)
	token := s.signIn("alice", "tv")
	alpha := newLinkedProvider(t, "Alpha News", "Zeb Alpha", "", failing)
	sources := linkAll(t, s.testServer, alpha, newLinkedProvider(t, "Beta News", "Zeb Beta", "", streaming(stream, 256<<10)))
	lead := sources[0].channel
	first, next := sourceVersion(t, s.testServer, alice, lead, sources[0].id), sourceVersion(t, s.testServer, alice, lead, sources[1].id)
	seedLiveTSAnalysis(t, s.testServer, first.ID)
	seedLiveTSAnalysis(t, s.testServer, next.ID)
	// An IPTV app's play: alpha fails, beta plays to its end: both are
	// held back.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.url+"/iptv/"+link+"/channels/"+lead.String()+".ts", nil)
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	response.Body.Close()
	_, alphaHeld := s.handler.Playback.HeldBack(first.Origin.ID)
	_, betaHeld := s.handler.Playback.HeldBack(next.Origin.ID)
	if !alphaHeld || !betaHeld {
		t.Fatalf("held back after the app's play: alpha %v, beta %v", alphaHeld, betaHeld)
	}
	asked := alpha.streams.Load()
	answer := s.playbackInfo(t, "tv", token, lead.String(), map[string]any{"IsPlayback": true})
	if len(answer.MediaSources) == 0 || answer.MediaSources[0].ETag != first.ID.String() || alpha.streams.Load() != asked {
		t.Fatalf("PlaybackInfo did not answer alpha without reaching it: %+v, alpha asked %d times", answer.MediaSources, alpha.streams.Load()-asked)
	}
	if _, held := s.handler.Playback.HeldBack(first.Origin.ID); !held {
		t.Error("PlaybackInfo released alpha, held back, from its kept analysis without reaching it")
	}
}

// A linked channel a Jellyfin app plays as it is, relayed, goes on from
// its next source in the same answer when its first source does not
// answer at all: the first is held back.
func TestARelayedLinkedChannelWhoseFirstSourceFailsGoesOnAtOnce(t *testing.T) {
	t.Parallel()
	stream := tsStream(t)
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, _ := s.viewer(t, "alice", nil)
	token := s.signIn("alice", "tv")
	alpha, beta := newLinkedProvider(t, "Alpha News", "Zeb Alpha", "", failing), newLinkedProvider(t, "Beta News", "Zeb Beta", "", streaming(stream, 0))
	sources := linkAll(t, s.testServer, alpha, beta)
	lead := sources[0].channel
	// The first source has a connection limit: its stream is relayed from
	// its feed.
	if _, err := s.pool.Exec(t.Context(), "UPDATE iptv_sources SET max_connections = 2 WHERE addon_id = $1", sources[0].id); err != nil {
		t.Fatal(err)
	}
	first, next := sourceVersion(t, s.testServer, alice, lead, sources[0].id), sourceVersion(t, s.testServer, alice, lead, sources[1].id)
	seedLiveTSAnalysis(t, s.testServer, first.ID)
	seedLiveTSAnalysis(t, s.testServer, next.ID)
	if answer := s.playbackInfo(t, "tv", token, lead.String(), map[string]any{"IsPlayback": true}); len(answer.MediaSources) == 0 ||
		answer.MediaSources[0].ETag != first.ID.String() {
		t.Fatalf("PlaybackInfo did not answer the first source: %+v", answer.MediaSources)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.url+"/Videos/"+lead.String()+"/stream?static=true&mediaSourceId="+lead.String(), nil)
	request.Header.Set("Authorization", app("tv", token))
	response, err := testClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if read, err := io.CopyN(io.Discard, response.Body, 256<<10); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("read %d bytes: %d %v", read, response.StatusCode, err)
	}
	if alpha.streams.Load() == 0 || beta.streams.Load() != 1 {
		t.Errorf("the first source was asked %d times, the next %d times", alpha.streams.Load(), beta.streams.Load())
	}
	if _, held := s.handler.Playback.HeldBack(first.Origin.ID); !held {
		t.Error("the first source, which did not answer, is not held back")
	}
}

// An IPTV app's start whose first source is an HLS playlist that sends
// nothing plays from the next source, and holds the first back.
func TestAnIPTVAppStartHoldsBackAnHLSSourceThatSendsNothing(t *testing.T) {
	t.Parallel()
	stream := tsStream(t)
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, link := s.viewer(t, "alice", nil)
	sources := linkAll(t, s.testServer, newLinkedProvider(t, "Alpha News", "Zeb Alpha", "", failing),
		newLinkedProvider(t, "Beta News", "Zeb Beta", "", streaming(stream, 0)))
	lead := sources[0].channel
	first, next := sourceVersion(t, s.testServer, alice, lead, sources[0].id), sourceVersion(t, s.testServer, alice, lead, sources[1].id)
	// The first source was an HLS playlist: the app's stream copies it.
	seedVersionShape(t, s.testServer, first.ID, func(a *media.Analysis) { a.Format = "hls" })
	seedLiveTSAnalysis(t, s.testServer, next.ID)
	response := openAppChannel(t, s, link, lead, 256<<10)
	defer response.Body.Close()
	if _, held := s.handler.Playback.HeldBack(first.Origin.ID); !held {
		t.Error("the HLS source that sent nothing is not held back")
	}
}
