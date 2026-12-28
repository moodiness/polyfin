package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/database"
	"github.com/moodiness/polyfin/internal/eclipse"
	"github.com/moodiness/polyfin/internal/stremio"
)

// TestMusicAddonsHaveTheirHealth checks that the requests to an Eclipse
// addon count in its health, listed and checked like a Stremio addon's.
func TestMusicAddonsHaveTheirHealth(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "com.example.tones", "name": "Tones", "version": "1.0.0", "resources": []string{"search", "stream"}})
		case "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{"tracks": []any{}})
		default:
			http.Error(w, "down", http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(server.Close)
	var client *stremio.Client
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		client = deps.client
		o.Health = HealthSources{Addons: deps.client, DatabaseSize: func(ctx context.Context) (int64, error) { return database.Size(ctx, deps.pool) }}
	})
	admin := api.signedIn("root", true)
	status, installed, _ := admin.call(http.MethodPost, "/scopes/shared/addons", map[string]string{"manifestUrl": server.URL + "/manifest.json"})
	if status != http.StatusCreated || installed["kind"] != "eclipse" {
		t.Fatalf("install: %d %v", status, installed)
	}
	addon := eclipse.Addon{ManifestURL: server.URL + "/manifest.json", Manifest: eclipse.Manifest{Resources: []string{"search"}}}
	if _, err := eclipse.NewClient(client).Search(t.Context(), addon, "tone"); err != nil {
		t.Fatal(err)
	}
	if _, err := eclipse.NewClient(client).Stream(t.Context(), addon, "t1"); err == nil {
		t.Fatal("a failing stream answered")
	}
	var health healthJSON
	if status := admin.raw(http.MethodGet, "/health", "", &health); status != http.StatusOK {
		t.Fatalf("health: %d", status)
	}
	if len(health.Addons) != 1 || health.Addons[0].ID != installed["id"] || health.Addons[0].Requests != 3 || health.Addons[0].Failures != 1 ||
		health.Addons[0].Failure != stremio.FailureServerError {
		t.Fatalf("addons: %+v", health.Addons)
	}
	var checked addonHealthJSON
	if status := admin.raw(http.MethodPost, "/health/addons/"+health.Addons[0].ID+"/check", "", &checked); status != http.StatusOK ||
		checked.Requests != 4 || checked.Failure != "" {
		t.Errorf("check: %d %+v", status, checked)
	}
	if f := checked.RequestFailures; len(f) != 1 || f[0].Request != "stream" || f[0].Failure != stremio.FailureServerError || f[0].Count != 1 {
		t.Errorf("checking the manifest lost the stream failure: %+v", f)
	}
}

// TestAnAddonsRefusalsShowOnItsRowAndPage checks that an addon that
// answers its manifest but refuses Polyfin's searches tells it, with its
// status, its reason and when, on its row in Health and in the list of
// sources its page reads, and keeps telling it once a check answered.
func TestAnAddonsRefusalsShowOnItsRowAndPage(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/manifest.json" {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "com.example.tones", "name": "Tones", "version": "1.0.0", "resources": []string{"search", "stream"}})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"Unavailable"}`))
	}))
	t.Cleanup(server.Close)
	var client *stremio.Client
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		client = deps.client
		o.Health = HealthSources{Addons: deps.client}
	})
	admin := api.signedIn("root", true)
	var installed addonJSON
	if status := admin.raw(http.MethodPost, "/scopes/shared/addons", `{"manifestUrl":"`+server.URL+`/manifest.json"}`, &installed); status != http.StatusCreated ||
		installed.Refusals == nil || len(installed.Refusals) != 0 {
		t.Fatalf("install: %d %+v", status, installed)
	}
	addon := eclipse.Addon{ManifestURL: server.URL + "/manifest.json", Manifest: eclipse.Manifest{Resources: []string{"search"}}}
	before := time.Now()
	if _, err := eclipse.NewClient(client).Search(t.Context(), addon, "tone"); stremio.StatusOf(err) != http.StatusForbidden {
		t.Fatalf("search: %v", err)
	}
	refused := func(where string, refusals []refusalJSON) {
		t.Helper()
		if len(refusals) != 1 || refusals[0].Request != "search" || refusals[0].Status != http.StatusForbidden ||
			refusals[0].Reason != "Unavailable" || refusals[0].At.Before(before) {
			t.Errorf("%s: %+v", where, refusals)
		}
	}
	var health healthJSON
	admin.raw(http.MethodGet, "/health", "", &health)
	if len(health.Addons) != 1 {
		t.Fatalf("addons: %+v", health.Addons)
	}
	refused("Health", health.Addons[0].Refusals)
	var listed []addonJSON
	admin.raw(http.MethodGet, "/scopes/shared/addons", "", &listed)
	if len(listed) != 1 {
		t.Fatalf("sources: %+v", listed)
	}
	refused("the sources", listed[0].Refusals)

	// The check asks for the manifest, which the addon answers: its
	// searches are still refused.
	var checked addonHealthJSON
	if status := admin.raw(http.MethodPost, "/health/addons/"+installed.ID+"/check", "", &checked); status != http.StatusOK || checked.Failure != "" {
		t.Fatalf("check: %d %+v", status, checked)
	}
	refused("after the check", checked.Refusals)
	var dashboard struct {
		Addons []ownedAddonJSON `json:"addons"`
	}
	admin.raw(http.MethodGet, "/sources", "", &dashboard)
	if len(dashboard.Addons) != 1 {
		t.Fatalf("dashboard: %+v", dashboard.Addons)
	}
	refused("the dashboard after the check", dashboard.Addons[0].Refusals)
}
