package admin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/prerolls"
)

// prerollsAPI is the admin API with pre-rolls, whose clips are kept in
// folder: ffprobe reads as a video any file starting with "video".
type prerollsAPI struct {
	testAPI
	folder string
}

func newPrerollsAPI(t *testing.T) prerollsAPI {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "prerolls")
	probe := func(_ context.Context, path string) (time.Duration, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return 0, err
		}
		if !bytes.HasPrefix(data, []byte("video")) {
			return 0, prerolls.ErrNotVideo
		}
		return 7500 * time.Millisecond, nil
	}
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		o.Prerolls = prerolls.New(prerolls.Config{DB: deps.pool, Folder: folder, Probe: probe, Settings: o.Accounts.Settings})
	})
	return prerollsAPI{testAPI: api, folder: folder}
}

// uploadClip sends body as a clip uploaded as filename, and answers the
// status and the error or clip answered.
func (b browser) uploadClip(filename string, body io.Reader) (int, map[string]any) {
	b.api.t.Helper()
	request, _ := http.NewRequestWithContext(b.api.t.Context(), http.MethodPost,
		b.api.url+"/admin/api/prerolls/clips?"+url.Values{"filename": {filename}}.Encode(), body)
	request.Header.Set("Content-Type", "application/octet-stream")
	response, err := b.client.Do(request)
	if err != nil {
		b.api.t.Fatal(err)
	}
	defer response.Body.Close()
	var decoded map[string]any
	_ = json.NewDecoder(response.Body).Decode(&decoded)
	return response.StatusCode, decoded
}

// files lists the files of the clips' folder.
func (api prerollsAPI) files(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(api.folder)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// zeros is an endless body of zeros.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// An upload is 500 MB at most: one whose length says more is refused at
// once, one sent without its length once it passes the bound; neither
// leaves a file. A file of another type, or one ffprobe does not read as
// a video, is refused too, and members reach none of it.
func TestPrerollUploadsAreBoundedAndChecked(t *testing.T) {
	t.Parallel()
	api := newPrerollsAPI(t)
	admin := api.signedIn("root", true)
	member := api.signedIn("alice", false)

	var page struct {
		MaxClipBytes int64    `json:"maxClipBytes"`
		Extensions   []string `json:"extensions"`
	}
	if status := admin.raw(http.MethodGet, "/prerolls", "", &page); status != http.StatusOK || page.MaxClipBytes != 500_000_000 ||
		!slices.Contains(page.Extensions, ".mp4") {
		t.Fatalf("pre-rolls: %d %+v", status, page)
	}

	// The length a browser sends with a file, read before the body.
	parsed, _ := url.Parse(api.url)
	conn, err := net.Dial("tcp", parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var cookies []string
	for _, c := range admin.client.Jar.Cookies(&url.URL{Scheme: "http", Host: parsed.Host, Path: "/admin/api"}) {
		cookies = append(cookies, c.Name+"="+c.Value)
	}
	fmt.Fprintf(conn, "POST /admin/api/prerolls/clips?filename=big.mp4 HTTP/1.1\r\nHost: %s\r\nCookie: %s\r\n"+
		"Content-Type: application/octet-stream\r\nContent-Length: %d\r\n\r\nvideo", parsed.Host, strings.Join(cookies, "; "), prerolls.MaxClipBytes+1)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	var refused map[string]any
	_ = json.NewDecoder(response.Body).Decode(&refused)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusRequestEntityTooLarge || refused["error"] != "too_large" {
		t.Errorf("declared too large: %d %v", response.StatusCode, refused)
	}

	// A body sent without its length is cut at the bound.
	if status, body := admin.uploadClip("big.mp4", io.MultiReader(strings.NewReader("video"), io.LimitReader(zeros{}, prerolls.MaxClipBytes))); status != http.StatusRequestEntityTooLarge ||
		body["error"] != "too_large" {
		t.Errorf("streamed too large: %d %v", status, body)
	}

	for _, tc := range []struct {
		filename, body, code string
	}{
		{"notes.txt", "video", "unsupported_file"},
		{"clip", "video", "unsupported_file"},
		{"picture.mp4", "a picture", "not_a_video"},
		{"empty.mkv", "", "not_a_video"},
	} {
		if status, body := admin.uploadClip(tc.filename, strings.NewReader(tc.body)); status != http.StatusBadRequest || body["error"] != tc.code {
			t.Errorf("%s: %d %v, want %s", tc.filename, status, body, tc.code)
		}
	}
	if files := api.files(t); len(files) != 0 {
		t.Errorf("files left by refused uploads: %v", files)
	}

	if status, body := member.uploadClip("intro.mp4", strings.NewReader("video")); status != http.StatusForbidden {
		t.Errorf("member's upload: %d %v", status, body)
	}
	if status := member.raw(http.MethodGet, "/prerolls", "", nil); status != http.StatusForbidden {
		t.Errorf("member's list: %d", status)
	}

	// A video is kept, named after its file, with its length.
	status, clip := admin.uploadClip(`C:\clips\Studio logo.MP4`, strings.NewReader("video bytes"))
	if status != http.StatusCreated || clip["name"] != "Studio logo" || clip["runtime"] != 7.5 || clip["size"] != float64(len("video bytes")) ||
		clip["missing"] != false {
		t.Fatalf("upload: %d %v", status, clip)
	}
	if files := api.files(t); !slices.Equal(files, []string{clip["id"].(string) + ".mp4"}) {
		t.Errorf("files: %v", files)
	}
}

// Rules are checked before they are saved, each mistake answered by its
// code, and nothing is saved of a rule refused. Administrators' changes
// to clips and rules are in the activity log.
func TestPrerollRulesAreValidated(t *testing.T) {
	t.Parallel()
	api := newPrerollsAPI(t)
	admin := api.signedIn("root", true)
	member := api.signedIn("alice", false)
	status, clip := admin.uploadClip("logo.mp4", strings.NewReader("video"))
	if status != http.StatusCreated {
		t.Fatalf("upload: %d %v", status, clip)
	}
	clipID := clip["id"].(string)
	valid := func() map[string]any {
		return map[string]any{"name": "Evenings", "enabled": true, "before": "movies", "genres": []string{}, "ratings": []string{},
			"from": nil, "to": nil, "users": []string{}, "groups": []string{}, "clips": []string{clipID}, "perPlay": 1, "shuffle": true,
			"everyHours": 0}
	}
	long := strings.Repeat("x", 101)
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		code   string
	}{
		{"empty name", func(r map[string]any) { r["name"] = "  " }, "invalid_name"},
		{"long name", func(r map[string]any) { r["name"] = long }, "invalid_name"},
		{"unknown titles", func(r map[string]any) { r["before"] = "trailers" }, "invalid_before"},
		{"empty genre", func(r map[string]any) { r["genres"] = []string{"Drama", " "} }, "invalid_genres"},
		{"long rating", func(r map[string]any) { r["ratings"] = []string{long} }, "invalid_ratings"},
		{"one end", func(r map[string]any) { r["from"] = "12-01" }, "invalid_days"},
		{"no such day", func(r map[string]any) { r["from"], r["to"] = "02-30", "03-01" }, "invalid_days"},
		{"not a day", func(r map[string]any) { r["from"], r["to"] = "1-5", "01-06" }, "invalid_days"},
		{"unknown user", func(r map[string]any) { r["users"] = []string{"0b6c4d1e-58f6-4b8e-9d1c-2f0a7e3b5c91"} }, "invalid_audience"},
		{"not a group", func(r map[string]any) { r["groups"] = []string{"staff"} }, "invalid_audience"},
		{"no clip", func(r map[string]any) { r["clips"] = []string{} }, "invalid_clips"},
		{"unknown clip", func(r map[string]any) { r["clips"] = []string{"0b6c4d1e-58f6-4b8e-9d1c-2f0a7e3b5c91"} }, "invalid_clips"},
		{"none a play", func(r map[string]any) { r["perPlay"] = 0 }, "invalid_per_play"},
		{"four a play", func(r map[string]any) { r["perPlay"] = 4 }, "invalid_per_play"},
		{"negative wait", func(r map[string]any) { r["everyHours"] = -1 }, "invalid_every_hours"},
		{"wait over a year", func(r map[string]any) { r["everyHours"] = 8761 }, "invalid_every_hours"},
	} {
		rule := valid()
		tc.change(rule)
		if status, body, _ := admin.call(http.MethodPost, "/prerolls/rules", rule); status != http.StatusBadRequest || body["error"] != tc.code {
			t.Errorf("%s: %d %v, want %s", tc.name, status, body, tc.code)
		}
	}
	if status, _, _ := member.call(http.MethodPost, "/prerolls/rules", valid()); status != http.StatusForbidden {
		t.Errorf("member's rule: %d", status)
	}
	var page struct {
		Rules []map[string]any `json:"rules"`
		Clips []map[string]any `json:"clips"`
	}
	if admin.raw(http.MethodGet, "/prerolls", "", &page); len(page.Rules) != 0 {
		t.Fatalf("rules saved of those refused: %v", page.Rules)
	}

	// Over the new year, for Christmas to Twelfth Night.
	rule := valid()
	rule["name"], rule["from"], rule["to"], rule["genres"] = " Holidays ", "12-20", "01-06", []string{"Family", "family"}
	status, saved, _ := admin.call(http.MethodPost, "/prerolls/rules", rule)
	if status != http.StatusCreated || saved["name"] != "Holidays" || saved["from"] != "12-20" || saved["to"] != "01-06" ||
		fmt.Sprint(saved["genres"]) != "[Family]" {
		t.Fatalf("rule: %d %v", status, saved)
	}
	ruleID := saved["id"].(string)
	rule["perPlay"] = 5
	if status, body, _ := admin.call(http.MethodPut, "/prerolls/rules/"+ruleID, rule); status != http.StatusBadRequest || body["error"] != "invalid_per_play" {
		t.Errorf("change refused: %d %v", status, body)
	}
	rule["perPlay"], rule["name"] = 1, "Winter"
	if status, body, _ := admin.call(http.MethodPut, "/prerolls/rules/"+ruleID, rule); status != http.StatusOK || body["name"] != "Winter" {
		t.Errorf("change: %d %v", status, body)
	}
	second := valid()
	status, saved, _ = admin.call(http.MethodPost, "/prerolls/rules", second)
	if status != http.StatusCreated {
		t.Fatalf("second rule: %d %v", status, saved)
	}
	for _, order := range [][]string{{ruleID}, {ruleID, ruleID}, {ruleID, "nope"}} {
		if status, body, _ := admin.call(http.MethodPut, "/prerolls/order", map[string]any{"rules": order}); status != http.StatusBadRequest ||
			body["error"] != "invalid_order" {
			t.Errorf("order %v: %d %v", order, status, body)
		}
	}
	if status, body, _ := admin.call(http.MethodPut, "/prerolls/order", map[string]any{"rules": []string{saved["id"].(string), ruleID}}); status != http.StatusNoContent {
		t.Errorf("order: %d %v", status, body)
	}
	if admin.raw(http.MethodGet, "/prerolls", "", &page); len(page.Rules) != 2 || page.Rules[0]["name"] != "Evenings" || page.Clips[0]["rules"] != 2.0 {
		t.Errorf("rules in order: %v %v", page.Rules, page.Clips)
	}
	if status, body, _ := admin.call(http.MethodPatch, "/prerolls/clips/"+clipID, map[string]string{"name": "Logo"}); status != http.StatusOK || body["name"] != "Logo" {
		t.Errorf("rename: %d %v", status, body)
	}
	if status, _, _ := admin.call(http.MethodDelete, "/prerolls/rules/"+ruleID, nil); status != http.StatusNoContent {
		t.Errorf("rule deleted: %d", status)
	}
	if status, _, _ := admin.call(http.MethodDelete, "/prerolls/clips/"+clipID, nil); status != http.StatusNoContent {
		t.Errorf("clip deleted: %d", status)
	}
	if files := api.files(t); len(files) != 0 {
		t.Errorf("files left by the clip deleted: %v", files)
	}

	var log struct {
		Items []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"items"`
	}
	admin.raw(http.MethodGet, "/activity?type=ServerConfigurationUpdated&language=en", "", &log)
	var names []string
	for _, entry := range slices.Backward(log.Items) {
		names = append(names, entry.Name)
	}
	want := []string{
		"root added the pre-roll clip logo",
		"root created the pre-roll rule Holidays",
		"root changed the pre-roll rule Winter",
		"root created the pre-roll rule Evenings",
		"root changed the order of the pre-roll rules",
		"root renamed the pre-roll clip logo to Logo",
		"root deleted the pre-roll rule Winter",
		"root deleted the pre-roll clip Logo",
	}
	if !slices.Equal(names, want) {
		t.Errorf("activity log:\n%s\nwant:\n%s", strings.Join(names, "\n"), strings.Join(want, "\n"))
	}
}

// Reset my preferences turns pre-rolls back on for a user who turned them
// off.
func TestResettingPreferencesTurnsPrerollsBackOn(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10)
	member := api.signedIn("member", false)
	if status, body, _ := member.call(http.MethodPut, "/account/prerolls", map[string]bool{"off": true}); status != http.StatusOK || body["off"] != true {
		t.Fatalf("turning them off: %d %v", status, body)
	}
	if status, _, _ := member.call(http.MethodPost, "/account/preferences/reset", nil); status != http.StatusNoContent {
		t.Fatalf("resetting: %d", status)
	}
	if status, body, _ := member.call(http.MethodGet, "/account/prerolls", nil); status != http.StatusOK || body["off"] != false {
		t.Errorf("after the reset: %d %v", status, body)
	}
}
