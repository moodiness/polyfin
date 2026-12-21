package admin

import (
	"bytes"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

func expectRequest(t *testing.T, b browser, method, path string, body any, want int) map[string]any {
	t.Helper()
	status, got, _ := b.call(method, path, body)
	if status != want {
		t.Fatalf("%s %s: %d %v, want %d", method, path, status, got, want)
	}
	return got
}

func TestContentRequestsPrivateLifecycle(t *testing.T) {
	t.Parallel()
	api, _ := exportAPI(t)
	admin := api.signedIn("Admin", true)
	member := api.signedIn("Alex", false)
	other := api.signedIn("Taylor", false)
	const own = "/account/requests"
	for _, input := range []accounts.RequestTitle{{Title: " x ", Kind: "other"}, {Kind: "movie", Title: "   "}, {Kind: "movie", Title: "Nice", Year: 42}, {Kind: "series", Title: "Tea", Details: strings.Repeat("x", 501)}} {
		expectRequest(t, member, "POST", own, input, 400)
	}
	input := accounts.RequestTitle{Title: "  Two   Bears  ", Kind: "series", Details: "Season 2 in French", Year: 2026}
	expectRequest(t, api.browser(), "POST", own, input, 401)
	req := expectRequest(t, member, "POST", own, input, 201)
	if req["title"] != "Two Bears" || req["status"] != "pending" {
		t.Fatal(req)
	}
	id := req["id"].(string)
	expectRequest(t, member, "POST", own, input, 409)
	expectRequest(t, member, "GET", "/requests", nil, 403)
	expectRequest(t, member, "GET", "/requests/groups", nil, 403)
	expectRequest(t, other, "DELETE", own+"/"+id, nil, 409)
	if got := expectRequest(t, other, "GET", own, nil, 200); len(got["items"].([]any)) != 0 {
		t.Fatal(got)
	}
	queue := expectRequest(t, admin, "GET", "/requests", nil, 200)["items"].([]any)
	if len(queue) != 1 || queue[0].(map[string]any)["requester"] != "Alex" {
		t.Fatal(queue)
	}
	review := map[string]string{"status": "approved", "from": "pending", "reply": "Friday"}
	expectRequest(t, member, "PATCH", "/requests/"+id, review, 403)
	expectRequest(t, admin, "PATCH", "/requests/"+id, review, 204)
	expectRequest(t, admin, "PATCH", "/requests/"+id, review, 409)
	review["from"], review["status"] = "approved", "pending"
	expectRequest(t, admin, "PATCH", "/requests/"+id, review, 400)
	review["status"] = "fulfilled"
	expectRequest(t, admin, "PATCH", "/requests/"+id, review, 204)
	expectRequest(t, member, "DELETE", own+"/"+id, nil, 409)
	history := expectRequest(t, member, "GET", own+"?closed=true", nil, 200)["items"].([]any)
	row := history[0].(map[string]any)
	if row["requester"] != nil || row["status"] != "fulfilled" || row["reply"] != "Friday" {
		t.Fatal(row)
	}
	for _, b := range []browser{member, other} {
		status, data, _ := fetchExport(t, b, "/account/export")
		if status != 200 || bytes.Contains(data, []byte("Two Bears")) != (b == member) {
			t.Errorf("export status %d, wrong request visibility", status)
		}
	}
	second := expectRequest(t, member, "POST", own, input, 201)
	expectRequest(t, member, "DELETE", own+"/"+second["id"].(string), nil, 204)
	expectRequest(t, admin, "PATCH", "/requests/"+second["id"].(string), map[string]string{"status": "declined", "from": "pending"}, 409)
}

func TestContentRequestGroupOnlyAffectsNewSubmissions(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10)
	admin := api.signedIn("Admin", true)
	member := api.signedIn("Alex", false)
	group, err := api.store.CreateGroup(t.Context(), "Family", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.store.AddGroupMembers(t.Context(), group.ID, []accounts.ID{api.userID("Alex")}); err != nil {
		t.Fatal(err)
	}
	member = api.browser()
	expectRequest(t, member, "POST", "/session", map[string]string{"name": "Alex", "password": "correct horse"}, 200)
	path := "/requests/groups/" + group.ID.String()
	submit := func(name string) any {
		return expectRequest(t, member, "POST", "/account/requests", accounts.RequestTitle{Title: name, Kind: "movie"}, 201)["status"]
	}
	if submit("First") != "pending" {
		t.Fatal("automatic by default")
	}
	expectRequest(t, member, "PUT", path, map[string]bool{"automatic": true}, 403)
	expectRequest(t, admin, "PUT", path, map[string]bool{"automatic": true}, 204)
	groups := expectRequest(t, admin, "GET", "/requests/groups", nil, 200)["groups"].([]any)
	if len(groups) != 1 || groups[0].(map[string]any)["automatic"] != true {
		t.Fatal(groups)
	}
	if submit("Second") != "approved" {
		t.Fatal("missing automatic approval")
	}
	expectRequest(t, admin, "PUT", path, map[string]bool{"automatic": false}, 204)
	if submit("Third") != "pending" {
		t.Fatal("unexpected automatic approval")
	}
	items := expectRequest(t, admin, "GET", "/requests", nil, 200)["items"].([]any)
	if items[1].(map[string]any)["status"] != "approved" || items[2].(map[string]any)["status"] != "pending" {
		t.Fatal(items)
	}
}
