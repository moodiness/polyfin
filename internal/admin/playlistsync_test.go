package admin

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const morningID = "51d15572-0000-4000-8000-000000000001"

// The public list disappears at the first sync and comes back with a new track.
type morningPlaylist struct{ reads atomic.Int32 }

func (p *morningPlaylist) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := http.StatusOK, "{}"
	switch r.URL.Path {
	case "/1/user/alex/playlists":
		body = `{"playlists":[{"playlist":{"title":"Morning","identifier":"` + morningID + `","creator":"alex"}}]}`
	case "/1/user/alex/playlists/createdfor":
	case "/1/playlist/" + morningID:
		switch p.reads.Add(1) {
		case 1:
			body = `{"playlist":{"title":"Morning","track":[{"title":"First"}]}}`
		case 2:
			status = http.StatusNotFound
		default:
			body = `{"playlist":{"title":"Morning","track":[{"title":"First"},{"title":"Second"}]}}`
		}
	default:
		status = http.StatusServiceUnavailable
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// An administrator starts an import for a listener. The listener saves
// it and can sync it again after a failed attempt, even with follow off.
func TestPlaylistImportCanBeSyncedAfterItsSourceReturns(t *testing.T) {
	t.Parallel()
	api := newPlaylistImportsAPI(t, &http.Client{Transport: &morningPlaylist{}}, nil)
	root, alex, sam := api.signedIn("root", true), api.signedIn("alex", false), api.signedIn("sam", false)
	const base = "/account/playlist-imports"
	call := func(b browser, method, suffix string, body any, want int) map[string]any {
		t.Helper()
		status, result, _ := b.call(method, base+suffix, body)
		if status != want {
			t.Fatalf("%s %s: %d %v, want %d", method, suffix, status, result, want)
		}
		return result
	}
	list := call(root, "GET", "/listenbrainz/alex", nil, http.StatusOK)["playlists"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["ref"] != morningID || list[0].(map[string]any)["kind"] != "own" {
		t.Fatalf("public playlists: %v", list)
	}
	_, session, _ := alex.call(http.MethodGet, "/session", nil)
	id := session["user"].(map[string]any)["id"].(string)
	source := map[string]string{"source": "listenbrainz", "ref": morningID, "userId": id}
	call(sam, "POST", "", source, http.StatusForbidden)
	started := call(root, "POST", "", source, http.StatusCreated)
	if started["userId"] != id || started["startedBy"].(map[string]any)["name"] != "root" {
		t.Fatalf("owner and importer: %v", started)
	}
	path := "/" + started["id"].(string)
	wait := func(state string) map[string]any {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			page := call(alex, "GET", path, nil, http.StatusOK)
			imp := page["import"].(map[string]any)
			if imp["state"] == state && imp["syncing"] == false {
				return imp
			}
			if imp["state"] == "failed" || time.Now().After(deadline) {
				t.Fatalf("waiting for %s: %v", state, imp)
			}
		}
	}
	wait("ready")
	call(alex, "POST", path+"/sync", nil, http.StatusConflict)
	saved := call(alex, "POST", path+"/save", map[string]string{"name": "Morning", "follow": "daily"}, http.StatusOK)
	if saved["nextSyncAt"] == nil || saved["playlistId"] == nil {
		t.Fatalf("saved: %v", saved)
	}
	call(sam, "POST", path+"/sync", nil, http.StatusNotFound)
	call(alex, "POST", path+"/sync", nil, http.StatusAccepted)
	failed := wait("saved")
	if failed["syncProblem"] != "playlist_gone" || failed["total"] != float64(1) || failed["playlistId"] != saved["playlistId"] {
		t.Fatalf("failed sync: %v", failed)
	}
	off := call(alex, "PUT", path+"/follow", map[string]string{"follow": ""}, http.StatusOK)
	if off["nextSyncAt"] != nil || off["follow"] != "" {
		t.Fatalf("stopped following: %v", off)
	}
	call(alex, "POST", path+"/sync", nil, http.StatusAccepted)
	retried := wait("saved")
	if retried["syncProblem"] != nil || retried["total"] != float64(2) || retried["nextSyncAt"] != nil || retried["playlistId"] != saved["playlistId"] {
		t.Fatalf("manual sync: %v", retried)
	}
}

// The picker can recover from a missing connection, a cancelled sign-in,
// or a source failure without leaving a pending import.
func TestUnavailablePlaylistSourcesLeaveNoImport(t *testing.T) {
	t.Parallel()
	api := newPlaylistImportsAPI(t, &http.Client{Transport: &morningPlaylist{}}, nil)
	b := api.signedIn("alex", false)
	const base = "/account/playlist-imports"
	for _, tc := range []struct {
		method, suffix string
		body           map[string]string
		status         int
		problem        string
	}{
		{"GET", "/listenbrainz/offline", nil, http.StatusBadGateway, "source_unreachable"},
		{"POST", "", map[string]string{"source": "lastfm", "ref": "alex"}, http.StatusBadRequest, "source_no_key"},
		{"POST", "", map[string]string{"source": "listenbrainz", "ref": "missing"}, http.StatusBadRequest, "source_not_found"},
		{"POST", "/spotify/sign-in", map[string]string{"redirect": "http://music.example/admin/me/account/spotify"}, http.StatusBadRequest, "invalid_redirect"},
		{"POST", "/spotify/code", map[string]string{"state": "cancelled"}, http.StatusBadRequest, "invalid_code"},
		{"DELETE", "/spotify", nil, http.StatusNoContent, ""},
		{"GET", "/spotify/playlists", nil, http.StatusBadRequest, "source_not_connected"},
		{"POST", "", map[string]string{"source": "spotify", "ref": "liked"}, http.StatusBadRequest, "source_not_connected"},
	} {
		status, result, _ := b.call(tc.method, base+tc.suffix, tc.body)
		if status != tc.status || tc.problem != "" && result["error"] != tc.problem {
			t.Errorf("%s %s %v: %d %v, want %d %s", tc.method, tc.suffix, tc.body, status, result, tc.status, tc.problem)
		}
	}
	status, result, _ := b.call(http.MethodGet, base, nil)
	if status != http.StatusOK || len(result["imports"].([]any)) != 0 || len(result["playlists"].([]any)) != 0 {
		t.Errorf("after failed imports: %d %v", status, result)
	}
}
