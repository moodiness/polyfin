package admin

import (
	"net/http"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

// A member makes an Xtream sign-in beside a playlist link: the answer gives
// its user name and password this once, with the server's address when
// the public address is set; the list shows both kinds, without either;
// the activity log records the sign-in made and revoked.
func TestAMemberMakesAnXtreamSignIn(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10)
	administrator := api.signedIn("administrator", true)
	member := api.signedIn("member", false)
	settings := api.store.Settings()
	settings.IptvPlaylists, settings.PublicAddress = true, "https://media.example"
	if _, err := api.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	users, err := api.store.Users(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(users, func(u accounts.User) bool { return u.Name == "member" })
	if _, err := api.store.UpdateUser(t.Context(), users[i].ID, accounts.UserChanges{IptvPlaylists: new(true)}, nil); err != nil {
		t.Fatal(err)
	}
	if status, _, _ := member.call(http.MethodPost, "/account/iptv-links", map[string]string{"name": "Box", "kind": "other"}); status != http.StatusBadRequest {
		t.Errorf("an unknown kind: %d", status)
	}
	status, made, _ := member.call(http.MethodPost, "/account/iptv-links", map[string]string{"name": "Bedroom TV", "kind": "xtream"})
	userName, _ := made["userName"].(string)
	password, _ := made["password"].(string)
	if status != http.StatusCreated || made["kind"] != "xtream" || made["serverUrl"] != "https://media.example" || len(userName) != 8 ||
		len(password) != 16 || made["token"] != nil {
		t.Fatalf("the sign-in made: %d %v", status, made)
	}
	if _, _, err := api.store.AppLinkByXtream(t.Context(), userName, password); err != nil {
		t.Errorf("the sign-in given: %v", err)
	}
	if status, _, _ := member.call(http.MethodPost, "/account/iptv-links", map[string]string{"name": "Living room"}); status != http.StatusCreated {
		t.Fatalf("a playlist link: %d", status)
	}
	_, listed, _ := member.call(http.MethodGet, "/account/iptv-links", nil)
	links, _ := listed["links"].([]any)
	var kinds []string
	for _, link := range links {
		entry := link.(map[string]any)
		kinds = append(kinds, entry["kind"].(string))
		if entry["password"] != nil || entry["userName"] != nil || entry["token"] != nil {
			t.Errorf("a listed link with its secret: %v", entry)
		}
	}
	slices.Sort(kinds)
	if listed["allowed"] != true || !slices.Equal(kinds, []string{"iptv", "xtream"}) {
		t.Errorf("the member's links: %v", listed)
	}
	if status, _, _ := member.call(http.MethodDelete, "/account/iptv-links/"+made["id"].(string), nil); status != http.StatusNoContent {
		t.Fatalf("the revocation: %d", status)
	}
	var page struct {
		Items []activityEntryJSON `json:"items"`
	}
	administrator.raw(http.MethodGet, "/activity?limit=20", "", &page)
	var names []string
	for _, entry := range page.Items {
		names = append(names, entry.Name)
	}
	for _, want := range []string{"member made an Xtream sign-in for Bedroom TV", "member revoked the Xtream sign-in for Bedroom TV",
		"member made a playlist link for Living room"} {
		if !slices.Contains(names, want) {
			t.Errorf("the activity log lacks %q: %q", want, names)
		}
	}
}
