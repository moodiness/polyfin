package admin

import (
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/transcribe"
)

// speechAPI serves the admin API with subtitles made by speech
// recognition, whose jobs the test writes in pool: the service runs none.
func speechAPI(t *testing.T) (testAPI, *pgxpool.Pool) {
	t.Helper()
	var pool *pgxpool.Pool
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		pool = deps.pool
		o.Speech = transcribe.New(transcribe.Options{DB: deps.pool, Settings: o.Accounts.Settings, Logger: slog.New(slog.DiscardHandler)})
	})
	return api, pool
}

// fakeTranscriptions answers transcriptions with no speech, to the key
// key alone, and records the models asked.
type fakeTranscriptions struct {
	*httptest.Server
	mu     sync.Mutex
	models []string
}

func newFakeTranscriptions(t *testing.T, key string) *fakeTranscriptions {
	t.Helper()
	f := &fakeTranscriptions{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1/audio/transcriptions" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"no such route"}}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"Incorrect API key provided"}}`)
			return
		}
		f.mu.Lock()
		f.models = append(f.models, r.FormValue("model"))
		f.mu.Unlock()
		_, _ = io.WriteString(w, `{"text":"","segments":[]}`)
	}))
	t.Cleanup(f.Close)
	return f
}

// The endpoint's settings are saved checked, the key never sent back;
// the Test button tries what the form holds, the saved key when the form
// leaves it out, and tells what failed.
func TestSpeechSettingsAndTheirTest(t *testing.T) {
	t.Parallel()
	api, _ := speechAPI(t)
	admin := api.signedIn("admin", true)
	member := api.signedIn("member", false)
	endpoint := newFakeTranscriptions(t, "sk-saved")

	status, settings, _ := admin.call(http.MethodGet, "/settings", nil)
	if status != http.StatusOK || settings["speechUrl"] != "" || settings["speechKeySet"] != false || settings["speechJobs"] != 1.0 {
		t.Fatalf("settings: %d %v %v %v", status, settings["speechUrl"], settings["speechKeySet"], settings["speechJobs"])
	}
	// A save sends the fields every save holds.
	put := func(fields map[string]any) (int, map[string]any) {
		t.Helper()
		body := map[string]any{"serverName": "Polyfin", "quickConnectEnabled": true, "legacyAuthorization": false, "language": "en"}
		maps.Copy(body, fields)
		status, answer, _ := admin.call(http.MethodPut, "/settings", body)
		return status, answer
	}
	for _, c := range []struct {
		body map[string]any
		code string
	}{
		{map[string]any{"speechUrl": "speech.example.org"}, "invalid_speech_url"},
		{map[string]any{"speechKey": "two words"}, "invalid_speech_key"},
		{map[string]any{"speechModel": strings.Repeat("m", accounts.MaxSpeechModelBytes+1)}, "invalid_speech_model"},
		{map[string]any{"speechJobs": 9}, "invalid_speech_jobs"},
		{map[string]any{"speechJobs": 0}, "invalid_speech_jobs"},
	} {
		if status, body := put(c.body); status != http.StatusBadRequest || body["error"] != c.code {
			t.Errorf("%v: %d %v", c.body, status, body)
		}
	}
	status, saved := put(map[string]any{"speechUrl": endpoint.URL, "speechKey": "sk-saved", "speechModel": "small", "speechJobs": 3})
	if status != http.StatusOK || saved["speechUrl"] != endpoint.URL || saved["speechModel"] != "small" || saved["speechJobs"] != 3.0 ||
		saved["speechKeySet"] != true {
		t.Fatalf("saved: %d %v", status, saved)
	}
	if _, found := saved["speechKey"]; found {
		t.Error("the key is sent back")
	}
	if status, _ := put(map[string]any{"speechModel": ""}); status != http.StatusOK ||
		api.store.Settings().SpeechKey != "sk-saved" {
		t.Errorf("a save leaving the key out: %d", status)
	}
	status, secret, _ := admin.call(http.MethodPost, "/settings/secrets/speechKey/reveal", nil)
	if status != http.StatusOK || secret["value"] != "sk-saved" {
		t.Errorf("the key revealed: %d %v", status, secret)
	}

	test := "/settings/speech/test"
	if status, _, _ := member.call(http.MethodPost, test, map[string]any{"speechUrl": endpoint.URL}); status != http.StatusForbidden {
		t.Errorf("a member's test: %d", status)
	}
	for _, address := range []string{"", "speech.example.org", "https://user:pass@speech.example.org"} {
		if status, body, _ := admin.call(http.MethodPost, test, map[string]any{"speechUrl": address}); status != http.StatusBadRequest ||
			body["error"] != "invalid_speech_url" {
			t.Errorf("tested %q: %d %v", address, status, body)
		}
	}
	if status, body, _ := admin.call(http.MethodPost, test, map[string]any{"speechUrl": endpoint.URL + "/v1", "speechModel": "tiny"}); status !=
		http.StatusNoContent {
		t.Errorf("the saved key: %d %v", status, body)
	}
	status, body, _ := admin.call(http.MethodPost, test, map[string]any{"speechUrl": endpoint.URL, "speechKey": "sk-other"})
	if message, _ := body["message"].(string); status != http.StatusBadGateway || body["error"] != "speech_unreachable" ||
		!strings.Contains(message, "HTTP 401: Incorrect API key provided") {
		t.Errorf("another key: %d %v", status, body)
	}
	status, body, _ = admin.call(http.MethodPost, test, map[string]any{"speechUrl": endpoint.URL + "/elsewhere", "speechKey": "sk-saved"})
	if status != http.StatusBadGateway || !strings.Contains(body["message"].(string), "HTTP 404") {
		t.Errorf("another address: %d %v", status, body)
	}
	// Another server gets the saved key only if it is typed again.
	elsewhere := strings.Replace(endpoint.URL, "127.0.0.1", "localhost", 1)
	status, body, _ = admin.call(http.MethodPost, test, map[string]any{"speechUrl": elsewhere})
	if message, _ := body["message"].(string); status != http.StatusBadGateway || !strings.Contains(message, "HTTP 401") {
		t.Errorf("another server without the key: %d %v", status, body)
	}
	if names := activityNames(t, admin, "SpeechEndpointTested"); len(names) != 4 ||
		!slices.Contains(names, "admin tested the speech recognition endpoint "+elsewhere) {
		t.Errorf("tests recorded: %v", names)
	}
	endpoint.mu.Lock()
	defer endpoint.mu.Unlock()
	if len(endpoint.models) != 1 || endpoint.models[0] != "tiny" {
		t.Errorf("models asked: %v", endpoint.models)
	}
}

// Administrators list the jobs, the running first, then the waiting in
// their order, then the others, the latest first, with who asked; they
// cancel a job under way, and delete any. Members can do none of it, and
// a server without the service answers 404.
func TestSpeechJobsList(t *testing.T) {
	t.Parallel()
	api, pool := speechAPI(t)
	admin := api.signedIn("admin", true)
	member := api.signedIn("member", false)
	ctx := t.Context()
	var asker accounts.ID
	if err := pool.QueryRow(ctx, "SELECT id FROM users WHERE name = 'member'").Scan(&asker); err != nil {
		t.Fatal(err)
	}
	insert := func(title, state, extra string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO speech_subtitles (version_id, item_id, language, title, requested_by, state,
				done_seconds, length_seconds, data, failure, error, created_at, finished_at)
			SELECT gen_random_uuid(), gen_random_uuid(), 'fre', $1, $2, $3, 600, 1800,
				CASE WHEN $3 = 'done' THEN 'WEBVTT'::bytea END, CASE WHEN $3 = 'failed' THEN 'endpoint' ELSE '' END,
				CASE WHEN $3 = 'failed' THEN 'the endpoint answered HTTP 401' ELSE '' END, now() - $4::interval,
				CASE WHEN $3 IN ('done', 'failed', 'cancelled') THEN now() - $4::interval END
			RETURNING id::text`, title, asker, state, extra).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(id, "-", "")
	}
	done := insert("Done", "done", "3 hours")
	failed := insert("Failed", "failed", "1 hour")
	later := insert("Waiting later", "waiting", "1 minute")
	sooner := insert("Waiting sooner", "waiting", "2 minutes")
	running := insert("Running", "running", "4 hours")

	if status, _, _ := member.call(http.MethodGet, "/speech-subtitles", nil); status != http.StatusForbidden {
		t.Errorf("a member's list: %d", status)
	}
	status, body, _ := admin.call(http.MethodGet, "/speech-subtitles", nil)
	jobs, _ := body["jobs"].([]any)
	if status != http.StatusOK || body["on"] != false || len(jobs) != 5 {
		t.Fatalf("listed: %d %v", status, body)
	}
	var order []string
	for _, job := range jobs {
		order = append(order, job.(map[string]any)["title"].(string))
	}
	if strings.Join(order, ", ") != "Running, Waiting sooner, Waiting later, Failed, Done" {
		t.Errorf("listed in the order %v", order)
	}
	first := jobs[0].(map[string]any)
	if first["language"] != "fre" || first["state"] != "running" || first["doneSeconds"] != 600.0 || first["lengthSeconds"] != 1800.0 ||
		first["requestedBy"].(map[string]any)["name"] != "member" {
		t.Errorf("the running job: %v", first)
	}
	if f := jobs[3].(map[string]any); f["failure"] != "endpoint" || f["error"] != "the endpoint answered HTTP 401" || f["finishedAt"] == nil {
		t.Errorf("the failed job: %v", f)
	}

	if status, _, _ := member.call(http.MethodPost, "/speech-subtitles/"+sooner+"/cancel", nil); status != http.StatusForbidden {
		t.Errorf("a member's cancellation: %d", status)
	}
	status, cancelled, _ := admin.call(http.MethodPost, "/speech-subtitles/"+sooner+"/cancel", nil)
	if status != http.StatusOK || cancelled["state"] != "cancelled" || cancelled["finishedAt"] == nil {
		t.Errorf("cancelled: %d %v", status, cancelled)
	}
	for _, id := range []string{sooner, done} {
		if status, body, _ := admin.call(http.MethodPost, "/speech-subtitles/"+id+"/cancel", nil); status != http.StatusConflict ||
			body["error"] != "job_finished" {
			t.Errorf("cancelling a job over: %d %v", status, body)
		}
	}
	unknown := "0123456789abcdef0123456789abcdef"
	if status, _, _ := admin.call(http.MethodPost, "/speech-subtitles/"+unknown+"/cancel", nil); status != http.StatusNotFound {
		t.Errorf("cancelling no job: %d", status)
	}
	if status, _, _ := member.call(http.MethodDelete, "/speech-subtitles/"+done, nil); status != http.StatusForbidden {
		t.Errorf("a member's deletion: %d", status)
	}
	for _, id := range []string{done, running, failed} {
		if status, body, _ := admin.call(http.MethodDelete, "/speech-subtitles/"+id, nil); status != http.StatusNoContent {
			t.Errorf("deleted: %d %v", status, body)
		}
	}
	if status, _, _ := admin.call(http.MethodDelete, "/speech-subtitles/"+done, nil); status != http.StatusNotFound {
		t.Errorf("deleted twice: %d", status)
	}

	// Whoever asked, once gone.
	if _, err := pool.Exec(ctx, "DELETE FROM users WHERE id = $1", asker); err != nil {
		t.Fatal(err)
	}
	_, body, _ = admin.call(http.MethodGet, "/speech-subtitles", nil)
	jobs = body["jobs"].([]any)
	if len(jobs) != 2 || jobs[0].(map[string]any)["id"] != later || jobs[1].(map[string]any)["id"] != sooner {
		t.Errorf("left: %v", jobs)
	}
	for _, job := range jobs {
		if asked, found := job.(map[string]any)["requestedBy"]; !found || asked != nil {
			t.Errorf("asked by %v", asked)
		}
	}

	// Without the service.
	plain := newTestAPI(t, 10)
	if status, _, _ := plain.signedIn("admin", true).call(http.MethodGet, "/speech-subtitles", nil); status != http.StatusNotFound {
		t.Errorf("without the service: %d", status)
	}
}

// Administrators give a user, or a group, subtitles made by speech
// recognition; a new administrator has it, a new user does not.
func TestSpeechSubtitlesPermissionOfUsersAndGroups(t *testing.T) {
	t.Parallel()
	api, _ := speechAPI(t)
	admin := api.signedIn("admin", true)
	user := createdID(t, admin, "/users", map[string]any{"name": "sam", "password": "correct horse"})
	if got := api.user(t, admin, user); got["speechSubtitles"] != false {
		t.Errorf("a new user: %v", got["speechSubtitles"])
	}
	other := createdID(t, admin, "/users", map[string]any{"name": "root", "password": "correct horse", "isAdministrator": true})
	if got := api.user(t, admin, other); got["speechSubtitles"] != true {
		t.Errorf("a new administrator: %v", got["speechSubtitles"])
	}
	status, changed, _ := admin.call(http.MethodPatch, "/users/"+user, map[string]any{"speechSubtitles": true})
	if status != http.StatusOK || changed["speechSubtitles"] != true {
		t.Errorf("given: %d %v", status, changed["speechSubtitles"])
	}
	group := createdID(t, admin, "/groups", map[string]any{"name": "family"})
	status, body, _ := admin.call(http.MethodPatch, "/groups/"+group, map[string]any{"speechSubtitles": true})
	if status != http.StatusOK || body["speechSubtitles"] != true {
		t.Errorf("given to the group: %d %v", status, body)
	}
}
