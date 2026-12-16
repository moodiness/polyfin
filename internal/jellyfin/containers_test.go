package jellyfin

import (
	"net/http"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

// A collection or a playlist none of whose titles a user may see is
// hidden from them, whatever hides the titles; one without titles still
// shows. Listings count and page what they show, its own pages answer as
// missing, and a listing's rating filter reaches the titles inside.
func TestContainersWithoutVisibleTitlesAreHidden(t *testing.T) {
	t.Parallel()
	e := newEdited(t)
	e.user("curator", func(c *accounts.UserChanges) { c.IsAdministrator, c.CollectionManagement = new(true), new(true) })
	curator := e.signIn("curator", "tv")
	restricted := e.ids["Restricted"]
	adults := e.createCollection(t, curator, "name=Adults&ids="+restricted)
	mixed := e.createCollection(t, curator, "name=Mixed&ids="+e.ids["Allowed"]+","+restricted)
	e.createCollection(t, curator, "name=Empty")
	adultList := e.createPlaylist(t, curator, map[string]any{"Name": "Late", "Ids": []string{restricted}, "IsPublic": true})
	mixedList := e.createPlaylist(t, curator, map[string]any{"Name": "Mix", "Ids": []string{e.ids["Allowed"], restricted}, "IsPublic": true})
	names := func(token, path string) ([]string, int) {
		t.Helper()
		return e.filtered(t, token, path)
	}
	collections := "/Items?includeItemTypes=BoxSet&Recursive=true"
	if got, total := names(e.member, collections); !slices.Equal(got, []string{"Adults", "Empty", "Mixed"}) || total != 3 {
		t.Errorf("the member's collections: %v, counted %d", got, total)
	}
	if got, total := names(e.child, collections); !slices.Equal(got, []string{"Empty", "Mixed"}) || total != 2 {
		t.Errorf("the child's collections: %v, counted %d", got, total)
	}
	var page QueryResult
	e.get(t, collections+"&SortBy=SortName&StartIndex=1&Limit=1", e.child, &page)
	if len(page.Items) != 1 || page.Items[0].Name != "Mixed" || page.TotalRecordCount != 2 {
		t.Errorf("the child's second collection: %v, counted %d", itemNames(page.Items), page.TotalRecordCount)
	}
	// The highest rating an app asks hides them from anyone.
	if got, total := names(e.member, collections+"&maxOfficialRating=G"); !slices.Equal(got, []string{"Empty"}) || total != 1 {
		t.Errorf("under G: %v, counted %d", got, total)
	}
	// It reaches the titles of a collection and of a playlist.
	if got, total := names(e.member, "/Items?ParentId="+mixed+"&maxOfficialRating=PG-13"); !slices.Equal(got, []string{"Allowed"}) || total != 1 {
		t.Errorf("the mixed collection under PG-13: %v, counted %d", got, total)
	}
	if got, total := names(e.member, "/Items?ParentId="+mixedList+"&maxOfficialRating=PG-13"); !slices.Equal(got, []string{"Allowed"}) || total != 1 {
		t.Errorf("the mixed playlist under PG-13: %v, counted %d", got, total)
	}
	playlistsAsked := "/Items?includeItemTypes=Playlist&Recursive=true"
	if got, total := names(e.child, playlistsAsked); !slices.Contains(got, "Mix") || slices.Contains(got, "Late") || total != len(got) {
		t.Errorf("the child's playlists: %v, counted %d", got, total)
	}
	if got, _ := names(e.member, playlistsAsked); !slices.Contains(got, "Late") {
		t.Errorf("the member's playlists: %v", got)
	}
	for _, id := range []string{adults, adultList} {
		if status, _ := e.item(t, e.child, e.childID, id); status != http.StatusNotFound {
			t.Errorf("the child's page of %s: %d", id, status)
		}
		if status, _ := e.item(t, e.member, e.memberID, id); status != http.StatusOK {
			t.Errorf("the member's page of %s: %d", id, status)
		}
		e.expectStatus(t, http.StatusNotFound, http.MethodGet, "/Items?ParentId="+id, e.child, nil)
	}
	e.expectStatus(t, http.StatusNotFound, http.MethodGet, "/Playlists/"+adultList+"/Items", e.child, nil)
}

// A playlist's description, GET /Playlists/{id}, keeps to what its viewer
// is shown: the titles within their reach, missing when it holds none of
// them, and of its users all of them to its owner only, their own share
// to anyone else. A title its owner hid stays in their watchlist's.
func TestAPlaylistsDescriptionKeepsToWhatItsViewerIsShown(t *testing.T) {
	t.Parallel()
	e := newEdited(t)
	e.user("curator", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	curator := e.signIn("curator", "tv")
	allowed, restricted := e.ids["Allowed"], e.ids["Restricted"]
	adultList := e.createPlaylist(t, curator, map[string]any{"Name": "Late", "Ids": []string{restricted}, "IsPublic": true})
	mixedList := e.createPlaylist(t, curator, map[string]any{"Name": "Mix", "Ids": []string{allowed, restricted}, "IsPublic": true,
		"Users": []map[string]any{{"UserId": e.memberID, "CanEdit": true}, {"UserId": e.childID, "CanEdit": false}}})
	describe := func(token, id string) PlaylistDto {
		t.Helper()
		var dto PlaylistDto
		if status := e.get(t, "/Playlists/"+id, token, &dto); status != http.StatusOK {
			t.Fatalf("GET /Playlists/%s: %d", id, status)
		}
		return dto
	}
	if got := describe(e.member, mixedList).ItemIds; !slices.Equal(got, []string{allowed, restricted}) {
		t.Errorf("the member's titles: %v", got)
	}
	if got := describe(e.child, mixedList).ItemIds; !slices.Equal(got, []string{allowed}) {
		t.Errorf("the child's titles: %v", got)
	}
	e.expectStatus(t, http.StatusNotFound, http.MethodGet, "/Playlists/"+adultList, e.child, nil)
	if got := describe(e.member, adultList).ItemIds; !slices.Equal(got, []string{restricted}) {
		t.Errorf("the member's titles of the late playlist: %v", got)
	}

	memberShare := PlaylistUserPermissions{UserId: e.memberID, CanEdit: true}
	childShare := PlaylistUserPermissions{UserId: e.childID, CanEdit: false}
	if got := describe(curator, mixedList).Shares; len(got) != 2 || !slices.Contains(got, memberShare) || !slices.Contains(got, childShare) {
		t.Errorf("the owner's shares: %+v", got)
	}
	for _, viewer := range []struct {
		name, token string
		want        []PlaylistUserPermissions
	}{
		{"the member, who may edit it", e.member, []PlaylistUserPermissions{memberShare}},
		{"the child, who may not", e.child, []PlaylistUserPermissions{childShare}},
		{"the administrator, who sees it open", e.admin, []PlaylistUserPermissions{}},
	} {
		if got := describe(viewer.token, mixedList).Shares; got == nil || !slices.Equal(got, viewer.want) {
			t.Errorf("%s's shares: %+v, want %+v", viewer.name, got, viewer.want)
		}
	}

	// The member hides a title of their watchlist: it still holds it.
	for _, path := range []string{"/Polyfin/UserItems/" + allowed + "/Watchlist", "/Polyfin/UserItems/" + allowed + "/Hidden"} {
		e.expectStatus(t, http.StatusNoContent, http.MethodPost, path, e.member, nil)
	}
	var held WatchlistDto
	if e.get(t, "/Polyfin/UserItems/Watchlist", e.member, &held); held.PlaylistId == "" {
		t.Fatal("no watchlist")
	}
	if got := describe(e.member, held.PlaylistId).ItemIds; !slices.Equal(got, []string{allowed}) {
		t.Errorf("the member's watchlist, its title hidden: %v", got)
	}
}

// A user a playlist is shared with to edit neither opens it nor shares it,
// answered 403, and their list of users, which names their own share
// alone as the playlist's description tells them, leaves the others'.
func TestAPlaylistsEditorNeitherOpensNorSharesIt(t *testing.T) {
	t.Parallel()
	e := newEdited(t)
	e.user("curator", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	curator := e.signIn("curator", "tv")
	id := e.createPlaylist(t, curator, map[string]any{"Name": "Mix", "Ids": []string{e.ids["Allowed"]},
		"Users": []map[string]any{{"UserId": e.memberID, "CanEdit": true}, {"UserId": e.childID, "CanEdit": false}}})
	e.expectStatus(t, http.StatusForbidden, http.MethodPost, "/Playlists/"+id, e.member, map[string]any{"IsPublic": true})
	e.expectStatus(t, http.StatusForbidden, http.MethodPost, "/Playlists/"+id, e.member,
		map[string]any{"Users": []map[string]any{{"UserId": e.memberID, "CanEdit": true}, {"UserId": e.childID, "CanEdit": true}}})
	e.expectStatus(t, http.StatusNoContent, http.MethodPost, "/Playlists/"+id, e.member,
		map[string]any{"Name": "Renamed", "Users": []map[string]any{{"UserId": e.memberID, "CanEdit": true}}})
	var users []PlaylistUserPermissions
	if status := e.get(t, "/Playlists/"+id+"/Users", curator, &users); status != http.StatusOK || len(users) != 2 {
		t.Errorf("the playlist's users once the member changed it: %d %+v", status, users)
	}
}
