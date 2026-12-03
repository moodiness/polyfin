package admin

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/activity"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/recordings"
)

// Administrators make, preview, change, order and delete the channel
// groups, choose whether the channels of no group are listed, and turn
// Show in apps on or off by channel, by search and by group; each group
// made, changed and deleted is in the activity log. Members may not.
func TestChannelGroupsInTheAdminApp(t *testing.T) {
	t.Parallel()
	var options *Options
	api := newTestAPI(t, 10, func(o *Options, _ testDeps) { options = o })
	provider := newProvider(t)
	admin := api.signedIn("administrator", true)
	member := api.signedIn("member", false)
	status, source, _ := admin.call(http.MethodPost, "/scopes/shared/iptv", map[string]any{"name": "Playlist", "kind": "m3u",
		"url": provider + "/get.php?username=user&password=secret-pw"})
	if status != http.StatusCreated {
		t.Fatalf("adding a playlist: %d %v", status, source)
	}
	sourceID := source["id"].(string)
	kids := map[string]any{"field": "group", "match": "equals", "value": "Kids"}

	status, body, _ := admin.call(http.MethodPost, "/live-tv/channel-groups", map[string]any{"name": "Little", "firstNumber": 50,
		"rules": []any{map[string]any{"field": "name", "match": "regex", "value": "(Orbe"}}})
	if status != http.StatusBadRequest || body["error"] != "invalid_rule" || body["rule"] != 0.0 || body["reason"] != "invalid_regex" ||
		!strings.Contains(body["message"].(string), "missing closing )") {
		t.Errorf("an invalid regular expression: %d %v", status, body)
	}
	status, group, _ := admin.call(http.MethodPost, "/live-tv/channel-groups", map[string]any{"name": "Little", "firstNumber": 50,
		"rules": []any{kids}})
	if status != http.StatusCreated || group["channels"] != 1.0 || group["position"] != 1.0 || group["order"] != "lineup" {
		t.Fatalf("a group made: %d %v", status, group)
	}
	id := group["id"].(string)
	if status, body, _ := admin.call(http.MethodPost, "/live-tv/channel-groups", map[string]any{"name": "LITTLE"}); status != http.StatusConflict ||
		body["error"] != "group_name_taken" {
		t.Errorf("a name taken: %d %v", status, body)
	}

	// The preview counts and lists, and tells a rule that cannot be used.
	status, preview, _ := admin.call(http.MethodPost, "/live-tv/channel-groups/preview", map[string]any{
		"rules": []any{map[string]any{"field": "name", "match": "contains", "value": "O", "ignoreCase": true}}})
	if channels, _ := preview["channels"].([]any); status != http.StatusOK || preview["count"] != 2.0 || len(channels) != 2 ||
		channels[0].(map[string]any)["sourceName"] != "Playlist" || preview["ruleError"] != nil {
		t.Errorf("preview: %d %v", status, preview)
	}
	status, preview, _ = admin.call(http.MethodPost, "/live-tv/channel-groups/preview", map[string]any{
		"rules": []any{kids, map[string]any{"field": "name", "match": "regex", "value": "a{2,1}"}}})
	if ruleError, _ := preview["ruleError"].(map[string]any); status != http.StatusOK || ruleError["rule"] != 1.0 || ruleError["message"] == "" {
		t.Errorf("preview of an invalid rule: %d %v", status, preview)
	}

	if status, _, _ := admin.call(http.MethodPut, "/live-tv/channel-groups/ungrouped", map[string]any{"listed": false}); status != http.StatusNoContent {
		t.Errorf("leaving the channels of no group out: %d", status)
	}
	status, list, _ := admin.call(http.MethodGet, "/live-tv/channel-groups", nil)
	if items, _ := list["items"].([]any); status != http.StatusOK || len(items) != 1 || list["ungroupedListed"] != false {
		t.Errorf("groups: %d %v", status, list)
	}
	status, group, _ = admin.call(http.MethodPut, "/live-tv/channel-groups/"+id, map[string]any{"name": "Little Ones", "firstNumber": 50,
		"order": "name", "rules": []any{kids}})
	if status != http.StatusOK || group["name"] != "Little Ones" || group["order"] != "name" {
		t.Errorf("a group changed: %d %v", status, group)
	}
	if status, body, _ := admin.call(http.MethodPut, "/live-tv/channel-groups/order", map[string]any{"ids": []string{}}); status != http.StatusBadRequest ||
		body["error"] != "invalid_order" {
		t.Errorf("an order without the group: %d %v", status, body)
	}

	// The source's channels name their groups, and those of none.
	status, page, _ := admin.call(http.MethodGet, "/scopes/shared/iptv/"+sourceID+"/channels", nil)
	items, _ := page["items"].([]any)
	if status != http.StatusOK || len(items) != 2 {
		t.Fatalf("channels: %d %v", status, page)
	}
	zeb, orbe := items[0].(map[string]any), items[1].(map[string]any)
	if zeb["inNoGroup"] != true || len(zeb["groups"].([]any)) != 0 || orbe["groups"].([]any)[0] != "Little Ones" || orbe["showInApps"] != true {
		t.Errorf("channels' groups: %v %v", zeb, orbe)
	}
	status, changed, _ := admin.call(http.MethodPatch, "/scopes/shared/iptv/"+sourceID+"/channels/"+orbe["id"].(string), map[string]any{"showInApps": false})
	if status != http.StatusOK || changed["showInApps"] != false {
		t.Errorf("Show in apps off: %d %v", status, changed)
	}
	if status, body, _ := admin.call(http.MethodPost, "/scopes/shared/iptv/"+sourceID+"/channels/bulk", map[string]any{"q": "zeb",
		"enabled": true, "showInApps": true}); status != http.StatusBadRequest {
		t.Errorf("a bulk change of both: %d %v", status, body)
	}
	if status, body, _ := admin.call(http.MethodPost, "/scopes/shared/iptv/"+sourceID+"/channels/bulk", map[string]any{"q": "zeb",
		"showInApps": false}); status != http.StatusOK || body["matched"] != 1.0 || body["changed"] != 1.0 {
		t.Errorf("Show in apps off by search: %d %v", status, body)
	}
	if status, body, _ := admin.call(http.MethodPost, "/live-tv/channel-groups/"+id+"/show-in-apps", map[string]any{"show": true, "dryRun": true}); status != http.StatusOK ||
		body["matched"] != 1.0 || body["changed"] != 0.0 {
		t.Errorf("counted by group: %d %v", status, body)
	}
	if status, body, _ := admin.call(http.MethodPost, "/live-tv/channel-groups/"+id+"/show-in-apps", map[string]any{"show": true}); status != http.StatusOK ||
		body["changed"] != 1.0 {
		t.Errorf("Show in apps on by group: %d %v", status, body)
	}

	for _, path := range []string{"/live-tv/channel-groups", "/live-tv/channel-groups/" + id} {
		if status, _, _ := member.call(http.MethodGet, path, nil); status != http.StatusForbidden {
			t.Errorf("%s asked by a member: %d", path, status)
		}
	}
	if status, _, _ := admin.call(http.MethodDelete, "/live-tv/channel-groups/"+id, nil); status != http.StatusNoContent {
		t.Errorf("deleting: %d", status)
	}
	if status, _, _ := admin.call(http.MethodDelete, "/live-tv/channel-groups/"+id, nil); status != http.StatusNotFound {
		t.Errorf("deleting again: %d", status)
	}
	for _, kind := range []string{"ChannelGroupCreated", "ChannelGroupChanged", "ChannelGroupDeleted"} {
		page, err := options.Activity.Entries(t.Context(), activity.Query{Types: []string{kind}})
		if err != nil || page.Total != 1 || !strings.Contains(page.Entries[0].Name, "administrator") || !strings.Contains(page.Entries[0].Name, "Little") {
			t.Errorf("%s: %+v %v", kind, page.Entries, err)
		}
	}
}

// The admin app's timers name a channel hidden from apps, which still
// records.
func TestTimersNameChannelsHiddenFromApps(t *testing.T) {
	t.Parallel()
	var lib *library.Service
	var service *recordings.Service
	dir := t.TempDir()
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		lib = o.Guides.(*library.Service)
		service = recordings.New(recordings.Config{DB: deps.pool, Folder: func() string { return dir }, Guide: lib, Users: o.Accounts,
			Logger: slog.New(slog.DiscardHandler)})
		o.Recordings, o.Library = service, lib
	})
	provider := newProvider(t)
	admin := api.signedIn("administrator", true)
	status, source, _ := admin.call(http.MethodPost, "/scopes/shared/iptv", map[string]any{"name": "Playlist", "kind": "m3u",
		"url": provider + "/get.php?username=user&password=secret-pw"})
	if status != http.StatusCreated {
		t.Fatalf("adding a playlist: %d %v", status, source)
	}
	sourceID := source["id"].(string)
	users, err := api.store.Users(t.Context())
	if err != nil || len(users) != 1 {
		t.Fatalf("users: %v %v", users, err)
	}
	user := users[0]
	items, err := lib.Channels(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	var zeb *library.Item
	for i := range items {
		if items[i].Name == "Zeb One" {
			zeb = &items[i]
		}
	}
	if zeb == nil {
		t.Fatalf("channels: %+v", items)
	}
	start := time.Now().Add(time.Hour)
	if _, err := service.CreateTimer(t.Context(), user.ID, recordings.Programme{Channel: zeb.ID, Name: "Late Show", Start: start,
		End: start.Add(time.Hour)}, recordings.Options{KeepUntil: recordings.KeepUntil[0]}); err != nil {
		t.Fatal(err)
	}

	_, page, _ := admin.call(http.MethodGet, "/scopes/shared/iptv/"+sourceID+"/channels", nil)
	channels, _ := page["items"].([]any)
	hidden := false
	for _, c := range channels {
		if c := c.(map[string]any); c["name"] == "Zeb One" {
			status, changed, _ := admin.call(http.MethodPatch, "/scopes/shared/iptv/"+sourceID+"/channels/"+c["id"].(string),
				map[string]any{"showInApps": false})
			hidden = status == http.StatusOK && changed["showInApps"] == false
		}
	}
	if !hidden {
		t.Fatalf("Zeb One not hidden from apps: %v", page)
	}
	_, body, _ := admin.call(http.MethodGet, "/timers", nil)
	timers, _ := body["timers"].([]any)
	if len(timers) != 1 || timers[0].(map[string]any)["channel"] != "Zeb One" {
		t.Errorf("timers: %v", body)
	}
}
