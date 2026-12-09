package notifications

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/recordings"
)

// A recording scheduled, by hand or by its series timer, or cancelled
// reaches the targets of the user who scheduled it and the server's that
// chose its event, once the targets are loaded, with the programme or the
// series, its channel, when it airs and who scheduled or cancelled it;
// other targets, Jellyfin's among them, get nothing.
func TestRecordingsScheduledAndCancelledAreTold(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	settings := h.store.Settings()
	settings.PublicAddress, settings.ServerName = "https://media.example.org", "Home"
	if _, err := h.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	h.zone = time.UTC
	events := []string{RecordingScheduled, RecordingCancelled}
	h.add(t, nil, h.webhook("/hook", events...))
	h.add(t, &h.member, h.webhook("/own", events...))
	h.add(t, &h.admin, h.webhook("/admin", events...))
	h.add(t, nil, h.webhook("/finished", RecordingFinished, RecordingFailed))
	h.add(t, nil, h.jellyfinTarget("/jellyfin", JellyfinEvents...))
	h.add(t, nil, Draft{Kind: Discord, Name: new("Channel"), Address: new(h.targets.url + "/api/webhooks/1/discord-token"), Events: events})
	h.add(t, nil, Draft{Kind: Ntfy, Name: new("Phone"), Address: new(h.targets.url + "/ntfy/"), Topic: new("polyfin-alerts"), Events: events})

	channel := accounts.ID{9}
	link := "https://media.example.org/web/#/details?id=" + channel.String() + "&serverId=fedcba9876543210fedcba9876543210"
	programme := recordings.Programme{Channel: channel, Program: &accounts.ID{0x72}, Name: "Late Show",
		Start: time.Date(2026, 10, 9, 20, 0, 0, 0, time.UTC), End: time.Date(2026, 10, 9, 21, 0, 0, 0, time.UTC)}
	timer := recordings.Timer{ID: accounts.ID{0x71}, User: h.member.ID, Programme: programme, Manual: true}
	series := recordings.SeriesTimer{ID: accounts.ID{0x73}, User: h.member.ID, Programme: programme,
		SeriesOptions: recordings.SeriesOptions{RecordAnyChannel: true}}
	automatic := recordings.Timer{ID: accounts.ID{0x74}, User: h.member.ID, SeriesTimer: &series.ID, Programme: programme}

	h.TimerChanged(t.Context(), recordings.Change{Timer: &timer, By: &h.member.ID})
	h.TimerChanged(t.Context(), recordings.Change{Timer: &timer, By: &h.admin.ID, Cancelled: true})
	h.TimerChanged(t.Context(), recordings.Change{Series: &series, By: &h.member.ID})
	h.TimerChanged(t.Context(), recordings.Change{Timer: &automatic})
	// Told before the targets are loaded, they wait for them.
	time.Sleep(100 * time.Millisecond)
	if got := h.targets.at("/hook"); len(got) != 0 {
		t.Fatalf("received before the targets were loaded: %v", types(got))
	}
	close(h.loaded)
	hooks := h.targets.wait(t, "/hook", 4)
	slices.SortFunc(hooks, func(a, b received) int {
		return strings.Compare(a.body["timer"].(map[string]any)["id"].(string)+a.body["type"].(string),
			b.body["timer"].(map[string]any)["id"].(string)+b.body["type"].(string))
	})
	member := map[string]any{"id": h.member.ID.String(), "name": "member"}
	for i, want := range []struct {
		kind, title, message string
		url                  any
		timer                map[string]any
	}{
		{RecordingCancelled, "Scheduled recording cancelled: Late Show",
			"Airs 2026-10-09 20:00 on Channel Nine. Scheduled by member. Cancelled by admin.", link,
			map[string]any{"id": timer.ID.String(), "series": false, "seriesTimerId": nil, "programmeId": accounts.ID{0x72}.String(),
				"name": "Late Show", "channelId": channel.String(), "channelName": "Channel Nine", "anyChannel": false,
				"start": "2026-10-09T20:00:00Z", "end": "2026-10-09T21:00:00Z", "automatic": false,
				"cancelledBy": map[string]any{"id": h.admin.ID.String(), "name": "admin"}, "reason": nil}},
		{RecordingScheduled, "Recording scheduled: Late Show", "Airs 2026-10-09 20:00 on Channel Nine. Scheduled by member.", link,
			map[string]any{"id": timer.ID.String(), "series": false, "seriesTimerId": nil, "programmeId": accounts.ID{0x72}.String(),
				"name": "Late Show", "channelId": channel.String(), "channelName": "Channel Nine", "anyChannel": false,
				"start": "2026-10-09T20:00:00Z", "end": "2026-10-09T21:00:00Z", "automatic": false, "cancelledBy": nil, "reason": nil}},
		{RecordingScheduled, "Recording scheduled: Late Show", "Every airing on any channel, from 2026-10-09 20:00. Scheduled by member.", nil,
			map[string]any{"id": series.ID.String(), "series": true, "seriesTimerId": nil, "programmeId": accounts.ID{0x72}.String(),
				"name": "Late Show", "channelId": channel.String(), "channelName": "", "anyChannel": true,
				"start": "2026-10-09T20:00:00Z", "end": "2026-10-09T21:00:00Z", "automatic": false, "cancelledBy": nil, "reason": nil}},
		{RecordingScheduled, "Recording scheduled: Late Show",
			"Airs 2026-10-09 20:00 on Channel Nine. Scheduled by the series timer of member.", link,
			map[string]any{"id": automatic.ID.String(), "series": false, "seriesTimerId": series.ID.String(),
				"programmeId": accounts.ID{0x72}.String(), "name": "Late Show", "channelId": channel.String(), "channelName": "Channel Nine",
				"anyChannel": false, "start": "2026-10-09T20:00:00Z", "end": "2026-10-09T21:00:00Z", "automatic": true, "cancelledBy": nil, "reason": nil}},
	} {
		body := hooks[i].body
		got, _ := body["timer"].(map[string]any)
		user, _ := body["user"].(map[string]any)
		if body["type"] != want.kind || body["title"] != want.title || body["message"] != want.message || body["url"] != want.url ||
			!reflect.DeepEqual(user, member) || !reflect.DeepEqual(got, want.timer) {
			t.Errorf("event %d: %v", i, body)
		}
	}

	// The member's own target hears of their recordings, and Discord and
	// ntfy get their color and tag.
	h.targets.wait(t, "/own", 4)
	colors, tags := map[int]bool{}, map[string]bool{}
	for _, got := range h.targets.wait(t, "/api/webhooks/1/discord-token", 4) {
		colors[int(got.body["embeds"].([]any)[0].(map[string]any)["color"].(float64))] = true
	}
	for _, got := range h.targets.wait(t, "/ntfy/", 4) {
		for _, tag := range got.body["tags"].([]any) {
			tags[tag.(string)] = true
		}
	}
	if len(colors) != 2 || !colors[0x0ea5e9] || !colors[0x64748b] || len(tags) != 2 || !tags["calendar"] || !tags["no_entry_sign"] {
		t.Errorf("Discord colors %v, ntfy tags %v", colors, tags)
	}
	h.idle(t)
	for _, path := range []string{"/admin", "/finished", "/jellyfin"} {
		if got := h.targets.at(path); len(got) != 0 {
			t.Errorf("%s received %v", path, types(got))
		}
	}
	if _, ok := jellyfinTypes[RecordingScheduled]; ok {
		t.Errorf("recording_scheduled maps to %q", jellyfinTypes[RecordingScheduled])
	}
	if _, ok := jellyfinTypes[RecordingCancelled]; ok {
		t.Errorf("recording_cancelled maps to %q", jellyfinTypes[RecordingCancelled])
	}
}

// lateShow is a programme of the channel the fake library names Channel
// Nine, starting at start.
func lateShow(start time.Time) recordings.Programme {
	return recordings.Programme{Channel: accounts.ID{9}, Program: &accounts.ID{0x72}, Name: "Late Show", Start: start, End: start.Add(time.Hour)}
}

// A programme scheduled again by another user than the one whose timer
// it was is told as theirs, to their targets.
func TestARecordingScheduledAgainIsToldAsItsSchedulers(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.zone = time.UTC
	close(h.loaded)
	events := []string{RecordingScheduled, RecordingCancelled}
	h.add(t, nil, h.webhook("/hook", events...))
	h.add(t, &h.member, h.webhook("/member", events...))
	h.add(t, &h.admin, h.webhook("/admin", events...))
	timer := recordings.Timer{ID: accounts.ID{0x71}, User: h.member.ID, Programme: lateShow(time.Date(2026, 10, 9, 20, 0, 0, 0, time.UTC)),
		Manual: true}
	h.TimerChanged(t.Context(), recordings.Change{Timer: &timer, By: &h.admin.ID})
	body := h.targets.wait(t, "/hook", 1)[0].body
	user, _ := body["user"].(map[string]any)
	if user["id"] != h.admin.ID.String() || body["message"] != "Airs 2026-10-09 20:00 on Channel Nine. Scheduled by admin." {
		t.Errorf("a programme scheduled again: %v", body)
	}
	h.targets.wait(t, "/admin", 1)
	h.idle(t)
	if got := h.targets.at("/member"); len(got) != 0 {
		t.Errorf("the former owner was told: %v", types(got))
	}
}

// The recordings of a deleted user, and those of a removed channel, are
// told cancelled to the server's targets with the reason: a deleted
// user's as nobody's.
func TestRecordingsCancelledWithoutARequestTellWhy(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.zone = time.UTC
	close(h.loaded)
	h.add(t, nil, h.webhook("/hook", RecordingCancelled))
	h.add(t, &h.member, h.webhook("/member", RecordingCancelled))
	start := time.Date(2026, 10, 9, 20, 0, 0, 0, time.UTC)
	gone := recordings.Timer{ID: accounts.ID{0x71}, User: accounts.ID{0xde, 0xad}, Programme: lateShow(start), Manual: true}
	h.TimersChanged(t.Context(), []recordings.Change{{Timer: &gone, Cancelled: true, Reason: recordings.ReasonUserDeleted}})
	body := h.targets.wait(t, "/hook", 1)[0].body
	timer, _ := body["timer"].(map[string]any)
	if body["user"] != nil || timer["reason"] != "user_deleted" || timer["cancelledBy"] != nil ||
		body["message"] != "Airs 2026-10-09 20:00 on its channel. Scheduled by a deleted user. Cancelled as a user was deleted." {
		t.Errorf("a recording of a deleted user: %v", body)
	}
	removed := recordings.Timer{ID: accounts.ID{0x72}, User: h.member.ID, Programme: lateShow(start), Manual: true}
	h.TimersChanged(t.Context(), []recordings.Change{{Timer: &removed, Cancelled: true, Reason: recordings.ReasonChannelRemoved}})
	body = h.targets.wait(t, "/hook", 2)[1].body
	timer, _ = body["timer"].(map[string]any)
	if timer["reason"] != "channel_removed" ||
		body["message"] != "Airs 2026-10-09 20:00 on Channel Nine. Scheduled by member. Cancelled as a source was removed." {
		t.Errorf("a recording of a removed channel: %v", body)
	}
	if got := h.targets.wait(t, "/member", 1); len(got) != 1 || got[0].body["timer"].(map[string]any)["reason"] != "channel_removed" {
		t.Errorf("the member was told: %v", types(got))
	}
}

// Above ten recordings told at once, a target receives one summary of
// them; up to ten, one message each.
func TestManyRecordingsAtOnceAreSummed(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.zone = time.UTC
	close(h.loaded)
	h.add(t, nil, h.webhook("/hook", RecordingScheduled))
	series := accounts.ID{0x73}
	batch := func(n int) []recordings.Change {
		changes := make([]recordings.Change, n)
		for i := range changes {
			start := time.Date(2026, 10, 9+i, 20, 0, 0, 0, time.UTC)
			changes[i] = recordings.Change{Timer: &recordings.Timer{ID: accounts.ID{0x80, byte(i)}, User: h.member.ID, SeriesTimer: &series,
				Programme: lateShow(start)}}
		}
		return changes
	}
	h.TimersChanged(t.Context(), batch(12))
	summary := h.targets.wait(t, "/hook", 1)[0].body
	timers, _ := summary["timers"].([]any)
	user, _ := summary["user"].(map[string]any)
	want := "Late Show · 2026-10-09 20:00 · Channel Nine\nLate Show · 2026-10-10 20:00 · Channel Nine\n" +
		"Late Show · 2026-10-11 20:00 · Channel Nine\nLate Show · 2026-10-12 20:00 · Channel Nine\n" +
		"Late Show · 2026-10-13 20:00 · Channel Nine\nAnd 7 more."
	if summary["type"] != RecordingScheduled || summary["title"] != "12 recordings scheduled for Late Show" || summary["message"] != want ||
		len(timers) != 12 || summary["timer"] != nil || user["id"] != h.member.ID.String() {
		t.Errorf("summary: %v", summary)
	}
	h.TimersChanged(t.Context(), batch(3))
	h.targets.wait(t, "/hook", 4)
	h.idle(t)
	got := h.targets.at("/hook")
	if len(got) != 4 {
		t.Fatalf("%d messages", len(got))
	}
	for _, r := range got[1:] {
		if r.body["timer"] == nil || r.body["timers"] != nil {
			t.Errorf("one of three: %v", r.body)
		}
	}
}

// A summary of recordings of several users names the user of each.
func TestASummaryOfSeveralUsersNamesEach(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	close(h.loaded)
	h.add(t, nil, h.webhook("/hook", RecordingCancelled))
	changes := make([]recordings.Change, 11)
	for i := range changes {
		owner := h.member.ID
		if i%2 == 1 {
			owner = h.admin.ID
		}
		changes[i] = recordings.Change{Timer: &recordings.Timer{ID: accounts.ID{0x80, byte(i)}, User: owner, Manual: true,
			Programme: lateShow(time.Date(2026, 10, 9+i, 20, 0, 0, 0, time.UTC))}, Cancelled: true, Reason: recordings.ReasonChannelRemoved}
	}
	h.TimersChanged(t.Context(), changes)
	summary := h.targets.wait(t, "/hook", 1)[0].body
	timers, _ := summary["timers"].([]any)
	if summary["user"] != nil || summary["title"] != "11 scheduled recordings cancelled: a source removed" || len(timers) != 11 {
		t.Fatalf("summary: %v", summary)
	}
	for i, entry := range timers {
		user, _ := entry.(map[string]any)["user"].(map[string]any)
		if want := []string{"member", "admin"}[i%2]; user["name"] != want {
			t.Errorf("timer %d: %v, want %s", i, entry, want)
		}
	}
}
