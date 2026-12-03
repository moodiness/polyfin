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

// A member makes an app password for a Subsonic app while the server and
// their account allow it: the answer gives its password once, with the
// user name to sign in with and the server's address. Their passwords
// are listed apart from their IPTV links, and revoked by them or by an
// administrator, but by no other member.
func TestAppPasswordsAreMadeListedAndRevoked(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10)
	administrator := api.signedIn("administrator", true)
	member := api.signedIn("member", false)
	other := api.signedIn("other", false)
	users, err := api.store.Users(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var memberID accounts.ID
	for _, user := range users {
		if user.Name == "member" {
			memberID = user.ID
		}
	}
	if _, err := api.store.UpdateUser(t.Context(), memberID, accounts.UserChanges{SubsonicApps: new(true), IptvPlaylists: new(true)}, nil); err != nil {
		t.Fatal(err)
	}

	// The server does not allow them yet.
	status, body, _ := member.call(http.MethodGet, "/account/app-passwords", nil)
	if status != http.StatusOK || body["allowed"] != false {
		t.Errorf("app passwords while the server does not allow them: %d %v", status, body)
	}
	if status, body, _ := member.call(http.MethodPost, "/account/app-passwords", map[string]any{"name": "Car"}); status != http.StatusForbidden ||
		body["error"] != "app_links_off" {
		t.Errorf("an app password while the server does not allow them: %d %v", status, body)
	}
	settings := api.store.Settings()
	settings.SubsonicApps, settings.IptvPlaylists, settings.PublicAddress = true, true, "https://media.example.test"
	if _, err := api.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}

	if status, _, _ := other.call(http.MethodPost, "/account/app-passwords", map[string]any{"name": "Car"}); status != http.StatusForbidden {
		t.Errorf("an app password for a user not allowed them: %d", status)
	}
	if status, _, _ := member.call(http.MethodPost, "/account/app-passwords", map[string]any{"name": ""}); status != http.StatusBadRequest {
		t.Errorf("an app password without a name: %d", status)
	}
	status, made, _ := member.call(http.MethodPost, "/account/app-passwords", map[string]any{"name": "Car"})
	if status != http.StatusCreated || made["name"] != "Car" || made["userName"] != "member" || made["serverUrl"] != "https://media.example.test" ||
		made["token"] == "" || made["playlistUrl"] != nil {
		t.Fatalf("an app password made: %d %v", status, made)
	}
	stored, err := api.store.AppLinks(t.Context(), memberID, accounts.AppLinkSubsonic)
	if err != nil || len(stored) != 1 {
		t.Fatalf("app passwords kept: %v %v", stored, err)
	}
	if _, _, err := api.store.CreateAppLink(t.Context(), memberID, accounts.AppLinkIPTV, "Living room"); err != nil {
		t.Fatal(err)
	}
	status, body, _ = member.call(http.MethodGet, "/account/app-passwords", nil)
	if links, _ := body["links"].([]any); status != http.StatusOK || body["allowed"] != true || len(links) != 1 ||
		links[0].(map[string]any)["name"] != "Car" || links[0].(map[string]any)["token"] != nil {
		t.Errorf("the member's app passwords: %d %v", status, body)
	}
	if _, body, _ := member.call(http.MethodGet, "/account/iptv-links", nil); len(body["links"].([]any)) != 1 {
		t.Errorf("the member's IPTV links beside an app password: %v", body)
	}
	id := made["id"].(string)
	if status, _, _ := member.call(http.MethodDelete, "/account/iptv-links/"+id, nil); status != http.StatusNotFound {
		t.Errorf("an app password revoked as an IPTV link: %d", status)
	}
	if status, _, _ := other.call(http.MethodDelete, "/account/app-passwords/"+id, nil); status != http.StatusNotFound {
		t.Errorf("another member revoking an app password: %d", status)
	}
	if status, _, _ := other.call(http.MethodDelete, "/app-passwords/"+id, nil); status != http.StatusForbidden {
		t.Errorf("another member revoking an app password as an administrator: %d", status)
	}

	// The administrator lists and revokes it.
	listed := "/users/" + memberID.String() + "/app-passwords"
	if status, body, _ := administrator.call(http.MethodGet, listed, nil); status != http.StatusOK || len(body["links"].([]any)) != 1 {
		t.Errorf("the member's app passwords, for an administrator: %d %v", status, body)
	}
	if status, _, _ := administrator.call(http.MethodDelete, "/app-passwords/"+id, nil); status != http.StatusNoContent {
		t.Fatalf("the administrator's revocation: %d", status)
	}
	if _, body, _ := member.call(http.MethodGet, "/account/app-passwords", nil); len(body["links"].([]any)) != 0 {
		t.Errorf("app passwords once revoked: %v", body)
	}
	status, made, _ = member.call(http.MethodPost, "/account/app-passwords", map[string]any{"name": "Phone"})
	if status != http.StatusCreated {
		t.Fatalf("a second app password: %d", status)
	}
	if status, _, _ := member.call(http.MethodDelete, "/account/app-passwords/"+made["id"].(string), nil); status != http.StatusNoContent {
		t.Errorf("the member revoking their own: %d", status)
	}
}
