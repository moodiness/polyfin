package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/moodiness/polyfin/internal/activity"
	"github.com/moodiness/polyfin/internal/testfs"
	"io"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/recordings"
	"github.com/moodiness/polyfin/internal/stremio"
)

// recordingServer is a test server that records into dir, analyzing with
// ffprobe; an empty dir leaves recording off.
func recordingServer(t *testing.T, ffprobe, dir string) (testServer, *recordings.Service) {
	t.Helper()
	var service *recordings.Service
	s := newProbingServer(t, 10, ffprobe, func(o *Options, pool *pgxpool.Pool) {
		service = recordings.New(recordings.Config{DB: pool, Folder: func() string { return dir }, Guide: o.Library, Recorder: o.Playback, Users: o.Accounts,
			Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), RetryDelay: time.Second})
		o.Recordings = service
	})
	return s, service
}

// recordingMember installs addon and signs in a member allowed to record
// when manages is set.
func recordingMember(t *testing.T, s testServer, addonURL string, manages bool) (string, accounts.User) {
	t.Helper()
	user := s.user("member", func(c *accounts.UserChanges) { c.LiveTvManagement = &manages })
	if _, err := s.addons.Install(t.Context(), addons.Shared(), addonURL, false); err != nil {
		t.Fatal(err)
	}
	return s.signIn("member", "tv"), user
}

// timerKeys and seriesTimerKeys are the properties of Jellyfin's
// TimerInfoDto and SeriesTimerInfoDto (BaseTimerInfoDto included).
var (
	baseTimerKeys = []string{"Id", "Type", "ServerId", "ExternalId", "ChannelId", "ExternalChannelId", "ChannelName",
		"ChannelPrimaryImageTag", "ProgramId", "ExternalProgramId", "Name", "Overview", "StartDate", "EndDate", "ServiceName",
		"Priority", "PrePaddingSeconds", "PostPaddingSeconds", "IsPrePaddingRequired", "ParentBackdropItemId",
		"ParentBackdropImageTags", "IsPostPaddingRequired", "KeepUntil"}
	timerKeys       = append(slices.Clone(baseTimerKeys), "Status", "SeriesTimerId", "ExternalSeriesTimerId", "RunTimeTicks", "ProgramInfo")
	seriesTimerKeys = append(slices.Clone(baseTimerKeys), "RecordAnyTime", "SkipEpisodesInLibrary", "RecordAnyChannel", "KeepUpTo",
		"RecordNewOnly", "Days", "DayPattern", "ImageTags", "ParentThumbItemId", "ParentThumbImageTag", "ParentPrimaryImageItemId",
		"ParentPrimaryImageTag")
)

// checkKeys reports the properties of object that Jellyfin's DTO does not
// have, and those of required it lacks.
func checkKeys(t *testing.T, what string, object map[string]any, known []string, required ...string) {
	t.Helper()
	for key := range maps.Keys(object) {
		if !slices.Contains(known, key) {
			t.Errorf("%s has %s, which Jellyfin's does not", what, key)
		}
	}
	for _, key := range required {
		if _, ok := object[key]; !ok {
			t.Errorf("%s lacks %s", what, key)
		}
	}
}

func guidePrograms(t *testing.T, s testServer, token string) map[string]BaseItemDto {
	t.Helper()
	var programs QueryResult
	if status := s.get(t, "/LiveTv/Programs", token, &programs); status != http.StatusOK {
		t.Fatalf("programmes: %d", status)
	}
	byName := map[string]BaseItemDto{}
	for _, p := range programs.Items {
		byName[p.Name] = p
	}
	return byName
}

func timerDefaults(t *testing.T, s testServer, token, program string) map[string]any {
	t.Helper()
	status, body := s.call(http.MethodGet, "/LiveTv/Timers/Defaults?programId="+program, app("tv", token), nil)
	var defaults map[string]any
	if status != http.StatusOK || json.Unmarshal(body, &defaults) != nil {
		t.Fatalf("timer defaults: %d %s", status, body)
	}
	return defaults
}

// Without a recordings folder, Polyfin answers as a server that records
// nothing, as it did before recording existed.
func TestRecordingRoutesWithoutAFolder(t *testing.T) {
	t.Parallel()
	addon := newTVAddon(t, true, "")
	s, _ := recordingServer(t, "ffprobe-not-installed", "")
	token, _ := recordingMember(t, s, addon.url, true)
	for _, path := range []string{"/LiveTv/Recordings", "/LiveTv/Recordings/Folders", "/LiveTv/Timers", "/LiveTv/SeriesTimers"} {
		var result struct {
			Items            []any
			TotalRecordCount int
		}
		if status := s.get(t, path, token, &result); status != http.StatusOK || result.Items == nil || len(result.Items) != 0 || result.TotalRecordCount != 0 {
			t.Errorf("%s without a folder: %d %+v", path, status, result)
		}
	}
	program := guidePrograms(t, s, token)["Next"]
	if program.TimerId != "" {
		t.Errorf("a programme has a timer without a folder: %+v", program)
	}
	defaults := timerDefaults(t, s, token, program.Id)
	if status, body := s.call(http.MethodPost, "/LiveTv/Timers", app("tv", token), defaults); status != http.StatusBadRequest {
		t.Errorf("a timer made without a folder: %d %s", status, body)
	}
	if status, body := s.call(http.MethodPost, "/LiveTv/SeriesTimers", app("tv", token), defaults); status != http.StatusBadRequest {
		t.Errorf("a series timer made without a folder: %d %s", status, body)
	}
	unknown := "0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/LiveTv/Timers/" + unknown, http.StatusNoContent},
		{http.MethodDelete, "/LiveTv/Timers/" + unknown, http.StatusNotFound},
		{http.MethodGet, "/LiveTv/SeriesTimers/" + unknown, http.StatusNotFound},
		{http.MethodDelete, "/LiveTv/SeriesTimers/" + unknown, http.StatusNotFound},
		{http.MethodGet, "/LiveTv/Recordings/" + unknown, http.StatusNotFound},
		{http.MethodDelete, "/LiveTv/Recordings/" + unknown, http.StatusNotFound},
		{http.MethodGet, "/LiveTv/LiveRecordings/" + unknown + "/stream", http.StatusNotFound},
	} {
		if status, body := s.call(tc.method, tc.path, app("tv", token), nil); status != tc.status {
			t.Errorf("%s %s without a folder: %d %s, want %d", tc.method, tc.path, status, body, tc.status)
		}
	}
}

// /System/Configuration/livetv tells the recordings' paddings to everyone,
// and the recordings folder to administrators only.
func TestLiveTvConfigurationTellsTheRecordingSettings(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, _ := recordingServer(t, "ffprobe-not-installed", dir)
	s.setting(t, func(settings *accounts.Settings) {
		settings.RecordingPrePadding, settings.RecordingPostPadding = 60, 120
	})
	s.user("root", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	s.user("alice", nil)
	for _, tc := range []struct{ name, token, folder string }{
		{"an administrator", app("dashboard", s.signIn("root", "dashboard")), dir},
		{"a member", app("tv", s.signIn("alice", "tv")), ""},
	} {
		var options LiveTvOptions
		status, body := s.call(http.MethodGet, "/System/Configuration/livetv", tc.token, nil)
		err := json.Unmarshal(body, &options)
		folder := ""
		if options.RecordingPath != nil {
			folder = *options.RecordingPath
		}
		if status != http.StatusOK || err != nil || options.PrePaddingSeconds != 60 || options.PostPaddingSeconds != 120 ||
			folder != tc.folder {
			t.Errorf("%s: %d %s", tc.name, status, body)
		}
	}
}

// Timers are made from the defaults Timers/Defaults gives for a programme,
// as jellyfin-web makes them, and read, changed and cancelled as
// Jellyfin's are.
func TestTimersAsJellyfinKeepsThem(t *testing.T) {
	t.Parallel()
	addon := newTVAddon(t, true, "")
	s, _ := recordingServer(t, "ffprobe-not-installed", t.TempDir())
	s.setting(t, func(settings *accounts.Settings) {
		settings.RecordingPrePadding, settings.RecordingPostPadding = 60, 120
	})
	token, _ := recordingMember(t, s, addon.url, true)
	next := guidePrograms(t, s, token)["Next"]

	defaults := timerDefaults(t, s, token, next.Id)
	checkKeys(t, "the timer defaults", defaults, seriesTimerKeys, "Id", "ChannelId", "ProgramId", "Days", "DayPattern")
	if defaults["PrePaddingSeconds"] != 60.0 || defaults["PostPaddingSeconds"] != 120.0 || defaults["ProgramId"] != next.Id ||
		defaults["Name"] != "Next" || defaults["DayPattern"] != "Daily" || defaults["RecordAnyTime"] != true || defaults["KeepUntil"] != "UntilDeleted" {
		t.Errorf("timer defaults: %v", defaults)
	}
	if status, body := s.call(http.MethodPost, "/LiveTv/Timers", app("tv", token), defaults); status != http.StatusNoContent {
		t.Fatalf("a timer made: %d %s", status, body)
	}
	// The activity log tells who scheduled it.
	if page, err := s.activity.Entries(t.Context(), activity.Query{}); err != nil ||
		!slices.ContainsFunc(page.Entries, func(e activity.Entry) bool { return e.Type == "RecordingScheduled" && strings.Contains(e.Name, "Next") }) {
		t.Errorf("activity after a timer was made: %+v %v", page.Entries, err)
	}
	// A programme has one timer.
	if status, _ := s.call(http.MethodPost, "/LiveTv/Timers", app("tv", token), defaults); status != http.StatusBadRequest {
		t.Errorf("a second timer for the programme: %d", status)
	}

	status, body := s.call(http.MethodGet, "/LiveTv/Timers?isScheduled=true", app("tv", token), nil)
	var list struct {
		Items            []map[string]any
		TotalRecordCount int
	}
	if status != http.StatusOK || json.Unmarshal(body, &list) != nil || len(list.Items) != 1 || list.TotalRecordCount != 1 {
		t.Fatalf("timers: %d %s", status, body)
	}
	timer := list.Items[0]
	checkKeys(t, "a timer", timer, timerKeys, "Id", "Type", "ServerId", "ChannelId", "ProgramId", "StartDate", "EndDate",
		"Status", "ServiceName", "KeepUntil", "RunTimeTicks", "ProgramInfo")
	if timer["Type"] != "Timer" || timer["Status"] != "New" || timer["ProgramId"] != next.Id || timer["ChannelId"] != *next.ChannelId ||
		timer["ServiceName"] != "Emby" || timer["Name"] != "Next" || timer["PrePaddingSeconds"] != 60.0 || timer["ChannelName"] != "One" {
		t.Errorf("timer: %v", timer)
	}
	id := timer["Id"].(string)
	if info, _ := timer["ProgramInfo"].(map[string]any); info["TimerId"] != id || info["Type"] != "Program" || info["Status"] != "New" {
		t.Errorf("a timer's programme: %v", info)
	}
	if status := s.get(t, "/LiveTv/Timers?isActive=true", token, &list); status != http.StatusOK || len(list.Items) != 0 {
		t.Errorf("active timers before any records: %+v", list)
	}
	// The programme shows its timer, in the guide and in its details.
	if program := guidePrograms(t, s, token)["Next"]; program.TimerId != id || program.Status != "New" {
		t.Errorf("a scheduled programme in the guide: %+v", program)
	}
	var detail BaseItemDto
	if status := s.get(t, "/Items/"+next.Id, token, &detail); status != http.StatusOK || detail.TimerId != id {
		t.Errorf("a scheduled programme's details: %d %+v", status, detail.TimerId)
	}

	// Its padding changes.
	timer["PrePaddingSeconds"], timer["PostPaddingSeconds"] = 0, 300
	if status, body := s.call(http.MethodPost, "/LiveTv/Timers/"+id, app("tv", token), timer); status != http.StatusNoContent {
		t.Fatalf("a timer changed: %d %s", status, body)
	}
	var changed TimerInfoDto
	if status := s.get(t, "/LiveTv/Timers/"+id, token, &changed); status != http.StatusOK || changed.PrePaddingSeconds != 0 || changed.PostPaddingSeconds != 300 {
		t.Errorf("a changed timer: %d %+v", status, changed)
	}
	// Cancelled, it is gone, as Jellyfin answers it: no content.
	if status, _ := s.call(http.MethodDelete, "/LiveTv/Timers/"+id, app("tv", token), nil); status != http.StatusNoContent {
		t.Fatalf("a timer cancelled: %d", status)
	}
	if status, _ := s.call(http.MethodGet, "/LiveTv/Timers/"+id, app("tv", token), nil); status != http.StatusNoContent {
		t.Errorf("a cancelled timer: %d", status)
	}
	if status, _ := s.call(http.MethodDelete, "/LiveTv/Timers/"+id, app("tv", token), nil); status != http.StatusNotFound {
		t.Errorf("a timer cancelled twice: %d", status)
	}
	if program := guidePrograms(t, s, token)["Next"]; program.TimerId != "" {
		t.Errorf("a programme whose timer was cancelled: %+v", program)
	}
}

// A series timer records the programmes of a title; cancelling it
// cancels its timers.
func TestSeriesTimersMakeTimers(t *testing.T) {
	t.Parallel()
	addon := newTVAddon(t, true, "")
	s, _ := recordingServer(t, "ffprobe-not-installed", t.TempDir())
	token, _ := recordingMember(t, s, addon.url, true)
	next := guidePrograms(t, s, token)["Next"]
	defaults := timerDefaults(t, s, token, next.Id)
	defaults["RecordAnyChannel"], defaults["KeepUpTo"] = true, 3
	if status, body := s.call(http.MethodPost, "/LiveTv/SeriesTimers", app("tv", token), defaults); status != http.StatusNoContent {
		t.Fatalf("a series timer made: %d %s", status, body)
	}
	status, body := s.call(http.MethodGet, "/LiveTv/SeriesTimers", app("tv", token), nil)
	var series struct{ Items []map[string]any }
	if status != http.StatusOK || json.Unmarshal(body, &series) != nil || len(series.Items) != 1 {
		t.Fatalf("series timers: %d %s", status, body)
	}
	st := series.Items[0]
	checkKeys(t, "a series timer", st, seriesTimerKeys, "Id", "Type", "Days", "RecordAnyChannel", "KeepUpTo")
	if st["Type"] != "SeriesTimer" || st["Name"] != "Next" || st["RecordAnyChannel"] != true || st["KeepUpTo"] != 3.0 || st["DayPattern"] != "Daily" {
		t.Errorf("series timer: %v", st)
	}
	id := st["Id"].(string)
	var timers struct{ Items []TimerInfoDto }
	s.get(t, "/LiveTv/Timers?seriesTimerId="+id, token, &timers)
	if len(timers.Items) != 1 || timers.Items[0].ProgramId != next.Id || timers.Items[0].SeriesTimerId != id {
		t.Fatalf("the series timer's timers: %+v", timers.Items)
	}
	if program := guidePrograms(t, s, token)["Next"]; program.SeriesTimerId != id || program.TimerId == "" {
		t.Errorf("a programme of a series timer: %+v", program)
	}
	// Changed, it keeps its timers.
	st["RecordAnyTime"] = false
	if status, body := s.call(http.MethodPost, "/LiveTv/SeriesTimers/"+id, app("tv", token), st); status != http.StatusNoContent {
		t.Fatalf("a series timer changed: %d %s", status, body)
	}
	var changed SeriesTimerInfoDto
	if s.get(t, "/LiveTv/SeriesTimers/"+id, token, &changed); changed.RecordAnyTime {
		t.Errorf("a changed series timer: %+v", changed)
	}
	if s.get(t, "/LiveTv/Timers", token, &timers); len(timers.Items) != 1 {
		t.Errorf("timers of a changed series timer: %+v", timers.Items)
	}
	if status, _ := s.call(http.MethodDelete, "/LiveTv/SeriesTimers/"+id, app("tv", token), nil); status != http.StatusNoContent {
		t.Fatalf("a series timer cancelled: %d", status)
	}
	if s.get(t, "/LiveTv/Timers", token, &timers); len(timers.Items) != 0 {
		t.Errorf("timers of a cancelled series timer: %+v", timers.Items)
	}
	if status, _ := s.call(http.MethodGet, "/LiveTv/SeriesTimers/"+id, app("tv", token), nil); status != http.StatusNotFound {
		t.Errorf("a cancelled series timer: %d", status)
	}
}

func TestSeriesTimerDaysAndPriority(t *testing.T) {
	t.Parallel()
	s, _ := recordingServer(t, "ffprobe-not-installed", t.TempDir())
	token, _ := recordingMember(t, s, newTVAddon(t, true, "").url, true)
	programs := guidePrograms(t, s, token)
	const route = "/LiveTv/SeriesTimers"
	for _, entry := range []struct {
		name     string
		days     []any
		priority int
	}{
		{"Next", []any{6, "Sunday", "saturday"}, math.MinInt32},
		{"Now", []any{1, 2, 3, 4, "FRIDAY"}, math.MaxInt32},
	} {
		body := map[string]any{"ProgramId": programs[entry.name].Id, "Days": entry.days, "Priority": entry.priority, "KeepUntil": 2}
		if status, reply := s.call(http.MethodPost, route, app("tv", token), body); status != http.StatusNoContent {
			t.Fatalf("scheduling %s: %d %s", entry.name, status, reply)
		}
	}
	var list seriesTimerQueryResult
	if status := s.get(t, route+"?SortBy=Priority", token, &list); status != http.StatusOK || len(list.Items) != 2 {
		t.Fatalf("priority order: %d %+v", status, list)
	}
	first, second := list.Items[0], list.Items[1]
	if first.Name != "Now" || first.DayPattern != "Weekdays" || first.KeepUntil != "UntilWatched" ||
		second.Name != "Next" || second.DayPattern != "Weekends" || !slices.Equal(second.Days, []string{"Saturday", "Sunday"}) {
		t.Fatalf("series timers: %+v", list.Items)
	}
	for _, invalid := range []any{nil, map[string]any{"Days": []int{7}}, map[string]any{"KeepUntil": "never"},
		map[string]any{"KeepUpTo": -1}, map[string]any{"Priority": int64(math.MaxInt32) + 1}} {
		if status, _ := s.call(http.MethodPost, route+"/"+first.Id, app("tv", token), invalid); status != http.StatusBadRequest {
			t.Errorf("update with %v: %d", invalid, status)
		}
	}
	if status := s.get(t, route+"?SortBy=Priority&SortOrder=Descending", token, &list); status != http.StatusOK ||
		len(list.Items) != 2 || list.Items[0].Id != second.Id || list.Items[1].Priority != first.Priority || list.Items[1].DayPattern != "Weekdays" {
		t.Errorf("timers after refused edits: %d %+v", status, list)
	}
}

// A series timer takes the timers of its title its maker sees, and leaves
// those their parental control blocks to whoever made them: cancelling it
// does not cancel those.
func TestSeriesTimersTakeOnlyTheTimersTheirMakerSees(t *testing.T) {
	t.Parallel()
	addon := newTVAddon(t, true, "")
	s, service := recordingServer(t, "ffprobe-not-installed", t.TempDir())
	_, member := recordingMember(t, s, addon.url, true)
	s.user("teen", func(c *accounts.UserChanges) {
		yes := true
		c.LiveTvManagement, c.BlockedGenres = &yes, &[]string{"news"}
	})
	teen := s.signIn("teen", "phone")
	next := guidePrograms(t, s, teen)["Next"]
	// The member's timers of the title, on its channel: one teen sees, and
	// one of the news, which teen blocks.
	timer := func(genres []string) accounts.ID {
		t.Helper()
		var id accounts.ID
		if err := s.pool.QueryRow(t.Context(), `INSERT INTO live_timers (user_id, channel_id, name, genres, start_at, end_at)
			VALUES ($1, $2, 'Next', $3, now() + interval '2 days', now() + interval '49 hours') RETURNING id`,
			member.ID, *next.ChannelId, genres).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	seen, blocked := timer([]string{"Movie"}), timer([]string{"News"})
	if status, body := s.call(http.MethodPost, "/LiveTv/SeriesTimers", app("phone", teen), timerDefaults(t, s, teen, next.Id)); status != http.StatusNoContent {
		t.Fatalf("a series timer made: %d %s", status, body)
	}
	series, err := service.SeriesTimers(t.Context())
	if err != nil || len(series) != 1 {
		t.Fatalf("series timers: %+v %v", series, err)
	}
	if got, err := service.Timer(t.Context(), seen); err != nil || got.SeriesTimer == nil || *got.SeriesTimer != series[0].ID {
		t.Errorf("a timer the series timer's maker sees: %+v %v", got, err)
	}
	if got, err := service.Timer(t.Context(), blocked); err != nil || got.SeriesTimer != nil {
		t.Errorf("a timer the series timer's maker does not see: %+v %v", got, err)
	}
	if status, _ := s.call(http.MethodDelete, "/LiveTv/SeriesTimers/"+series[0].ID.String(), app("phone", teen), nil); status != http.StatusNoContent {
		t.Fatalf("a series timer cancelled: %d", status)
	}
	timers, err := service.Timers(t.Context())
	if err != nil || len(timers) != 1 || timers[0].ID != blocked || timers[0].User != member.ID || timers[0].Status != recordings.StatusNew {
		t.Errorf("timers once the series timer is cancelled: %+v %v", timers, err)
	}
}

// Another user's series timer is listed, changed and cancelled within the
// viewer's limits, as timers are: made on a channel they reach, one on any
// channel too, from a programme their parental control and blocked genres
// let them see. One made before its programme's rating was kept is
// another user's for administrators alone. Its owner sees their own, and
// the guide marks programmes with the series timers the viewer sees.
func TestAnotherUsersSeriesTimersKeepToTheViewersLimits(t *testing.T) {
	t.Parallel()
	addon := newTVAddon(t, true, "")
	s, _ := recordingServer(t, "ffprobe-not-installed", t.TempDir())
	owner, _ := recordingMember(t, s, addon.url, true)
	s.user("teen", func(c *accounts.UserChanges) {
		c.LiveTvManagement, c.BlockedGenres = new(true), &[]string{"news"}
	})
	teen := s.signIn("teen", "phone")
	s.user("boss", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	boss := s.signIn("boss", "tv")
	next := guidePrograms(t, s, owner)["Next"]
	defaults := timerDefaults(t, s, owner, next.Id)
	defaults["RecordAnyChannel"] = true
	if status, body := s.call(http.MethodPost, "/LiveTv/SeriesTimers", app("tv", owner), defaults); status != http.StatusNoContent {
		t.Fatalf("a series timer made: %d %s", status, body)
	}
	// Only the series timer marks programmes from here.
	if _, err := s.pool.Exec(t.Context(), "DELETE FROM live_timers"); err != nil {
		t.Fatal(err)
	}
	var listed struct{ Items []struct{ Id string } }
	if status := s.get(t, "/LiveTv/SeriesTimers", owner, &listed); status != http.StatusOK || len(listed.Items) != 1 {
		t.Fatalf("the owner's series timers: %d %+v", status, listed)
	}
	id := listed.Items[0].Id
	sees := func(when, who, token string, want bool) {
		t.Helper()
		var shown struct{ Items []struct{ Id string } }
		s.get(t, "/LiveTv/SeriesTimers", token, &shown)
		status, _ := s.call(http.MethodGet, "/LiveTv/SeriesTimers/"+id, app("tv", token), nil)
		if got := len(shown.Items) == 1 && status == http.StatusOK; got != want {
			t.Errorf("%s: %s sees it %v (%d listed, %d), want %v", when, who, got, len(shown.Items), status, want)
		}
		if marked := guidePrograms(t, s, token)["Next"].SeriesTimerId == id; marked != want {
			t.Errorf("%s: %s's guide marks it %v, want %v", when, who, marked, want)
		}
	}
	change := func(when, assignments string) {
		t.Helper()
		if _, err := s.pool.Exec(t.Context(), "UPDATE live_series_timers SET "+assignments); err != nil {
			t.Fatalf("%s: %v", when, err)
		}
	}
	sees("as made", "the teen", teen, true)
	change("of the news", "genres = '{News}'")
	for who, token := range map[string]string{"the teen": teen, "the administrator": boss, "the owner": owner} {
		sees("of the news", who, token, who != "the teen")
	}
	change("made before ratings were kept", "rating = NULL, genres = NULL")
	for who, token := range map[string]string{"the teen": teen, "the administrator": boss, "the owner": owner} {
		sees("made before ratings were kept", who, token, who != "the teen")
	}
	if status, _ := s.call(http.MethodDelete, "/LiveTv/SeriesTimers/"+id, app("phone", teen), nil); status != http.StatusNotFound {
		t.Errorf("the teen cancelling a series timer they do not see: %d", status)
	}
	change("on a channel no one reaches", "rating = '', genres = '{}', channel_id = gen_random_uuid()")
	for who, token := range map[string]string{"the teen": teen, "the administrator": boss, "the owner": owner} {
		sees("on a channel no one reaches", who, token, who == "the owner")
	}
}

// A user who manages Live TV and cancels another user's series timer
// takes with it the timers they see alone, as visibleTimers shows them:
// those on a channel they cannot reach, or of a programme their parental
// control blocks, stay the other user's, as made by hand.
func TestCancellingAnotherUsersSeriesTimerLeavesWhatTheCallerDoesNotSee(t *testing.T) {
	t.Parallel()
	addon := newTVAddon(t, true, "")
	s, service := recordingServer(t, "ffprobe-not-installed", t.TempDir())
	owner, member := recordingMember(t, s, addon.url, true)
	s.user("teen", func(c *accounts.UserChanges) {
		c.LiveTvManagement, c.BlockedGenres = new(true), &[]string{"news"}
	})
	teen := s.signIn("teen", "phone")
	next := guidePrograms(t, s, owner)["Next"]
	defaults := timerDefaults(t, s, owner, next.Id)
	defaults["RecordAnyChannel"] = true
	if status, body := s.call(http.MethodPost, "/LiveTv/SeriesTimers", app("tv", owner), defaults); status != http.StatusNoContent {
		t.Fatalf("a series timer made: %d %s", status, body)
	}
	series, err := service.SeriesTimers(t.Context())
	if err != nil || len(series) != 1 {
		t.Fatalf("series timers: %+v %v", series, err)
	}
	made, err := service.Timers(t.Context())
	if err != nil || len(made) == 0 {
		t.Fatalf("the series timer's timers: %+v %v", made, err)
	}
	// Two more of its timers: one of the news, one on a channel no one
	// reaches.
	timer := func(channel string, genres []string) accounts.ID {
		t.Helper()
		var id accounts.ID
		if err := s.pool.QueryRow(t.Context(), `INSERT INTO live_timers (user_id, channel_id, series_timer_id, name, genres, start_at, end_at)
			VALUES ($1, `+channel+`, $2, 'Next', $3, now() + interval '3 days', now() + interval '73 hours') RETURNING id`,
			member.ID, series[0].ID, genres).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	news := timer("'"+*next.ChannelId+"'", []string{"News"})
	elsewhere := timer("gen_random_uuid()", []string{"Movie"})
	if status, body := s.call(http.MethodDelete, "/LiveTv/SeriesTimers/"+series[0].ID.String(), app("phone", teen), nil); status != http.StatusNoContent {
		t.Fatalf("the teen cancelling the series timer: %d %s", status, body)
	}
	left, err := service.Timers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]accounts.ID, 0, len(left))
	for _, kept := range left {
		if kept.SeriesTimer != nil || !kept.Manual || kept.User != member.ID {
			t.Errorf("a timer kept: %+v", kept)
		}
		ids = append(ids, kept.ID)
	}
	slices.SortFunc(ids, func(a, b accounts.ID) int { return strings.Compare(a.String(), b.String()) })
	want := []accounts.ID{news, elsewhere}
	slices.SortFunc(want, func(a, b accounts.ID) int { return strings.Compare(a.String(), b.String()) })
	if !slices.Equal(ids, want) {
		t.Errorf("the timers left: %v, want those of the news and of the channel no one reaches %v", ids, want)
	}
}

// Recording needs Jellyfin's EnableLiveTvManagement, given to
// administrators, and stays within the user's parental control and
// allowed hours.
func TestRecordingNeedsPermission(t *testing.T) {
	t.Parallel()
	addon := newTVAddon(t, true, "")
	s, _ := recordingServer(t, "ffprobe-not-installed", t.TempDir())
	token, member := recordingMember(t, s, addon.url, false)
	next := guidePrograms(t, s, token)["Next"]
	defaults := timerDefaults(t, s, token, next.Id)
	for _, route := range [][2]string{{http.MethodPost, "/LiveTv/Timers"}, {http.MethodPost, "/LiveTv/SeriesTimers"},
		{http.MethodDelete, "/LiveTv/Timers/0123456789abcdef0123456789abcdef"}, {http.MethodDelete, "/LiveTv/Recordings/0123456789abcdef0123456789abcdef"}} {
		if status, _ := s.call(route[0], route[1], app("tv", token), defaults); status != http.StatusForbidden {
			t.Errorf("%s %s without the permission: %d", route[0], route[1], status)
		}
	}
	// Its policy says so, and an administrator's policy grants it.
	var me UserDto
	if s.get(t, "/Users/Me", token, &me); me.Policy.EnableLiveTvManagement {
		t.Errorf("a member's policy: %+v", me.Policy)
	}
	admin, err := s.store.CreateUser(t.Context(), accounts.NewUser{Name: "boss", Password: "correct horse", IsAdministrator: true})
	if err != nil || !admin.LiveTvManagement {
		t.Fatalf("a new administrator: %v %+v", err, admin)
	}
	// Granted in the policy, as jellyfin-web grants it.
	adminToken := s.signIn("boss", "web")
	policy := map[string]any{"EnableLiveTvManagement": true, "EnableLiveTvAccess": true, "IsHidden": true}
	if status, body := s.call(http.MethodPost, "/Users/"+member.ID.String()+"/Policy", app("web", adminToken), policy); status != http.StatusNoContent {
		t.Fatalf("policy: %d %s", status, body)
	}
	if status, body := s.call(http.MethodPost, "/LiveTv/Timers", app("tv", token), defaults); status != http.StatusNoContent {
		t.Fatalf("a timer made once allowed: %d %s", status, body)
	}

	// A user blocking a programme's genre cannot record it, nor sees its
	// timer.
	s.user("teen", func(c *accounts.UserChanges) {
		yes := true
		c.LiveTvManagement, c.BlockedGenres = &yes, &[]string{"news"}
	})
	teen := s.signIn("teen", "phone")
	now := guidePrograms(t, s, teen)["Now"]
	if status, _ := s.call(http.MethodGet, "/LiveTv/Timers/Defaults?programId="+now.Id, app("phone", teen), nil); status != http.StatusNotFound {
		t.Errorf("defaults for a blocked programme: %d", status)
	}
	nowDefaults := timerDefaults(t, s, token, now.Id)
	if status, _ := s.call(http.MethodPost, "/LiveTv/Timers", app("phone", teen), nowDefaults); status != http.StatusBadRequest {
		t.Errorf("a blocked programme recorded: %d", status)
	}
	if status, _ := s.call(http.MethodPost, "/LiveTv/Timers", app("tv", token), nowDefaults); status != http.StatusNoContent {
		t.Fatalf("a timer for the news: %d", status)
	}
	var timers struct{ Items []TimerInfoDto }
	if s.get(t, "/LiveTv/Timers", teen, &timers); len(timers.Items) != 1 || timers.Items[0].Name != "Next" {
		t.Fatalf("timers seen by a user blocking the news: %+v", timers.Items)
	}
	marked := guidePrograms(t, s, teen)
	if blocked := marked["Now"]; blocked.TimerId != "" || blocked.Status != "" || marked["Next"].TimerId != timers.Items[0].Id {
		t.Errorf("guide timers for a user blocking the news: now %q %q, next %q", blocked.TimerId, blocked.Status, marked["Next"].TimerId)
	}

	// Outside their allowed hours, a user schedules nothing: their only
	// day is three days away, whatever the time zone.
	night := s.user("night", func(c *accounts.UserChanges) { yes := true; c.LiveTvManagement = &yes })
	nightToken := s.signIn("night", "lamp")
	away := time.Now().Add(72 * time.Hour).Weekday().String()
	if _, err := s.store.UpdateUser(t.Context(), night.ID, accounts.UserChanges{
		AccessSchedules: &[]accounts.AccessSchedule{{Day: away, StartHour: 0, EndHour: 24}}}, nil); err != nil {
		t.Fatal(err)
	}
	if status, _ := s.call(http.MethodPost, "/LiveTv/Timers", app("lamp", nightToken), defaults); status != http.StatusForbidden {
		t.Errorf("a timer made outside the user's hours: %d", status)
	}
}

// recordingAddon serves a live TV catalog of one channel whose stream is
// the HLS playlist in dir, listed as a live stream airs: its first three
// segments at once, then one more every 2 seconds, their length, and never
// its end; and whose guide has one programme, from start to end.
func recordingAddon(t *testing.T, dir string, start, end time.Time) string {
	t.Helper()
	playlist, err := os.ReadFile(filepath.Join(dir, "one.m3u8"))
	if err != nil {
		t.Fatal(err)
	}
	var header string
	var segments []string
	for line := range strings.Lines(string(playlist)) {
		switch {
		case strings.HasPrefix(line, "#EXTINF"):
			segments = append(segments, line)
		case len(segments) == 0:
			header += line
		default:
			segments[len(segments)-1] += line
		}
	}
	opened := time.Now()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.EscapedPath()
		channels := []stremio.Meta{{ID: "tv:rec", Type: "tv", Name: "Rec"}}
		switch {
		case path == "/manifest.json":
			manifest := stremio.Manifest{ID: "rec", Name: "Rec", Version: "1", Types: []string{"tv"},
				Resources: []stremio.Resource{{Name: "catalog"}, {Name: "stream"}},
				Catalogs:  []stremio.Catalog{{Type: "tv", ID: "channels", Name: "Channels", Extra: []stremio.Extra{{Name: "date"}}}}}
			manifest.BehaviorHints.EpgProvider = true
			_ = json.NewEncoder(w).Encode(manifest)
		case strings.HasPrefix(path, "/catalog/tv/channels/date="):
			if strings.Contains(path, start.UTC().Format(time.DateOnly)) {
				channels[0].Videos = []stremio.Video{{ID: "show", Title: "Show", Genres: []string{"Series"},
					StartTime: start.UTC().Format(time.RFC3339), EndTime: end.UTC().Format(time.RFC3339)}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"metasDetailed": channels})
		case path == "/catalog/tv/channels.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": channels})
		case path == "/stream/tv/tv%3Arec.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"streams": []stremio.Stream{{Name: "Live", URL: server.URL + "/live/one.m3u8"}}})
		case path == "/live/one.m3u8":
			aired := min(len(segments), 3+int(time.Since(opened)/(2*time.Second)))
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = io.WriteString(w, header+strings.Join(segments[:aired], ""))
		case strings.HasPrefix(path, "/live/"):
			http.ServeFile(w, r, filepath.Join(dir, strings.TrimPrefix(path, "/live/")))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/manifest.json"
}

// A programme is recorded with FFmpeg from its channel's stream, read as
// live playback reads it, then plays as a file, directly or remuxed into
// HLS, and is deleted with its file.
func TestProgrammeIsRecordedAndPlays(t *testing.T) {
	t.Parallel()
	ffmpeg, ffprobe := testfs.MediaTools(t)
	// A live stream, long enough to air past the recording's end: FFmpeg
	// records it as it comes, and stops at the recording's end.
	stream := t.TempDir()
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24:duration=60",
		"-f", "lavfi", "-i", "sine=duration=60", "-c:v", "libx264", "-g", "24", "-pix_fmt", "yuv420p", "-c:a", "aac",
		"-f", "hls", "-hls_time", "2", "-hls_list_size", "0", "-hls_flags", "omit_endlist", filepath.Join(stream, "one.m3u8"))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	now := time.Now()
	end := now.Add(6 * time.Second)
	addonURL := recordingAddon(t, stream, now.Add(-time.Second), end)
	folder := t.TempDir()
	s, service := recordingServer(t, ffprobe, folder)
	token, user := recordingMember(t, s, addonURL, true)
	s.user("junior", func(c *accounts.UserChanges) { c.BlockedGenres = &[]string{"Series"} })
	junior := s.signIn("junior", "phone")
	// Thumbnails are on, yet recordings get none.
	s.setting(t, func(settings *accounts.Settings) { settings.Trickplay, settings.ChapterImages = true, true })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { service.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	show := guidePrograms(t, s, token)["Show"]
	var channels QueryResult
	s.get(t, "/LiveTv/Channels", token, &channels)
	liveAnalysis(t, s, user, channels.Items[0].Id)
	// The recording goes on at least 30 seconds after the timer is made,
	// its post padding past the programme's end, however long the steps
	// above took. It is waited for 20 seconds at most: the checks of the
	// recording under way have 10 seconds more before it ends, even on a
	// runner slow to start it.
	const lasts = 30 * time.Second
	timer := timerDefaults(t, s, token, show.Id)
	made := time.Now()
	timer["PostPaddingSeconds"] = max(0, int(math.Ceil(made.Add(lasts).Sub(end).Seconds())))
	if status, body := s.call(http.MethodPost, "/LiveTv/Timers", app("tv", token), timer); status != http.StatusNoContent {
		t.Fatalf("a timer made: %d %s", status, body)
	}

	// It records at once: it is under way, its timer active.
	var recording BaseItemDto
	for deadline := made.Add(lasts - 10*time.Second); time.Now().Before(deadline); {
		var active QueryResult
		s.get(t, "/LiveTv/Recordings?isInProgress=true", token, &active)
		if len(active.Items) == 1 {
			recording = active.Items[0]
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if recording.Status != "InProgress" || recording.TimerId == "" || recording.Type != "Video" || recording.Name != "Show" {
		t.Fatalf("a recording under way: %+v", recording)
	}
	if status, _ := s.call(http.MethodGet, "/Items/"+recording.Id+"/Download", app("tv", token), nil); status != http.StatusBadRequest {
		t.Errorf("download before the recording is finished: %d", status)
	}
	var timers struct{ Items []TimerInfoDto }
	if s.get(t, "/LiveTv/Timers?isActive=true", token, &timers); len(timers.Items) != 1 || timers.Items[0].Status != "InProgress" {
		t.Errorf("the active timer: %+v", timers.Items)
	}
	// Parental control applies through either link to the same stream.
	for _, id := range []string{recording.Id, recording.TimerId} {
		if status, _ := s.call(http.MethodGet, "/LiveTv/LiveRecordings/"+id+"/stream", app("phone", junior), nil); status != http.StatusNotFound {
			t.Fatalf("blocked recording %s: %d", id, status)
		}
	}
	// Its file streams as it is written.
	status, live := s.call(http.MethodGet, "/LiveTv/LiveRecordings/"+recording.TimerId+"/stream", app("tv", token), nil)
	if status != http.StatusOK || len(live) == 0 || live[0] != 0x47 {
		t.Errorf("the recording under way: %d, %d bytes", status, len(live))
	}

	// Once the programme ends, it is one Matroska file.
	for id := recording.Id; time.Now().Before(made.Add(lasts + 30*time.Second)); time.Sleep(200 * time.Millisecond) {
		recording = BaseItemDto{}
		s.get(t, "/LiveTv/Recordings/"+id, token, &recording)
		if recording.Status == "" {
			break
		}
	}
	if recording.Trickplay != nil {
		t.Errorf("a recording with a Trickplay field: %+v", *recording.Trickplay)
	}
	if recording.Status != "" || recording.MediaSources == nil || len(*recording.MediaSources) != 1 || recording.CanDelete == nil || !*recording.CanDelete {
		t.Fatalf("a finished recording: %+v", recording)
	}
	files, _ := filepath.Glob(filepath.Join(folder, "*"))
	if len(files) != 1 || filepath.Ext(files[0]) != ".mkv" {
		t.Fatalf("recordings folder: %v", files)
	}
	var folders QueryResult
	if s.get(t, "/LiveTv/Recordings/Folders", token, &folders); len(folders.Items) != 1 || folders.Items[0].Type != "CollectionFolder" {
		t.Fatalf("recording folders: %+v", folders)
	}
	var listed QueryResult
	if s.get(t, "/Items?parentId="+folders.Items[0].Id, token, &listed); len(listed.Items) != 1 || listed.Items[0].Id != recording.Id {
		t.Errorf("the recordings folder lists: %+v", listed)
	}
	// Its page's play buttons are not held for versions: the web player's
	// script holds a single source under the item's own identifier, as a
	// recording's is, until /Polyfin/Items/{id}/Versions answers.
	var progress VersionProgress
	if status := s.get(t, "/Polyfin/Items/"+recording.Id+"/Versions", token, &progress); status != http.StatusOK || progress != (VersionProgress{}) {
		t.Errorf("a recording's versions: %d %+v", status, progress)
	}
	if status, body := s.call(http.MethodPost, "/Polyfin/Items/"+recording.Id+"/Versions/Search", app("tv", token), nil); status != http.StatusOK {
		t.Errorf("a recording's versions searched: %d %s", status, body)
	}

	// It plays as it is on an app that plays Matroska.
	profile, _ := os.ReadFile(filepath.Join(playbackFixtures, "profiles", "androidtv.json"))
	status, body := s.call(http.MethodPost, "/Items/"+recording.Id+"/PlaybackInfo", app("tv", token),
		map[string]any{"DeviceProfile": json.RawMessage(profile)})
	var info playbackInfoResponse
	if status != http.StatusOK || json.Unmarshal(body, &info) != nil || len(info.MediaSources) != 1 || !info.MediaSources[0].SupportsDirectPlay {
		t.Fatalf("PlaybackInfo of a recording: %d %s", status, body)
	}
	if info.MediaSources[0].RunTimeTicks == nil || *info.MediaSources[0].RunTimeTicks < int64(3*time.Second/100) {
		t.Errorf("the recording's runtime: %+v", info.MediaSources[0].RunTimeTicks)
	}
	status, file := s.call(http.MethodGet, strings.TrimPrefix(info.MediaSources[0].Path, s.url), "", nil)
	if status != http.StatusOK || len(file) < 4 || string(file[:4]) != "\x1a\x45\xdf\xa3" {
		t.Errorf("the recording's file: %d, %d bytes", status, len(file))
	}
	// It is remuxed into HLS for an app that does not.
	profile, _ = os.ReadFile(filepath.Join(playbackFixtures, "profiles", "swiftfin-native.json"))
	status, body = s.call(http.MethodPost, "/Items/"+recording.Id+"/PlaybackInfo", app("tv", token),
		map[string]any{"DeviceProfile": json.RawMessage(profile)})
	info = playbackInfoResponse{}
	if status != http.StatusOK || json.Unmarshal(body, &info) != nil || len(info.MediaSources) != 1 || info.MediaSources[0].TranscodingUrl == "" {
		t.Fatalf("PlaybackInfo of a recording remuxed: %d %s", status, body)
	}
	transcoding := info.MediaSources[0].TranscodingUrl
	base, query, _ := strings.Cut(transcoding, "master.m3u8")
	if status, master := s.call(http.MethodGet, transcoding, "", nil); status != http.StatusOK || !strings.Contains(string(master), "main.m3u8") {
		t.Fatalf("master playlist: %d %s", status, master)
	}
	status, media := s.call(http.MethodGet, base+"main.m3u8"+query, "", nil)
	if status != http.StatusOK || !strings.Contains(string(media), "#EXT-X-ENDLIST") {
		t.Fatalf("media playlist: %d %s", status, media)
	}
	var first string
	for line := range strings.Lines(string(media)) {
		if strings.HasPrefix(line, "hls1/") {
			first = strings.TrimSpace(line)
			break
		}
	}
	if status, segment := s.call(http.MethodGet, base+first, "", nil); status != http.StatusOK || len(segment) == 0 {
		t.Errorf("a segment of the recording: %d", status)
	}
	// Its file is served as Jellyfin serves an item's, under the download
	// permissions, and saved under its name.
	status, whole := s.call(http.MethodGet, "/Items/"+recording.Id+"/File", app("tv", token), nil)
	if status != http.StatusOK || !bytes.Equal(whole, file) {
		t.Errorf("the recording's file: %d, %d bytes", status, len(whole))
	}
	// A player seeking in the finished recording gets exactly the
	// requested bytes. The same range must respect download permissions.
	fileURL := s.url + "/Items/" + recording.Id + "/File"
	headers := map[string]string{"Authorization": app("tv", token), "Range": "bytes=17-48"}
	if len(file) < 49 {
		t.Fatalf("short recording: %d bytes", len(file))
	}
	response, part := fetch(t, fileURL, headers)
	if response.StatusCode != http.StatusPartialContent || response.Header.Get("Content-Range") != fmt.Sprintf("bytes 17-48/%d", len(file)) ||
		!bytes.Equal(part, file[17:49]) {
		t.Errorf("recording range: %d %q, %d bytes", response.StatusCode, response.Header.Get("Content-Range"), len(part))
	}
	request, _ := http.NewRequest(http.MethodGet, s.url+"/Items/"+recording.Id+"/Download", nil)
	request.Header.Set("Authorization", app("tv", token))
	if response, err := testClient.Do(request); err != nil || response.StatusCode != http.StatusOK ||
		!strings.Contains(response.Header.Get("Content-Disposition"), ".mkv") {
		t.Errorf("the recording downloaded: %v %v", response, err)
	} else {
		response.Body.Close()
	}
	s.permit(t, user, true, true, false)
	if response, part := fetch(t, fileURL, headers); response.StatusCode != http.StatusForbidden || bytes.Equal(part, file[17:49]) {
		t.Errorf("recording range without download permission: %d, %d bytes", response.StatusCode, len(part))
	}
	if status, _ := s.call(http.MethodGet, "/Items/"+recording.Id+"/File", app("tv", token), nil); status != http.StatusForbidden {
		t.Errorf("the recording's file while the user may not download: %d", status)
	}
	s.permit(t, user, true, true, true)
	// Other app routes answer without failing; subtitle files are refused.
	for _, route := range [][2]string{{http.MethodGet, "/Items/" + recording.Id + "/Images"}, {http.MethodPost, "/Items/" + recording.Id + "/Refresh"}} {
		if status, body := s.call(route[0], route[1], app("tv", token), nil); status >= http.StatusInternalServerError {
			t.Errorf("%s %s on a recording: %d %s", route[0], route[1], status, body)
		}
	}
	upload := map[string]any{"Language": "eng", "Format": "srt", "Data": "MQowMDowMDowMSwwMDAgLS0+IDAwOjAwOjAyLDAwMApIaQo="}
	if status, _ := s.call(http.MethodPost, "/Videos/"+recording.Id+"/Subtitles", app("tv", token), upload); status != http.StatusBadRequest && status != http.StatusForbidden {
		t.Errorf("a subtitle file for a recording: %d", status)
	}
	admin, err := s.store.CreateUser(t.Context(), accounts.NewUser{Name: "boss", Password: "correct horse", IsAdministrator: true})
	if err != nil {
		t.Fatal(err)
	}
	yes := true
	if _, err := s.store.UpdateUser(t.Context(), admin.ID, accounts.UserChanges{LiveTv: &yes}, nil); err != nil {
		t.Fatal(err)
	}
	if status, _ := s.call(http.MethodPost, "/Videos/"+recording.Id+"/Subtitles", app("web", s.signIn("boss", "web")), upload); status != http.StatusBadRequest {
		t.Errorf("a subtitle file for a recording, by an administrator: %d", status)
	}

	// Deleted, it is gone with its file.
	if status, _ := s.call(http.MethodDelete, "/LiveTv/Recordings/"+recording.Id, app("tv", token), nil); status != http.StatusNoContent {
		t.Fatalf("a recording deleted: %d", status)
	}
	if files, _ := filepath.Glob(filepath.Join(folder, "*")); len(files) != 0 {
		t.Errorf("files of a deleted recording: %v", files)
	}
	if status, _ := s.call(http.MethodGet, "/LiveTv/Recordings/"+recording.Id, app("tv", token), nil); status != http.StatusNotFound {
		t.Errorf("a deleted recording: %d", status)
	}
	if page, err := s.activity.Entries(t.Context(), activity.Query{}); err != nil ||
		!slices.ContainsFunc(page.Entries, func(e activity.Entry) bool { return e.Type == "RecordingDeleted" && strings.Contains(e.Name, "Show") }) {
		t.Errorf("activity after a recording was deleted: %+v %v", page.Entries, err)
	}
}

// Programmes fed by an XMLTV guide are scheduled like Native EPG ones:
// timers, series timers matching their title on their channel at their
// time of day, and the timers they show.
func TestXMLTVProgrammesAreScheduled(t *testing.T) {
	t.Parallel()
	addon := newTVAddon(t, true, "")
	s, _ := recordingServer(t, "ffprobe-not-installed", t.TempDir())
	token, _ := recordingMember(t, s, addon.url, true)
	now := time.Now().UTC().Truncate(time.Minute)
	at := func(d time.Duration) string { return now.Add(d).Format("20060102150405 -0700") }
	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="two-x"><display-name>Two</display-name></channel>
  <programme channel="two-x" start="%s" stop="%s"><title>Weather</title></programme>
  <programme channel="two-x" start="%s" stop="%s"><title>Talk Show</title><sub-title>Pilot</sub-title><icon src="ICON"/></programme>
  <programme channel="two-x" start="%s" stop="%s"><title>Talk Show</title></programme>
  <programme channel="two-x" start="%s" stop="%s"><title>Talk Show</title></programme>
</tv>`, at(58*time.Minute), at(time.Hour), at(time.Hour), at(2*time.Hour), at(5*time.Hour), at(6*time.Hour), at(25*time.Hour), at(26*time.Hour))
	poster := pngOf(t, 192, 288)
	guide := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pilot.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(poster)
			return
		}
		_, _ = io.WriteString(w, strings.ReplaceAll(body, "ICON", "http://"+r.Host+"/pilot.png"))
	}))
	t.Cleanup(guide.Close)
	libraries, err := s.addons.Libraries(t.Context(), addons.Shared())
	if err != nil || len(libraries) != 1 {
		t.Fatal(libraries, err)
	}
	key := addons.LibraryKey{AddonID: libraries[0].AddonID, CatalogType: "tv", CatalogID: "channels"}
	if _, err := s.addons.SetGuide(t.Context(), addons.Shared(), key, guide.URL+"/epg"); err != nil {
		t.Fatal(err)
	}
	if err := s.library.RefreshGuide(t.Context(), addons.Shared(), key); err != nil {
		t.Fatal(err)
	}
	var shows []BaseItemDto
	var programs QueryResult
	s.get(t, "/LiveTv/Programs", token, &programs)
	for _, p := range programs.Items {
		if p.Name == "Talk Show" {
			shows = append(shows, p)
		}
	}
	if len(shows) != 3 {
		t.Fatalf("guide programmes: %+v", programs.Items)
	}
	defaults := timerDefaults(t, s, token, shows[0].Id)
	if defaults["Name"] != "Talk Show" || defaults["ChannelId"] != *shows[0].ChannelId {
		t.Errorf("defaults for a guide programme: %v", defaults)
	}
	// A client scheduling by channel and start time must get the pilot,
	// even though a short weather bulletin also starts within three minutes.
	byTime := map[string]any{"ChannelId": defaults["ChannelId"], "StartDate": now.Add(time.Hour + 15*time.Second)}
	if status, body := s.call(http.MethodPost, "/LiveTv/Timers", app("tv", token), byTime); status != http.StatusNoContent {
		t.Fatalf("a timer for a guide programme: %d %s", status, body)
	}
	var detail BaseItemDto
	if s.get(t, "/LiveTv/Programs/"+shows[0].Id, token, &detail); detail.TimerId == "" || detail.EpisodeTitle != "Pilot" {
		t.Errorf("a scheduled guide programme: %+v", detail)
	}
	defaults["RecordAnyTime"] = false
	if status, body := s.call(http.MethodPost, "/LiveTv/SeriesTimers", app("tv", token), defaults); status != http.StatusNoContent {
		t.Fatalf("a series timer for a guide programme: %d %s", status, body)
	}
	var timers struct{ Items []TimerInfoDto }
	s.get(t, "/LiveTv/Timers", token, &timers)
	var scheduled []string
	for _, timer := range timers.Items {
		if timer.SeriesTimerId == "" {
			t.Errorf("a timer outside the series: %+v", timer)
		}
		scheduled = append(scheduled, timer.ProgramId)
	}
	// The one five hours later airs at another time of day.
	if !slices.Equal(scheduled, []string{shows[0].Id, shows[2].Id}) {
		t.Errorf("timers of the series: %v, programmes %s %s %s", scheduled, shows[0].Id, shows[1].Id, shows[2].Id)
	}
	s.get(t, "/LiveTv/Programs", token, &programs)
	for _, p := range programs.Items {
		if p.Id == shows[1].Id && (p.TimerId != "" || p.SeriesTimerId == "") || p.Id == shows[2].Id && p.TimerId == "" {
			t.Errorf("a guide programme of the series: %+v", p)
		}
	}
	// With a stale programme ID, the other airing can still be
	// scheduled by channel and time, up to three minutes from its start.
	byTime["ProgramId"] = (accounts.ID{1}).String()
	byTime["StartDate"] = now.Add(5*time.Hour - 3*time.Minute - time.Second)
	if status, _ := s.call(http.MethodPost, "/LiveTv/Timers", app("tv", token), byTime); status != http.StatusBadRequest {
		t.Errorf("schedule outside the three-minute window: %d", status)
	}
	byTime["StartDate"] = now.Add(5*time.Hour - 3*time.Minute)
	if status, body := s.call(http.MethodPost, "/LiveTv/Timers", app("tv", token), byTime); status != http.StatusNoContent {
		t.Fatalf("schedule at the three-minute boundary: %d %s", status, body)
	}
	// XMLTV programmes have no item row. The library should still
	// display the episode's image in preference to the channel logo.
	var recording accounts.ID
	if err := s.pool.QueryRow(t.Context(), `INSERT INTO live_recordings (timer_id, user_id, channel_id, program_id, name, image, start_at, end_at)
		SELECT id, user_id, channel_id, program_id, name, image, start_at, end_at FROM live_timers WHERE id = $1 RETURNING id`,
		detail.TimerId).Scan(&recording); err != nil {
		t.Fatal(err)
	}
	if status, data := s.call(http.MethodGet, "/Items/"+recording.String()+"/Images/Primary", app("tv", token), nil); status != http.StatusOK || !bytes.Equal(data, poster) {
		t.Errorf("recorded programme image: %d, %d bytes", status, len(data))
	}
}

// Scheduling and cancelling a programme's timer or a series timer is told
// to TimerChanged, with who did it, and a cancellation is kept in the
// activity log.
func TestSchedulingAndCancellingRecordingsAreTold(t *testing.T) {
	t.Parallel()
	addon := newTVAddon(t, true, "")
	s, _ := recordingServer(t, "ffprobe-not-installed", t.TempDir())
	token, member := recordingMember(t, s, addon.url, true)
	var mu sync.Mutex
	var told []recordings.Change
	// Set before any request: the handler reads it as timers change.
	s.handler.TimerChanged = func(_ context.Context, change recordings.Change) {
		mu.Lock()
		defer mu.Unlock()
		told = append(told, change)
	}
	last := func(want int) recordings.Change {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if len(told) != want {
			t.Fatalf("%d changes told, want %d: %+v", len(told), want, told)
		}
		return told[want-1]
	}
	next := guidePrograms(t, s, token)["Next"]
	defaults := timerDefaults(t, s, token, next.Id)

	if status, body := s.call(http.MethodPost, "/LiveTv/Timers", app("tv", token), defaults); status != http.StatusNoContent {
		t.Fatalf("a timer made: %d %s", status, body)
	}
	var timers struct{ Items []TimerInfoDto }
	if status := s.get(t, "/LiveTv/Timers", token, &timers); status != http.StatusOK || len(timers.Items) != 1 {
		t.Fatalf("timers: %d %+v", status, timers.Items)
	}
	id := timers.Items[0].Id
	made := last(1)
	if made.Timer == nil || made.Series != nil || made.Timer.ID.String() != id || made.Timer.Name != "Next" ||
		made.Timer.User != member.ID || made.By == nil || *made.By != member.ID || made.Cancelled {
		t.Errorf("a timer made: %+v", made)
	}
	if status, _ := s.call(http.MethodDelete, "/LiveTv/Timers/"+id, app("tv", token), nil); status != http.StatusNoContent {
		t.Fatalf("a timer cancelled: %d", status)
	}
	if cancelled := last(2); cancelled.Timer == nil || cancelled.Timer.ID.String() != id || cancelled.By == nil ||
		*cancelled.By != member.ID || !cancelled.Cancelled {
		t.Errorf("a timer cancelled: %+v", cancelled)
	}
	if page, err := s.activity.Entries(t.Context(), activity.Query{}); err != nil ||
		!slices.ContainsFunc(page.Entries, func(e activity.Entry) bool {
			return e.Type == "RecordingCancelled" && strings.Contains(e.Name, "Next") && e.UserID != nil && *e.UserID == member.ID
		}) {
		t.Errorf("activity after a timer was cancelled: %+v %v", page.Entries, err)
	}
	// Cancelling a timer there is none of tells nothing.
	if status, _ := s.call(http.MethodDelete, "/LiveTv/Timers/"+id, app("tv", token), nil); status != http.StatusNotFound {
		t.Errorf("a timer cancelled twice: %d", status)
	}
	last(2)

	if status, body := s.call(http.MethodPost, "/LiveTv/SeriesTimers", app("tv", token), defaults); status != http.StatusNoContent {
		t.Fatalf("a series timer made: %d %s", status, body)
	}
	series := last(3)
	if series.Series == nil || series.Timer != nil || series.Series.Name != "Next" || series.By == nil || *series.By != member.ID ||
		series.Cancelled {
		t.Fatalf("a series timer made: %+v", series)
	}
	if status, _ := s.call(http.MethodDelete, "/LiveTv/SeriesTimers/"+series.Series.ID.String(), app("tv", token), nil); status != http.StatusNoContent {
		t.Fatalf("a series timer cancelled: %d", status)
	}
	if cancelled := last(4); cancelled.Series == nil || cancelled.Series.ID != series.Series.ID || !cancelled.Cancelled {
		t.Errorf("a series timer cancelled: %+v", cancelled)
	}
}

// A timer of a series timer, kept once cancelled, is told cancelled and
// kept in the activity log once, whatever the cancellations after.
func TestATimerCancelledTwiceIsToldOnce(t *testing.T) {
	t.Parallel()
	addon := newTVAddon(t, true, "")
	s, _ := recordingServer(t, "ffprobe-not-installed", t.TempDir())
	token, _ := recordingMember(t, s, addon.url, true)
	var mu sync.Mutex
	var cancelled int
	// Set before any request: the handler reads it as timers change.
	s.handler.TimerChanged = func(_ context.Context, change recordings.Change) {
		mu.Lock()
		defer mu.Unlock()
		if change.Cancelled {
			cancelled++
		}
	}
	next := guidePrograms(t, s, token)["Next"]
	if status, body := s.call(http.MethodPost, "/LiveTv/SeriesTimers", app("tv", token), timerDefaults(t, s, token, next.Id)); status != http.StatusNoContent {
		t.Fatalf("a series timer made: %d %s", status, body)
	}
	var timers struct{ Items []TimerInfoDto }
	if status := s.get(t, "/LiveTv/Timers", token, &timers); status != http.StatusOK || len(timers.Items) != 1 {
		t.Fatalf("timers: %d %+v", status, timers.Items)
	}
	for range 2 {
		if status, _ := s.call(http.MethodDelete, "/LiveTv/Timers/"+timers.Items[0].Id, app("tv", token), nil); status != http.StatusNoContent {
			t.Fatalf("a timer cancelled: %d", status)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if cancelled != 1 {
		t.Errorf("%d cancellations told", cancelled)
	}
	page, err := s.activity.Entries(t.Context(), activity.Query{})
	if n := len(slices.DeleteFunc(page.Entries, func(e activity.Entry) bool { return e.Type != "RecordingCancelled" })); err != nil || n != 1 {
		t.Errorf("%d cancellations in the activity log: %v", n, err)
	}
}
