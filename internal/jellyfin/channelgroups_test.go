package jellyfin

import (
	"context"
	"encoding/xml"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/recordings"
)

// lineupChannel finds a channel of a source's line-up by its name.
func lineupChannel(t *testing.T, s playlistServer, name string) iptv.Channel {
	t.Helper()
	_, channels, err := s.iptv.ListChannels(t.Context(), addons.Shared(), s.source, iptv.ChannelFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range channels {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no channel %q", name)
	return iptv.Channel{}
}

// Apps list a channel group as a category: its channels first, numbered
// from its first number, the group as their genre and the playlist's
// group-title; a user's channel rule still hides them, by their category.
func TestChannelGroupsListInApps(t *testing.T) {
	t.Parallel()
	s := newPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, link := s.viewer(t, "alice", nil)
	token := s.signIn("alice", "tv")
	if _, err := s.iptv.CreateChannelGroup(t.Context(), iptv.GroupDraft{Name: "Little Ones", FirstNumber: new(50), Rules: []iptv.Rule{
		{Field: iptv.FieldGroup, Match: iptv.MatchEquals, Value: "kids", IgnoreCase: true}}}); err != nil {
		t.Fatal(err)
	}
	var channels QueryResult
	s.get(t, "/LiveTv/Channels", token, &channels)
	if len(channels.Items) != 2 || channels.Items[0].Name != "Orbe Junior" || channels.Items[0].Number != "50" ||
		channels.Items[1].Name != `Zeb "One"` || channels.Items[1].Number != "5" {
		t.Fatalf("channels: %+v", channels.Items)
	}
	items, err := s.library.Channels(t.Context(), alice)
	if err != nil || len(items) != 2 || !slices.Equal(items[0].Genres, []string{"Little Ones"}) || !slices.Equal(items[1].Genres, []string{"News"}) {
		t.Errorf("genres: %+v %v", items, err)
	}
	_, body := getIPTV(t, s.url+"/iptv/"+link+"/playlist.m3u", nil)
	_, entries := parseM3U(t, string(body))
	if len(entries) != 2 || entries[0].name != "Orbe Junior" || entries[0].attributes["group-title"] != "Little Ones" ||
		entries[0].attributes["tvg-chno"] != "50" || entries[1].attributes["group-title"] != "News" {
		t.Errorf("playlist: %s", body)
	}

	// A user's channel rule hides the category, grouped or not.
	member := s.user("member", func(c *accounts.UserChanges) { c.UseSharedAddons = new(true) })
	memberToken := s.signIn("member", "tv")
	kids := channelChoice(t, s.testServer, true, "Kids")
	s.limit(t, member, func(c *accounts.UserChanges) {
		c.LiveTvChannels = &accounts.ChannelRule{Mode: accounts.ChannelsExcept, Groups: []string{kids}}
	})
	s.get(t, "/LiveTv/Channels", memberToken, &channels)
	if len(channels.Items) != 1 || channels.Items[0].Name != `Zeb "One"` || channels.Items[0].Number != "5" {
		t.Errorf("the member's channels: %+v", channels.Items)
	}

	// The channels of no group left out: Zeb "One" leaves the lists and
	// is not found by its identifier, but an administrator still picks it
	// in a user's channel rule, as it still records.
	zeb := channels.Items[0].Id
	if err := s.iptv.SetUngroupedChannels(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	s.get(t, "/LiveTv/Channels", token, &channels)
	if len(channels.Items) != 1 || channels.Items[0].Name != "Orbe Junior" {
		t.Errorf("the channels of a group alone: %+v", channels.Items)
	}
	for _, path := range []string{"/LiveTv/Channels/" + zeb, "/Items/" + zeb} {
		if status, body := s.call(http.MethodGet, path, app("tv", token), nil); status != http.StatusNotFound {
			t.Errorf("%s of a channel of no group: %d %s", path, status, body)
		}
	}
	channelChoice(t, s.testServer, true, "News")
	channelChoice(t, s.testServer, false, `Zeb "One"`)
}

// recordingPlaylistServer is newPlaylistServer recording into a folder of
// its own.
func recordingPlaylistServer(t *testing.T, provider *playlistProvider) (playlistServer, *recordings.Service) {
	t.Helper()
	dir := t.TempDir()
	var service *recordings.Service
	s := newPlaylistServer(t, provider, func(o *Options, pool *pgxpool.Pool) {
		service = recordings.New(recordings.Config{DB: pool, Folder: func() string { return dir }, Guide: o.Library, Recorder: o.Playback,
			Users: o.Accounts, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), RetryDelay: time.Second})
		o.Recordings = service
	})
	return s, service
}

// A channel whose Show in apps is off leaves the channel lists, the
// guide, what airs now, searches, the channel by its identifier, the
// playlists and guides of IPTV apps, and DLNA's list, but the recordings
// still find it and its programmes, and its timers, series timers and
// recordings stay listed and can be cancelled.
func TestChannelsHiddenFromAppsStillRecord(t *testing.T) {
	t.Parallel()
	s, _ := recordingPlaylistServer(t, newPlaylistProvider(t, nil))
	alice, link := s.viewer(t, "alice", func(c *accounts.UserChanges) { c.LiveTvManagement = new(true) })
	token := s.signIn("alice", "tv")
	s.viewer(t, "bob", nil)
	bob := s.signIn("bob", "tv")
	var channels QueryResult
	s.get(t, "/LiveTv/Channels", token, &channels)
	if len(channels.Items) != 2 {
		t.Fatalf("channels: %+v", channels.Items)
	}
	zeb := channels.Items[0]
	tonight, ok := guidePrograms(t, s.testServer, token)["Zeb Tonight"]
	if !ok {
		t.Fatal("the guide has no programme")
	}
	searches := []string{"/LiveTv/Programs?channelIds=" + zeb.Id, "/LiveTv/Programs/Recommended?IsAiring=true",
		"/Items?recursive=true&searchTerm=zeb&includeItemTypes=TvChannel,LiveTvProgram"}
	for _, path := range searches {
		var found QueryResult
		if s.get(t, path, token, &found); len(found.Items) == 0 {
			t.Fatalf("%s lists nothing while the channel shows", path)
		}
	}
	var hints struct{ SearchHints []BaseItemDto }
	if s.get(t, "/Search/Hints?searchTerm=zeb", token, &hints); len(hints.SearchHints) == 0 {
		t.Fatal("no search hint while the channel shows")
	}
	// Alice's recording of the channel, her timer and her series timer.
	if _, err := s.pool.Exec(t.Context(), `INSERT INTO live_recordings (user_id, channel_id, name, start_at, end_at, started_at, ended_at, status)
		VALUES ($1, $2, 'Zeb Yesterday', now() - interval '1 day', now() - interval '23 hours', now() - interval '1 day',
		now() - interval '23 hours', 'Completed')`, alice.ID, zeb.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(t.Context(), `INSERT INTO live_timers (user_id, channel_id, name, start_at, end_at)
		VALUES ($1, $2, 'Zeb Later', now() + interval '2 days', now() + interval '49 hours')`, alice.ID, zeb.Id); err != nil {
		t.Fatal(err)
	}
	if status, body := s.call(http.MethodPost, "/LiveTv/SeriesTimers", app("tv", token), timerDefaults(t, s.testServer, token, tonight.Id)); status != http.StatusNoContent {
		t.Fatalf("a series timer made: %d %s", status, body)
	}
	var timers, seriesTimers, recorded QueryResult
	listed := func(token string) (int, int, int) {
		t.Helper()
		timers, seriesTimers, recorded = QueryResult{}, QueryResult{}, QueryResult{}
		s.get(t, "/LiveTv/Timers", token, &timers)
		s.get(t, "/LiveTv/SeriesTimers", token, &seriesTimers)
		s.get(t, "/LiveTv/Recordings", token, &recorded)
		return len(timers.Items), len(seriesTimers.Items), len(recorded.Items)
	}
	aliceTimers, _, _ := listed(token)
	if _, st, r := listed(token); aliceTimers == 0 || st != 1 || r != 1 {
		t.Fatalf("before, %d timers, %d series timers and %d recordings", aliceTimers, st, r)
	}
	if _, _, r := listed(bob); r != 1 {
		t.Fatalf("before, another user lists %d recordings", r)
	}
	if _, err := s.iptv.UpdateChannel(t.Context(), addons.Shared(), s.source, lineupChannel(t, s, `Zeb "One"`).ID,
		iptv.ChannelChanges{ShowInApps: new(false)}); err != nil {
		t.Fatal(err)
	}

	s.get(t, "/LiveTv/Channels", token, &channels)
	if len(channels.Items) != 1 || channels.Items[0].Name != "Orbe Junior" || channels.Items[0].Number != "2" {
		t.Errorf("channels: %+v", channels.Items)
	}
	if _, ok := guidePrograms(t, s.testServer, token)["Zeb Tonight"]; ok {
		t.Error("the guide shows a hidden channel's programme")
	}
	for _, path := range searches {
		var found QueryResult
		if status := s.get(t, path, token, &found); status != http.StatusOK || len(found.Items) != 0 {
			t.Errorf("%s lists a hidden channel: %d %+v", path, status, found.Items)
		}
	}
	hints.SearchHints = nil
	if status := s.get(t, "/Search/Hints?searchTerm=zeb", token, &hints); status != http.StatusOK || len(hints.SearchHints) != 0 {
		t.Errorf("search hints: %d %+v", status, hints.SearchHints)
	}
	for _, path := range []string{"/LiveTv/Channels/" + zeb.Id, "/Items/" + zeb.Id, "/LiveTv/Programs/" + tonight.Id} {
		if status, body := s.call(http.MethodGet, path, app("tv", token), nil); status != http.StatusNotFound {
			t.Errorf("%s of a hidden channel: %d %s", path, status, body)
		}
	}
	if items, err := s.library.Channels(t.Context(), alice); err != nil || len(items) != 1 {
		t.Errorf("the channels DLNA lists: %+v %v", items, err)
	}
	_, body := getIPTV(t, s.url+"/iptv/"+link+"/playlist.m3u", nil)
	if _, entries := parseM3U(t, string(body)); len(entries) != 1 || entries[0].name != "Orbe Junior" {
		t.Errorf("playlist: %s", body)
	}
	_, body = getIPTV(t, s.url+"/iptv/"+link+"/guide.xml", nil)
	var guide xmltvGuide
	if err := xml.Unmarshal(body, &guide); err != nil || len(guide.Channels) != 1 || len(guide.Programmes) != 0 || strings.Contains(string(body), "Zeb") {
		t.Errorf("guide: %v %s", err, body)
	}

	// The recordings find it, and its programmes.
	recording := library.ForRecordings(t.Context())
	id, err := accounts.ParseID(zeb.Id)
	if err != nil {
		t.Fatal(err)
	}
	if versions, err := s.library.Versions(recording, alice, id); err != nil || len(versions) != 1 {
		t.Errorf("a hidden channel's versions for a recording: %+v %v", versions, err)
	}
	if _, err := s.library.Versions(t.Context(), alice, id); err == nil {
		t.Error("a hidden channel plays in apps")
	}
	programs, err := s.library.Guide(recording, alice, library.GuideQuery{From: time.Time(*tonight.StartDate), To: time.Time(*tonight.EndDate)})
	if err != nil || !slices.ContainsFunc(programs, func(p library.Item) bool { return p.Name == "Zeb Tonight" }) {
		t.Errorf("a hidden channel's programmes for a recording: %+v %v", programs, err)
	}

	// Its timers, series timers and recordings stay listed: they still
	// record, and they can be cancelled.
	if tm, st, r := listed(token); tm != aliceTimers || st != 1 || r != 1 {
		t.Errorf("a hidden channel's %d timers, %d series timers and %d recordings", tm, st, r)
	}
	later := slices.IndexFunc(timers.Items, func(item BaseItemDto) bool { return item.Name == "Zeb Later" })
	if later < 0 {
		t.Fatalf("timers: %+v", timers.Items)
	}
	if status, body := s.call(http.MethodDelete, "/LiveTv/Timers/"+timers.Items[later].Id, app("tv", token), nil); status != http.StatusNoContent {
		t.Errorf("a timer of a hidden channel cancelled: %d %s", status, body)
	}
	if status, body := s.call(http.MethodDelete, "/LiveTv/SeriesTimers/"+seriesTimers.Items[0].Id, app("tv", token), nil); status != http.StatusNoContent {
		t.Errorf("a series timer of a hidden channel cancelled: %d %s", status, body)
	}
	if _, _, r := listed(bob); r != 1 {
		t.Errorf("another user lists %d recordings of a hidden channel", r)
	}
}

// The scheduler records a timer on a channel hidden from apps, and a
// series timer bound to it keeps making its timers; one on any channel
// takes the channels apps list, so makes none there.
func TestTheSchedulerRecordsChannelsHiddenFromApps(t *testing.T) {
	t.Parallel()
	provider := newPlaylistProvider(t, []byte("not a stream, but asked for"))
	s, service := recordingPlaylistServer(t, provider)
	alice, _ := s.viewer(t, "alice", func(c *accounts.UserChanges) { c.LiveTvManagement = new(true) })
	token := s.signIn("alice", "tv")
	tonight, ok := guidePrograms(t, s.testServer, token)["Zeb Tonight"]
	if !ok {
		t.Fatal("the guide has no programme")
	}
	defaults := timerDefaults(t, s.testServer, token, tonight.Id)
	defaults["RecordAnyTime"] = true
	if status, body := s.call(http.MethodPost, "/LiveTv/SeriesTimers", app("tv", token), defaults); status != http.StatusNoContent {
		t.Fatalf("a series timer made: %d %s", status, body)
	}
	carol, _ := s.viewer(t, "carol", func(c *accounts.UserChanges) { c.LiveTvManagement = new(true) })
	carolToken := s.signIn("carol", "tv")
	anyChannel := timerDefaults(t, s.testServer, carolToken, tonight.Id)
	anyChannel["RecordAnyTime"], anyChannel["RecordAnyChannel"] = true, true
	if status, body := s.call(http.MethodPost, "/LiveTv/SeriesTimers", app("tv", carolToken), anyChannel); status != http.StatusNoContent {
		t.Fatalf("a series timer on any channel made: %d %s", status, body)
	}
	zeb := lineupChannel(t, s, `Zeb "One"`)
	if _, err := s.iptv.UpdateChannel(t.Context(), addons.Shared(), s.source, zeb.ID, iptv.ChannelChanges{ShowInApps: new(false)}); err != nil {
		t.Fatal(err)
	}

	// The series timer finds its programme again on the hidden channel.
	if _, err := s.pool.Exec(t.Context(), "DELETE FROM live_timers"); err != nil {
		t.Fatal(err)
	}
	if err := service.RefreshSeriesTimers(t.Context()); err != nil {
		t.Fatal(err)
	}
	timers, err := service.Timers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(timers, func(timer recordings.Timer) bool { return timer.User == carol.ID }) {
		t.Errorf("a series timer on any channel made timers on a hidden channel: %+v", timers)
	}
	if !slices.ContainsFunc(timers, func(timer recordings.Timer) bool { return timer.Name == "Zeb Tonight" && timer.User == alice.ID }) {
		t.Fatalf("a series timer's timers on a hidden channel: %+v", timers)
	}

	// The timer due records: the provider is asked for the stream.
	if _, err := s.pool.Exec(t.Context(), "UPDATE live_timers SET start_at = now() - interval '1 minute' WHERE user_id = $1", alice.ID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { service.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for deadline := time.Now().Add(20 * time.Second); provider.streams.Load() == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("a timer on a hidden channel did not record")
		}
	}
}
