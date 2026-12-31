package admin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// guideCall sends a guide request and returns the libraries answered, the
// raw body and the status.
func (b browser) guideCall(method, path string, body any) (int, []map[string]any, string) {
	b.api.t.Helper()
	encoded, _ := json.Marshal(body)
	request, _ := http.NewRequestWithContext(b.api.t.Context(), method, b.api.url+"/admin/api"+path, bytes.NewReader(encoded))
	request.Header.Set("Content-Type", "application/json")
	response, err := b.client.Do(request)
	if err != nil {
		b.api.t.Fatal(err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	var libraries []map[string]any
	_ = json.Unmarshal(raw, &libraries)
	return response.StatusCode, libraries, string(raw)
}

func tvGuide(libraries []map[string]any) map[string]any {
	for _, l := range libraries {
		if l["catalogType"] == "tv" {
			guide, _ := l["guide"].(map[string]any)
			return guide
		}
	}
	return nil
}

func TestHealthDistinguishesMissingChannelsFromAFailedGuideDownload(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10)
	admin := api.signedIn("root", true)
	var offline atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/manifest.json":
			_, _ = io.WriteString(w, `{"id":"tv","name":"TV","version":"1.0.0","resources":["catalog"],
				"catalogs":[{"type":"tv","id":"channels","name":"News"}]}`)
		case r.URL.Path == "/guide.xml" && !offline.Load():
			_, _ = io.WriteString(w, `<tv><channel id="1"><display-name>News</display-name></channel></tv>`)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(server.Close)
	status, body, _ := admin.call(http.MethodPost, "/scopes/shared/addons", map[string]string{"manifestUrl": server.URL + "/manifest.json"})
	if status != http.StatusCreated {
		t.Fatalf("installing: %d", status)
	}
	target := map[string]any{"addonId": body["id"], "catalogType": "tv", "catalogId": "channels", "url": server.URL + "/guide.xml"}
	check := func(method, path, failure, message string) {
		t.Helper()
		if status, _, _ := admin.guideCall(method, path, target); status != http.StatusOK {
			t.Fatalf("guide request: %d", status)
		}
		var answer struct{ Problems []healthProblemJSON }
		if status := admin.raw(http.MethodGet, "/health/problems", "", &answer); status != http.StatusOK {
			t.Fatalf("health problems: %d", status)
		}
		for _, p := range answer.Problems {
			if p.Code == problemGuide {
				if p.Failure != failure || p.Addon != "TV" || p.Name != "News" ||
					!strings.Contains(p.text("en"), "TV · News") || !strings.Contains(p.text("en"), message) {
					t.Errorf("guide warning: %q, %q", p.Failure, p.text("en"))
				}
				return
			}
		}
		t.Error("missing guide warning")
	}
	check(http.MethodPut, "/scopes/shared/guides", "channels_unreachable", "channel list was unavailable")
	coverage := fmt.Sprintf("/scopes/shared/catalog-guides/coverage?addonId=%s&catalogType=tv&catalogId=channels", body["id"])
	status, report, _ := admin.call(http.MethodGet, coverage, nil)
	if status != http.StatusOK || report["profile"] != nil || report["channelListIncomplete"] != true {
		t.Errorf("missing saved channel list: %d %v", status, report)
	}
	offline.Store(true)
	check(http.MethodPost, "/scopes/shared/guides/refresh", "", "guide fetch failed")
}

// The Libraries page sets a TV catalog's guide, which is fetched at once
// and shown redacted with how the fetch went, and refreshes it on demand.
func TestTVCatalogGuides(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10)
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/catalog/tv/channels") {
			_, _ = io.WriteString(w, `{"metas": [{"id": "tv:one", "type": "tv", "name": "One HD"}, {"id": "tv:two", "type": "tv", "name": "Two"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"id": "iptv", "name": "IPTV", "version": "1.0.0", "resources": ["catalog"],
			"catalogs": [{"type": "tv", "id": "channels", "name": "Channels"}, {"type": "movie", "id": "top", "name": "Top"}]}`)
	}))
	t.Cleanup(addon.Close)
	now := time.Now().UTC()
	var downloads atomic.Int32
	var offline atomic.Bool
	guide := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		downloads.Add(1)
		if offline.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprintf(w, `<tv><channel id="1"><display-name>One</display-name></channel>
			<programme channel="1" start="%s" stop="%s"><title>News</title></programme></tv>`,
			now.Add(-time.Hour).Format("20060102150405 -0700"), now.Add(time.Hour).Format("20060102150405 -0700"))
	}))
	t.Cleanup(guide.Close)
	guideURL := guide.URL + "/get.php?username=me&password=secret-token"

	administrator := api.signedIn("administrator", true)
	member := api.signedIn("member", false)
	status, body, _ := administrator.call(http.MethodPost, "/scopes/shared/addons", map[string]string{"manifestUrl": addon.URL + "/manifest.json"})
	if status != http.StatusCreated {
		t.Fatalf("installing: %d %v", status, body)
	}
	addonID := body["id"]
	target := map[string]any{"addonId": addonID, "catalogType": "tv", "catalogId": "channels", "url": guideURL}

	status, libraries, raw := administrator.guideCall(http.MethodPut, "/scopes/shared/guides", target)
	if status != http.StatusOK {
		t.Fatalf("saving a guide: %d %s", status, raw)
	}
	if strings.Contains(raw, "secret-token") || strings.Contains(raw, "get.php") {
		t.Errorf("the guide address is not redacted: %s", raw)
	}
	saved := tvGuide(libraries)
	if saved == nil || saved["url"] != guide.URL+"/…" || saved["fetchedAt"] == nil || saved["matched"] != 1.0 ||
		saved["channels"] != 2.0 || saved["error"] != "" || downloads.Load() != 1 {
		t.Errorf("saved guide: %v after %d downloads", saved, downloads.Load())
	}
	for _, l := range libraries {
		if l["catalogType"] == "movie" && l["guide"] != nil {
			t.Errorf("a movie library with a guide: %v", l)
		}
	}

	offline.Store(true)
	status, libraries, raw = administrator.guideCall(http.MethodPost, "/scopes/shared/guides/refresh", target)
	failed := tvGuide(libraries)
	checked, err := time.Parse(time.RFC3339Nano, fmt.Sprint(failed["checkedAt"]))
	if status != http.StatusOK || err != nil || failed["failures"] != 1.0 || failed["fetchedAt"] != saved["fetchedAt"] ||
		failed["error"] != "unreachable" || strings.Contains(raw, "secret-token") {
		t.Fatalf("failed refresh: %d %v", status, failed)
	}
	// A failed refresh can still leave live listings. Asking for a report
	// must neither retry the provider nor disclose the channel or account.
	coverage := fmt.Sprintf("/catalog-guides/coverage?addonId=%s&catalogType=tv&catalogId=channels", addonID)
	status, report, _ := administrator.call(http.MethodGet, "/scopes/shared"+coverage, nil)
	profile, ok := report["profile"].(map[string]any)
	if !ok || profile["channels"] != 2.0 || profile["mapped"] != 1.0 || profile["onNow"] != 1.0 || report["channelListIncomplete"] != nil {
		t.Errorf("the administrator's TV addon coverage: %v", report)
	}
	if status != http.StatusOK || report["channels"] != 2.0 || report["onGuide"] != 1.0 || report["manualMissingIds"] != 0.0 || downloads.Load() != 2 {
		t.Fatalf("guide coverage: %d %v after %d downloads", status, report, downloads.Load())
	}
	encoded, err := json.Marshal(report)
	if err != nil || !bytes.Contains(encoded, []byte(`"error":"unreachable"`)) {
		t.Errorf("missing download failure: %s, %v", encoded, err)
	}
	for _, secret := range []string{"secret-token", guide.URL, "One HD", "News", fmt.Sprint(addonID), "tv:one", fmt.Sprint(failed["checkedAt"])} {
		if bytes.Contains(encoded, []byte(secret)) {
			t.Errorf("guide report includes %q", secret)
		}
	}
	if status, _, _ := member.call(http.MethodGet, "/scopes/shared"+coverage, nil); status != http.StatusForbidden {
		t.Errorf("a member inspecting a shared catalog: %d", status)
	}
	if status, _, _ := member.call(http.MethodGet, "/scopes/me"+coverage, nil); status != http.StatusBadRequest {
		t.Errorf("using another scope's key: %d", status)
	}
	next, err := time.Parse(time.RFC3339Nano, fmt.Sprint(failed["nextAt"]))
	if err != nil || next.Sub(checked) != 5*time.Minute {
		t.Errorf("guide retry: %v after %v", next, checked)
	}
	offline.Store(false)
	if status, libraries, raw = administrator.guideCall(http.MethodPost, "/scopes/shared/guides/refresh", target); status != http.StatusOK ||
		downloads.Load() != 3 || tvGuide(libraries)["matched"] != 1.0 || tvGuide(libraries)["failures"] != 0.0 {
		t.Errorf("refreshing: %d %s after %d downloads", status, raw, downloads.Load())
	}
	for name, bad := range map[string]map[string]any{
		"address": {"addonId": addonID, "catalogType": "tv", "catalogId": "channels", "url": "ftp://guide.example/guide.xml"},
		"catalog": {"addonId": addonID, "catalogType": "movie", "catalogId": "top", "url": guideURL},
	} {
		want := map[string]string{"address": "invalid_guide_url", "catalog": "invalid_library"}[name]
		if status, _, raw := administrator.guideCall(http.MethodPut, "/scopes/shared/guides", bad); status != http.StatusBadRequest || !strings.Contains(raw, want) {
			t.Errorf("invalid %s: %d %s", name, status, raw)
		}
	}
	if status, _, raw := member.guideCall(http.MethodPut, "/scopes/shared/guides", target); status != http.StatusForbidden {
		t.Errorf("a member setting a server guide: %d %s", status, raw)
	}

	target["url"] = ""
	if status, libraries, raw = administrator.guideCall(http.MethodPut, "/scopes/shared/guides", target); status != http.StatusOK ||
		tvGuide(libraries)["url"] != "" || tvGuide(libraries)["fetchedAt"] != nil || downloads.Load() != 3 {
		t.Errorf("removing the guide: %d %s", status, raw)
	}
}
