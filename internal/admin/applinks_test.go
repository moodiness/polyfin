package admin

import (
	"net/http"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

// An administrator lists a member's links for IPTV apps on their page and
// revokes one; a member can do neither for another user.
func TestAnAdministratorRevokesAUsersAppLinks(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10)
	administrator := api.signedIn("administrator", true)
	member := api.signedIn("member", false)
	settings := api.store.Settings()
	settings.IptvPlaylists = true
	if _, err := api.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	api.signedIn("owner", false)
	users, err := api.store.Users(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var ownerID accounts.ID
	for _, user := range users {
		if user.Name == "owner" {
			ownerID = user.ID
		}
	}
	if _, err := api.store.UpdateUser(t.Context(), ownerID, accounts.UserChanges{IptvPlaylists: new(true)}, nil); err != nil {
		t.Fatal(err)
	}
	link, _, err := api.store.CreateAppLink(t.Context(), ownerID, accounts.AppLinkIPTV, "Living room")
	if err != nil {
		t.Fatal(err)
	}
	listed := "/users/" + ownerID.String() + "/iptv-links"
	status, body, _ := administrator.call(http.MethodGet, listed, nil)
	if links, _ := body["links"].([]any); status != http.StatusOK || len(links) != 1 || links[0].(map[string]any)["name"] != "Living room" {
		t.Fatalf("the owner's links: %d %v", status, body)
	}
	if status, _, _ := member.call(http.MethodGet, listed, nil); status != http.StatusForbidden {
		t.Errorf("a member listing another user's links: %d", status)
	}
	revoke := "/iptv-links/" + link.ID.String()
	if status, _, _ := member.call(http.MethodDelete, revoke, nil); status != http.StatusForbidden {
		t.Errorf("a member revoking another user's link: %d", status)
	}
	if status, _, _ := administrator.call(http.MethodDelete, revoke, nil); status != http.StatusNoContent {
		t.Fatalf("the administrator's revocation: %d", status)
	}
	if status, _, _ := administrator.call(http.MethodDelete, revoke, nil); status != http.StatusNotFound {
		t.Errorf("a link revoked already: %d", status)
	}
	if _, body, _ := administrator.call(http.MethodGet, listed, nil); len(body["links"].([]any)) != 0 {
		t.Errorf("the owner's links once revoked: %v", body)
	}
}
