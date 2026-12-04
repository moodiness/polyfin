package admin

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// testedSources is a ChannelSources whose every source answers its test,
// and none is held back; tested counts the tests.
type testedSources struct{ tested *int }

func (testedSources) SourceState(context.Context, accounts.ID, string) (*time.Time, bool) {
	return nil, false
}

func (s testedSources) TestSource(context.Context, accounts.User, accounts.ID, string) (string, error) {
	*s.tested++
	return "", nil
}

// Administrators link a channel of the server's sources to channels of
// other sources, found by name or guide id, test and undo the link, and
// set the automatic links; one channel of each source at most. Members
// may not, and a user's own source has no links.
func TestChannelLinksInTheAdminApp(t *testing.T) {
	t.Parallel()
	tested := 0
	api := newTestAPI(t, 10, func(o *Options, _ testDeps) { o.Sources = testedSources{&tested} })
	admin := api.signedIn("administrator", true)
	member := api.signedIn("member", false)
	// channels adds a source of a provider of Zeb One and Orbe Junior in
	// scope, and returns it with its channels' identifiers by name.
	channels := func(scope, name string) (string, map[string]string) {
		t.Helper()
		status, source, _ := admin.call(http.MethodPost, "/scopes/"+scope+"/iptv", map[string]any{"name": name, "kind": "m3u",
			"url": newProvider(t) + "/get.php?username=user&password=secret-pw"})
		if status != http.StatusCreated {
			t.Fatalf("adding %s: %d %v", name, status, source)
		}
		id := source["id"].(string)
		status, page, _ := admin.call(http.MethodGet, "/scopes/"+scope+"/iptv/"+id+"/channels", nil)
		items, _ := page["items"].([]any)
		if status != http.StatusOK || len(items) != 2 {
			t.Fatalf("%s's channels: %d %v", name, status, page)
		}
		ids := map[string]string{}
		for _, item := range items {
			channel := item.(map[string]any)
			ids[channel["name"].(string)] = channel["id"].(string)
		}
		return id, ids
	}
	alpha, alphaChannels := channels("shared", "Alpha")
	_, betaChannels := channels("shared", "Beta")
	links := "/scopes/shared/iptv/" + alpha + "/channels/" + alphaChannels["Zeb One"] + "/links"

	if status, _, _ := member.call(http.MethodGet, links, nil); status != http.StatusForbidden {
		t.Errorf("a member asking a channel's links: %d", status)
	}
	if status, _, _ := member.call(http.MethodPut, "/live-tv/channel-links/automatic", map[string]any{"mode": "all"}); status != http.StatusForbidden {
		t.Errorf("a member setting the automatic links: %d", status)
	}
	status, body, _ := admin.call(http.MethodGet, links, nil)
	if members, _ := body["members"].([]any); status != http.StatusOK || body["mode"] != "off" || len(members) != 1 || body["manual"] != false {
		t.Errorf("a channel in no link: %d %v", status, body)
	}

	// The candidates: those of the same guide id while the search is
	// empty, else by name.
	status, body, _ = admin.call(http.MethodGet, links+"/candidates?q=", nil)
	if items, _ := body["items"].([]any); status != http.StatusOK || len(items) != 1 || items[0].(map[string]any)["channelId"] != betaChannels["Zeb One"] ||
		items[0].(map[string]any)["guideId"] != "zeb.zz" || items[0].(map[string]any)["sourceName"] != "Beta" {
		t.Errorf("the candidates of the same guide id: %d %v", status, body)
	}
	status, body, _ = admin.call(http.MethodGet, links+"/candidates?q=orbe", nil)
	if items, _ := body["items"].([]any); status != http.StatusOK || len(items) != 1 || items[0].(map[string]any)["channelId"] != betaChannels["Orbe Junior"] {
		t.Errorf("the candidates by name: %d %v", status, body)
	}

	// A link by hand, of one channel of each source.
	for _, tc := range []struct {
		name     string
		channels []string
		want     string
	}{
		{"two channels of one source", []string{alphaChannels["Zeb One"], betaChannels["Zeb One"], betaChannels["Orbe Junior"]}, "link_same_source"},
		{"the channel left out", []string{betaChannels["Zeb One"]}, "invalid_link"},
		{"an identifier that is none", []string{alphaChannels["Zeb One"], "nope"}, "invalid_link"},
	} {
		if status, body, _ := admin.call(http.MethodPut, links, map[string]any{"channels": tc.channels}); status != http.StatusBadRequest || body["error"] != tc.want {
			t.Errorf("%s: %d %v", tc.name, status, body)
		}
	}
	status, body, _ = admin.call(http.MethodPut, links, map[string]any{"channels": []string{alphaChannels["Zeb One"], betaChannels["Zeb One"]}})
	if members, _ := body["members"].([]any); status != http.StatusOK || body["manual"] != true || len(members) != 2 ||
		members[1].(map[string]any)["channelId"] != betaChannels["Zeb One"] || members[1].(map[string]any)["present"] != true {
		t.Fatalf("a link by hand: %d %v", status, body)
	}
	status, page, _ := admin.call(http.MethodGet, "/scopes/shared/iptv/"+alpha+"/channels", nil)
	for _, item := range page["items"].([]any) {
		channel := item.(map[string]any)
		if mark, _ := channel["link"].(map[string]any); channel["name"] == "Zeb One" &&
			(mark == nil || mark["position"] != 1.0 || mark["size"] != 2.0 || mark["automatic"] != false) {
			t.Errorf("the linked channel's mark: %d %v", status, channel)
		}
	}

	// Each channel of the link is tested, no other.
	if status, body, _ := admin.call(http.MethodPost, links+"/"+betaChannels["Zeb One"]+"/test", nil); status != http.StatusOK || body["failure"] != "" || tested != 1 {
		t.Errorf("testing a channel of the link: %d %v, %d tests", status, body, tested)
	}
	if status, _, _ := admin.call(http.MethodPost, links+"/"+betaChannels["Orbe Junior"]+"/test", nil); status != http.StatusNotFound || tested != 1 {
		t.Errorf("testing a channel out of the link: %d, %d tests", status, tested)
	}

	// The automatic links.
	if status, body, _ := admin.call(http.MethodPut, "/live-tv/channel-links/automatic", map[string]any{"mode": "sometimes"}); status != http.StatusBadRequest ||
		body["error"] != "invalid_request" {
		t.Errorf("an unknown mode: %d %v", status, body)
	}
	if status, _, _ := admin.call(http.MethodPut, "/live-tv/channel-links/automatic", map[string]any{"mode": "all"}); status != http.StatusNoContent {
		t.Errorf("linking across sources: %d", status)
	}
	if status, body, _ := admin.call(http.MethodGet, "/live-tv/channel-groups", nil); status != http.StatusOK || body["automaticLinks"] != "all" {
		t.Errorf("the mode among the channel groups: %d %v", status, body)
	}

	// Undone, the channel is linked automatically again.
	status, body, _ = admin.call(http.MethodDelete, links, nil)
	if members, _ := body["members"].([]any); status != http.StatusOK || body["manual"] != false || body["automatic"] != true || len(members) != 2 {
		t.Errorf("a link undone: %d %v", status, body)
	}

	// A user's own source has no links, nor candidates.
	own, ownChannels := channels("me", "Mine")
	ownLinks := "/scopes/me/iptv/" + own + "/channels/" + ownChannels["Zeb One"] + "/links"
	for _, path := range []string{ownLinks, ownLinks + "/candidates?q="} {
		if status, body, _ := admin.call(http.MethodGet, path, nil); status != http.StatusNotFound {
			t.Errorf("%s of a user's own source: %d %v", path, status, body)
		}
	}
}
