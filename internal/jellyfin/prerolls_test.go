package jellyfin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/prerolls"
)

// prerollSetup is a server with the ratings addon's titles, a clip of five
// seconds that FFmpeg made, and a rule playing it before dramas, with a
// member and an administrator signed in.
type prerollSetup struct {
	testServer
	ffmpeg                  string
	store                   *prerolls.Store
	clip                    prerolls.Clip
	member, admin           accounts.User
	memberToken, adminToken string
	ids                     map[string]string
}

func newPrerollSetup(t *testing.T) prerollSetup {
	t.Helper()
	ffmpeg := os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	ffprobe := filepath.Join(filepath.Dir(ffmpeg), "ffprobe")
	prober := media.Prober{Path: ffprobe, Timeout: time.Minute}
	var store *prerolls.Store
	s := newProbingServer(t, 10, ffprobe, func(o *Options, pool *pgxpool.Pool) {
		store = prerolls.New(prerolls.Config{DB: pool, Folder: filepath.Join(t.TempDir(), "prerolls"), Settings: o.Accounts.Settings,
			Probe: func(ctx context.Context, path string) (time.Duration, error) {
				analysis, err := prober.ProbeInput(ctx, media.Input{Path: path})
				return analysis.Duration, err
			}})
		o.Prerolls = store
		o.Library.UsePrerolls(store, o.Playback.FileVersion)
	}, loggedPlays)
	p := prerollSetup{testServer: s, ffmpeg: ffmpeg, store: store, ids: map[string]string{}}
	p.admin = s.user("admin", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	p.member = s.user("member", nil)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), ratingsAddon(t), false); err != nil {
		t.Fatal(err)
	}
	p.adminToken, p.memberToken = s.signIn("admin", "tv"), s.signIn("member", "tablet")
	var views QueryResult
	s.get(t, "/UserViews", p.adminToken, &views)
	for _, view := range views.Items {
		p.ids[view.Name] = view.Id
		var page QueryResult
		s.get(t, "/Items?ParentId="+view.Id, p.adminToken, &page)
		for _, item := range page.Items {
			p.ids[item.Name] = item.Id
		}
	}
	var episodes QueryResult
	s.get(t, "/Shows/"+p.ids["Show"]+"/Episodes", p.adminToken, &episodes)
	if p.ids["Allowed"] == "" || len(episodes.Items) != 1 {
		t.Fatalf("titles: %v, episodes %+v", p.ids, episodes.Items)
	}
	p.ids["Pilot"] = episodes.Items[0].Id

	path := filepath.Join(t.TempDir(), "logo.mp4")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25:duration=5",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=5", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-shortest", path).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, out)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if p.clip, err = store.AddClip(t.Context(), "Studio logo", "logo.mp4", file); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateRule(t.Context(), prerolls.Rule{Name: "Dramas", Enabled: true, Before: prerolls.BeforeMovies, Genres: []string{"drama"},
		Clips: []accounts.ID{p.clip.ID}, PerPlay: 1, Shuffle: true}); err != nil {
		t.Fatal(err)
	}
	return p
}

// clipID is the clip's identifier as Jellyfin writes it.
func (p prerollSetup) clipID() string { return strings.ReplaceAll(p.clip.ID.String(), "-", "") }

// intros asks the intros of a title, and answers them as sent.
func (p prerollSetup) intros(t *testing.T, token, title string) (QueryResult, map[string]any) {
	t.Helper()
	status, body := p.call(http.MethodGet, "/Items/"+p.ids[title]+"/Intros", app("tv", token), nil)
	var result QueryResult
	var raw map[string]any
	if status != http.StatusOK || json.Unmarshal(body, &result) != nil || json.Unmarshal(body, &raw) != nil {
		t.Fatalf("intros of %s: %d %s", title, status, body)
	}
	return result, raw
}

// The intros of a drama are the clip, as Jellyfin gives its intro
// providers' videos: a Video item with all its fields, its media source
// and tracks included, which plays through PlaybackInfo and its streams;
// other titles get none.
func TestPrerollsAreIntros(t *testing.T) {
	t.Parallel()
	p := newPrerollSetup(t)

	result, raw := p.intros(t, p.memberToken, "Allowed")
	if len(result.Items) != 1 || result.TotalRecordCount != 1 {
		t.Fatalf("intros of a drama: %+v", result)
	}
	intro := result.Items[0]
	// Its tracks are known once a PlaybackInfo analyzed its file, as apps
	// play intros: until then, its media source describes the file alone.
	if intro.Id != p.clipID() || intro.Name != "Studio logo" || intro.Type != "Video" || intro.MediaType != "Video" || intro.IsFolder ||
		intro.RunTimeTicks == nil || (time.Duration(*intro.RunTimeTicks*100)-5*time.Second).Abs() > 200*time.Millisecond ||
		intro.MediaSources == nil || len(*intro.MediaSources) != 1 || (*intro.MediaSources)[0].Container == "" {
		t.Errorf("intro: %+v", intro)
	}
	for key := range map[string]bool{"Items": true, "TotalRecordCount": true, "StartIndex": true} {
		if _, ok := raw[key]; !ok {
			t.Errorf("the intros' answer lacks %s: %v", key, raw)
		}
	}
	// Through the user's path too, and the series' episode, an unrated
	// movie and the root folder get none.
	status, body := p.call(http.MethodGet, "/Users/"+p.member.ID.String()+"/Items/"+p.ids["Allowed"]+"/Intros", app("tv", p.memberToken), nil)
	if status != http.StatusOK || !strings.Contains(string(body), p.clipID()) {
		t.Errorf("intros through the user's path: %d %s", status, body)
	}
	for _, title := range []string{"Pilot", "Unrated", "Top"} {
		if result, _ := p.intros(t, p.memberToken, title); len(result.Items) != 0 || result.TotalRecordCount != 0 {
			t.Errorf("intros of %s: %+v", title, result)
		}
	}
	if status, _ := p.call(http.MethodGet, "/Items/00000000000000000000000000000001/Intros", app("tv", p.memberToken), nil); status != http.StatusNotFound {
		t.Errorf("intros of no item: %d", status)
	}
	// A title the user does not see has no intros either.
	p.user("kid", func(c *accounts.UserChanges) { c.BlockedGenres = &[]string{"crime"} })
	kidToken := p.signIn("kid", "phone")
	if result, _ := p.intros(t, p.memberToken, "Restricted"); len(result.Items) != 1 {
		t.Errorf("member's intros of Restricted: %+v", result)
	}
	if status, _ := p.call(http.MethodGet, "/Items/"+p.ids["Restricted"]+"/Intros", app("phone", kidToken), nil); status != http.StatusNotFound {
		t.Errorf("kid's intros of Restricted: %d", status)
	}

	// The clip plays: PlaybackInfo gives its file, which FFmpeg reads as it
	// is and converted.
	answer := p.playbackInfo(t, "tv", p.memberToken, p.clipID(), nil)
	if len(answer.MediaSources) != 1 || answer.MediaSources[0].Size == nil || *answer.MediaSources[0].Size != p.clip.Size {
		t.Fatalf("PlaybackInfo of the clip: %+v", answer)
	}
	source := answer.MediaSources[0]
	direct := p.url + "/Videos/" + p.clipID() + "/stream?" + url.Values{"static": {"true"}, "mediaSourceId": {source.Id},
		"api_key": {p.memberToken}}.Encode()
	p.plays(t, direct)
	converted := p.ask(t, p.memberToken, p.clipID(), recordedProfile(t, "jellyfin-web-chrome"),
		map[string]any{"EnableDirectPlay": false, "EnableDirectStream": false, "AllowVideoStreamCopy": false})
	if len(converted.MediaSources) != 1 || converted.MediaSources[0].TranscodingUrl == "" {
		t.Fatalf("PlaybackInfo converting the clip: %+v", converted)
	}
	p.plays(t, p.url+converted.MediaSources[0].TranscodingUrl)

	// Analyzed, it has every field of a video Jellyfin describes.
	fixture, err := os.ReadFile(filepath.Join(jellyfinFixtures, "movie.json"))
	if err != nil {
		t.Fatal(err)
	}
	var movie any
	if err := json.Unmarshal(fixture, &movie); err != nil {
		t.Fatal(err)
	}
	result, raw = p.intros(t, p.memberToken, "Allowed")
	if len(result.Items) != 1 || result.Items[0].MediaSources == nil || len((*result.Items[0].MediaSources)[0].MediaStreams) != 2 {
		t.Fatalf("intros once analyzed: %+v", result)
	}
	for _, difference := range compareShapes("intro", movie, raw["Items"].([]any)[0], introShapes) {
		t.Error(difference)
	}
}

// introShapes are what an intro differs by from a movie Jellyfin
// describes: a clip has no metadata, no images and no people.
var introShapes = shapeRules{
	dynamic: []string{"ImageTags", "ImageBlurHashes", "ProviderIds"},
	absent: map[string][]string{
		// What a file without metadata has none of, which Jellyfin leaves
		// out as well.
		"CommunityRating": {"*"}, "OfficialRating": {"*"}, "OriginalLanguage": {"*"}, "OriginalTitle": {"*"}, "Overview": {"*"},
		"PremiereDate": {"*"}, "ProductionLocations": {"*"}, "ProductionYear": {"*"}, "PrimaryImageAspectRatio": {"*"},
		// A clip is in no folder.
		"ParentId": {"*"},
		// FFmpeg's encoder wrote no reference frames count.
		"RefFrames": {"*"},
	},
	returned: map[string][]string{
		// Jellyfin gives a sort name set, and the tag and language of a
		// track it reads: the clip's are.
		"ForcedSortName": {"*"}, "CodecTag": {"*"}, "Language": {"*"},
	},
}

// plays has FFmpeg read three seconds of what address streams.
func (p prerollSetup) plays(t *testing.T, address string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, p.ffmpeg, "-v", "error", "-t", "3", "-i", address, "-f", "null", "-").CombinedOutput(); err != nil {
		t.Errorf("FFmpeg reading %s: %v: %s", address, err, out)
	}
}

// A clip's playback reports keep no user data, history, statistics nor
// activity log entry, and the clip is in no library, search, latest
// additions, Continue Watching nor Next Up. Any signed-in user opens it by
// its identifier, which only its intros and the admin API tell.
func TestPrerollsLeaveNoTrace(t *testing.T) {
	t.Parallel()
	p := newPrerollSetup(t)
	if result, _ := p.intros(t, p.memberToken, "Allowed"); len(result.Items) != 1 {
		t.Fatalf("intros: %+v", result)
	}
	answer := p.playbackInfo(t, "tablet", p.memberToken, p.clipID(), nil)
	report := func(path string, ticks int64) {
		t.Helper()
		body := map[string]any{"ItemId": p.clipID(), "MediaSourceId": answer.MediaSources[0].Id, "PlaySessionId": answer.PlaySessionId,
			"PositionTicks": ticks, "PlayMethod": "DirectPlay", "CanSeek": true}
		if status, data := p.call(http.MethodPost, path, app("tablet", p.memberToken), body); status != http.StatusNoContent {
			t.Fatalf("%s: %d %s", path, status, data)
		}
	}
	report("/Sessions/Playing", 0)
	report("/Sessions/Playing/Progress", 20_000_000)
	report("/Sessions/Playing/Stopped", 25_000_000)
	// And once to its end.
	report("/Sessions/Playing", 0)
	report("/Sessions/Playing/Stopped", 50_000_000)
	// And once more, stopped as failed.
	report("/Sessions/Playing", 0)
	if status, data := p.call(http.MethodPost, "/Sessions/Playing/Stopped", app("tablet", p.memberToken), map[string]any{"ItemId": p.clipID(),
		"MediaSourceId": answer.MediaSources[0].Id, "PlaySessionId": answer.PlaySessionId, "Failed": true}); status != http.StatusNoContent {
		t.Fatalf("failed stop: %d %s", status, data)
	}

	var userData, history, logged int
	if err := p.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM user_data WHERE item_id = $1),
		(SELECT count(*) FROM playback_history WHERE item_id = $1), (SELECT count(*) FROM activity_log WHERE type IN ('VideoPlayback', 'VideoPlaybackStopped'))`,
		p.clip.ID).Scan(&userData, &history, &logged); err != nil {
		t.Fatal(err)
	}
	if userData != 0 || history != 0 || logged != 0 {
		t.Errorf("after the clip's play: %d user data, %d plays in the history, %d activity log entries", userData, history, logged)
	}
	var data map[string]any
	if status := p.get(t, "/UserItems/"+p.clipID()+"/UserData", p.memberToken, &data); status != http.StatusOK || data["Played"] != false ||
		data["PlaybackPositionTicks"] != 0.0 || data["PlayCount"] != 0.0 {
		t.Errorf("the clip's user data: %d %v", status, data)
	}

	for _, token := range []string{p.memberToken, p.adminToken} {
		for _, path := range []string{
			"/Items?recursive=true",
			"/Items?recursive=true&includeItemTypes=Video",
			"/Items?recursive=true&searchTerm=Studio",
			"/Search/Hints?searchTerm=Studio",
			"/Items/Latest",
			"/UserItems/Resume",
			"/Shows/NextUp",
		} {
			status, body := p.call(http.MethodGet, path, app("tv", token), nil)
			if status != http.StatusOK || strings.Contains(string(body), p.clipID()) || strings.Contains(string(body), "Studio logo") {
				t.Errorf("%s lists the clip: %d %s", path, status, body)
			}
		}
		for _, view := range []string{"Top", "Shows"} {
			if status, body := p.call(http.MethodGet, "/Items?ParentId="+p.ids[view], app("tv", token), nil); status != http.StatusOK ||
				strings.Contains(string(body), p.clipID()) {
				t.Errorf("library %s lists the clip: %d %s", view, status, body)
			}
		}
	}

	// A user no rule reaches opens it by its identifier as well.
	p.user("guest", nil)
	guest := p.signIn("guest", "phone")
	var item BaseItemDto
	if status := p.get(t, "/Items/"+p.clipID(), guest, &item); status != http.StatusOK || item.Type != "Video" {
		t.Errorf("the clip for another user: %d %+v", status, item)
	}
	if !slices.ContainsFunc(p.playbackInfo(t, "phone", guest, p.clipID(), nil).MediaSources, func(s MediaSourceInfo) bool { return s.Id != "" }) {
		t.Error("the clip does not play for another user")
	}
}
