package admin

import (
	"maps"
	"net/http"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

func TestRedirectAndroidRangesIsOptIn(t *testing.T) {
	t.Parallel()
	var deps testDeps
	api := newTestAPI(t, 10, func(_ *Options, d testDeps) { deps = d })
	admin := api.signedIn("administrator", true)
	member := api.signedIn("member", false)
	check := func(want bool) {
		t.Helper()
		if status, body, _ := admin.call(http.MethodGet, "/settings", nil); status != http.StatusOK || body["redirectAndroidRanges"] != want {
			t.Errorf("GET settings: %d, redirectAndroidRanges = %v, want %v", status, body["redirectAndroidRanges"], want)
		}
		var saved bool
		if err := deps.pool.QueryRow(t.Context(), "SELECT redirect_android_ranges FROM settings").Scan(&saved); err != nil || saved != want {
			t.Errorf("stored redirectAndroidRanges = %v, want %v, error %v", saved, want, err)
		}
	}
	check(false)
	base := map[string]any{"serverName": "Polyfin", "quickConnectEnabled": true, "language": "en"}
	change := maps.Clone(base)
	change["redirectAndroidRanges"] = true
	if status, _, _ := member.call(http.MethodPut, "/settings", change); status != http.StatusForbidden {
		t.Fatalf("member's save: %d", status)
	}
	check(false)
	for _, enabled := range []bool{true, false} {
		change["redirectAndroidRanges"] = enabled
		for _, body := range []map[string]any{change, base} {
			// A second save from an older app omits the switch.
			status, got, _ := admin.call(http.MethodPut, "/settings", body)
			if status != http.StatusOK || got["redirectAndroidRanges"] != enabled || got["sendToSource"] != accounts.SendToSourceOwners {
				t.Fatalf("save: %d, redirectAndroidRanges = %v, sendToSource = %v", status, got["redirectAndroidRanges"], got["sendToSource"])
			}
			check(enabled)
		}
	}
}

// Send apps to the source is owners only on a new server: only an
// administrator who saves another choice lets every app be sent to the
// sources' addresses, or none. A save that leaves it out, as a page or
// script older than the setting sends, keeps it as it is; a choice the
// server does not know is refused.
func TestSendAppsToTheSourceIsOwnersOnlyUntilSaved(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10)
	administrator := api.signedIn("administrator", true)
	if _, body, _ := administrator.call(http.MethodGet, "/settings", nil); body["sendToSource"] != accounts.SendToSourceOwners {
		t.Errorf("default: %v", body["sendToSource"])
	}
	if got := api.store.Settings().SendToSource; got != accounts.SendToSourceOwners {
		t.Errorf("stored by default: %q", got)
	}
	base := map[string]any{"serverName": "Polyfin", "quickConnectEnabled": true, "legacyAuthorization": false, "language": "en"}
	if status, body, _ := administrator.call(http.MethodPut, "/settings", base); status != http.StatusOK || body["sendToSource"] != accounts.SendToSourceOwners {
		t.Errorf("a save without it: %d %v", status, body["sendToSource"])
	}
	for _, choice := range []string{accounts.SendToSourceEveryone, accounts.SendToSourceNone, accounts.SendToSourceOwners} {
		saved := maps.Clone(base)
		saved["sendToSource"] = choice
		if status, body, _ := administrator.call(http.MethodPut, "/settings", saved); status != http.StatusOK || body["sendToSource"] != choice {
			t.Fatalf("saving %s: %d %v", choice, status, body)
		}
		if status, body, _ := administrator.call(http.MethodPut, "/settings", base); status != http.StatusOK || body["sendToSource"] != choice {
			t.Errorf("a save without it, once %s: %d %v", choice, status, body["sendToSource"])
		}
		if got := api.store.Settings().SendToSource; got != choice {
			t.Errorf("stored once saved %s: %q", choice, got)
		}
	}
	unknown := maps.Clone(base)
	unknown["sendToSource"] = "admins"
	if status, body, _ := administrator.call(http.MethodPut, "/settings", unknown); status != http.StatusBadRequest || body["error"] != "invalid_send_to_source" {
		t.Errorf("an unknown choice: %d %v", status, body)
	}
	member := api.signedIn("member", false)
	none := maps.Clone(base)
	none["sendToSource"] = accounts.SendToSourceNone
	if status, _, _ := member.call(http.MethodPut, "/settings", none); status != http.StatusForbidden {
		t.Errorf("a member's save: %d", status)
	}
	if got := api.store.Settings().SendToSource; got != accounts.SendToSourceOwners {
		t.Errorf("after a member's save: %q", got)
	}
}
