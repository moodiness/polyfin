package admin

import (
	"net/http"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

// A member allowed the Stremio addon makes a link under My account, given
// its manifest's address once, and the stremio:// address that installs
// it when the server's public address is https://; its links are apart
// from the playlists', and an administrator revokes them on the member's
// page.
func TestStremioLinksAreMadeAndRevoked(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10)
	administrator := api.signedIn("administrator", true)
	member := api.signedIn("member", false)
	if status, _, _ := member.call(http.MethodPost, "/account/stremio-links", map[string]any{"name": "Phone"}); status != http.StatusForbidden {
		t.Errorf("a link while the addon is off: %d", status)
	}
	settings := api.store.Settings()
	settings.StremioAddon, settings.PublicAddress = true, "https://media.example.org"
	if _, err := api.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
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
	if _, err := api.store.UpdateUser(t.Context(), memberID, accounts.UserChanges{StremioAddon: new(true)}, nil); err != nil {
		t.Fatal(err)
	}
	status, made, _ := member.call(http.MethodPost, "/account/stremio-links", map[string]any{"name": "Phone"})
	token, _ := made["token"].(string)
	manifest, _ := made["manifestUrl"].(string)
	install, _ := made["installUrl"].(string)
	if status != http.StatusCreated || token == "" || manifest != "https://media.example.org/stremio/"+token+"/manifest.json" ||
		install != "stremio://media.example.org/stremio/"+token+"/manifest.json" {
		t.Fatalf("the link made: %d %v", status, made)
	}
	// Nuvio apps install the addon at its address for them, and import its
	// collections beside it.
	if made["nuvioManifestUrl"] != "https://media.example.org/stremio/"+token+"/nuvio/manifest.json" ||
		made["nuvioInstallUrl"] != "nuvio://media.example.org/stremio/"+token+"/nuvio/manifest.json" ||
		made["nuvioCollectionsUrl"] != "https://media.example.org/stremio/"+token+"/nuvio-collections.json" {
		t.Errorf("the link's addresses for Nuvio apps: %v", made)
	}
	if _, listed, _ := member.call(http.MethodGet, "/account/stremio-links", nil); listed["allowed"] != true || len(listed["links"].([]any)) != 1 {
		t.Errorf("the member's links: %v", listed)
	}
	if _, listed, _ := member.call(http.MethodGet, "/account/iptv-links", nil); len(listed["links"].([]any)) != 0 {
		t.Errorf("the member's playlist links: %v", listed)
	}
	id, _ := made["id"].(string)
	if status, _, _ := administrator.call(http.MethodDelete, "/iptv-links/"+id, nil); status != http.StatusNotFound {
		t.Errorf("revoked as a playlist link: %d", status)
	}
	if status, _, _ := member.call(http.MethodDelete, "/stremio-links/"+id, nil); status != http.StatusForbidden {
		t.Errorf("a member revoking through the administrators' route: %d", status)
	}
	if status, _, _ := administrator.call(http.MethodDelete, "/stremio-links/"+id, nil); status != http.StatusNoContent {
		t.Fatalf("the administrator's revocation: %d", status)
	}
	if _, listed, _ := administrator.call(http.MethodGet, "/users/"+memberID.String()+"/stremio-links", nil); len(listed["links"].([]any)) != 0 {
		t.Errorf("the member's links once revoked: %v", listed)
	}

	// An http:// public address has no stremio:// address: Stremio apps
	// install over HTTPS only, but on the device they run on.
	settings.PublicAddress = "http://192.168.1.20:8096"
	if _, err := api.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	_, made, _ = member.call(http.MethodPost, "/account/stremio-links", map[string]any{"name": "Tablet"})
	if manifest, _ := made["manifestUrl"].(string); !strings.HasPrefix(manifest, "http://192.168.1.20:8096/stremio/") || made["installUrl"] != nil ||
		made["nuvioInstallUrl"] != nil {
		t.Errorf("a link over http://: %v", made)
	}
}
