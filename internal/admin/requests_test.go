package admin

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/userexport"
)

type requestCatalog struct{ Sharing }

func (requestCatalog) ShareTitles(_ context.Context, user accounts.User, term string, _ int) ([]library.Item, error) {
	if user.Name != "Alex" || term != "bay" {
		return nil, nil
	}
	return []library.Item{{ID: accounts.ID{1}, Name: "Bay", Kind: library.KindMovie}, {ID: accounts.ID{2}, Name: "Hidden", Kind: library.KindMovie}}, nil
}

func (requestCatalog) HiddenTitles(context.Context, accounts.User) (library.HiddenTitles, error) {
	return library.HiddenTitles{{2}: true}, nil
}

func TestRequestCheckAccountSearchAndPrivateExport(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		o.UserData = userexport.New(deps.pool, deps.addons.OpenAddress)
		o.Sharing = requestCatalog{}
		o.FindRequest = func(_ context.Context, user accounts.User, m accounts.RequestMatch) (accounts.RequestTitle, accounts.RequestCheck, error) {
			if user.Name != "Alex" || m.ItemID != (accounts.ID{1}).String() {
				return accounts.RequestTitle{}, accounts.RequestCheck{}, accounts.ErrInvalidRequest
			}
			return accounts.RequestTitle{Title: "Bay", Year: 2011, Kind: "movie"}, accounts.RequestCheck{State: accounts.RequestUnknown}, nil
		}
	})
	member, other := api.signedIn("Alex", false), api.signedIn("Other", false)
	const languages = "/account/request-languages"
	expectRequest(t, api.browser(), "GET", languages, nil, 401)
	choices := expectRequest(t, member, "GET", languages, nil, 200)
	if len(choices) != 2 || len(choices["languages"].([]any)) != len(languageChoices()) || len(choices["audioRegions"].([]any)) != 6 {
		t.Fatal("account must see only the language and dub choices")
	}
	const search = "/account/request-titles?search=bay"
	const own = "/account/requests"
	expectRequest(t, api.browser(), "GET", search, nil, 401)
	if status, body, _ := fetchExport(t, member, search); status != 200 || !bytes.Contains(body, []byte("Bay")) || bytes.Contains(body, []byte("Hidden")) {
		t.Fatalf("catalog: %d %s", status, body)
	}
	if status, body, _ := fetchExport(t, other, search); status != 200 || strings.TrimSpace(string(body)) != "[]" {
		t.Fatalf("another user: %d %s", status, body)
	}
	body := accounts.RequestTitle{Title: "Forged", Details: "Extra criteria", Match: &accounts.RequestMatch{ItemID: accounts.ID{1}.String(), AudioLanguage: "es-419", SubtitleLanguage: "ko", MinHeight: 2160}}
	expectRequest(t, member, "POST", own, body, 400)
	body.Details = ""
	expectRequest(t, other, "POST", own, body, 400)
	created := expectRequest(t, member, "POST", own, body, 201)
	if created["title"] != "Bay" || created["status"] != "pending" || created["check"].(map[string]any)["state"] != "unknown" {
		t.Fatal(created)
	}
	expectRequest(t, member, "POST", own, body, 409)
	for _, b := range []browser{member, other} {
		status, data, _ := fetchExport(t, b, "/account/export")
		if status != 200 || bytes.Contains(data, []byte("es-419")) != (b == member) || bytes.Contains(data, []byte("Forged")) {
			t.Fatalf("export visibility, status %d", status)
		}
	}
}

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
	user := api.createUser("Alex", false)
	group, err := api.store.CreateGroup(t.Context(), "Family", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.store.AddGroupMembers(t.Context(), group.ID, []accounts.ID{user.ID}); err != nil {
		t.Fatal(err)
	}
	member := api.browser()
	expectRequest(t, member, "POST", "/session", map[string]string{"name": user.Name, "password": "correct horse"}, 200)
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
