package admin

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/webdav"

	"github.com/moodiness/polyfin/internal/localfiles"
)

// A scan already reading a video must not store it after the administrator
// removes their folder. A member trying to remove it as their own addon
// must leave the scan alone.
func TestFolderRemovalStopsAnActiveScan(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	files := &webdav.Handler{FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()}
	started, resume := make(chan struct{}), make(chan struct{})
	reading := sync.OnceFunc(func() { close(started) })
	share := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/Holiday.mkv" {
			reading()
			select {
			case <-resume:
			case <-r.Context().Done():
				return
			}
		}
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(share.Close)
	api, folders := newFolderAPI(t, nil)
	folders.UseTools("ffprobe-not-installed", "ffmpeg-not-installed")
	release := sync.OnceFunc(func() { close(resume) })
	t.Cleanup(release)
	admin, viewer := api.signedIn("root", true), api.signedIn("viewer", false)
	folder, err := folders.Add(t.Context(), localfiles.NewFolder{Name: "Videos", Path: share.URL + "/", Kind: localfiles.KindHomeVideos})
	if err != nil {
		t.Fatal(err)
	}
	if err := folders.Scan(t.Context(), folder.ID); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "Holiday.mkv")
	if err := os.WriteFile(path, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	scanned := make(chan error, 1)
	go func() { scanned <- folders.Scan(t.Context(), folder.ID) }()
	select {
	case <-started:
	case err := <-scanned:
		t.Fatalf("no file read: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("the scan did not start reading the video")
	}
	id := folder.ID.String()
	hidden := expectRequest(t, viewer, http.MethodDelete, "/scopes/me/addons/"+id, nil, http.StatusNotFound)
	if f, err := folders.Folder(t.Context(), folder.ID); err != nil || !f.Scanning {
		t.Fatalf("scan after a refused removal: %v %v", f.Scanning, err)
	}
	expectRequest(t, admin, http.MethodDelete, "/scopes/shared/addons/"+id, nil, http.StatusNoContent)
	release()
	if err := <-scanned; err != nil {
		t.Fatalf("scan of the removed folder: %v", err)
	}
	gone := expectRequest(t, admin, http.MethodDelete, "/scopes/shared/addons/"+id, nil, http.StatusNotFound)
	if hidden["error"] != "not_found" || gone["error"] != hidden["error"] {
		t.Errorf("removing a folder outside the scope or already removed: %v %v", hidden, gone)
	}
	// A tab left open must neither list the former folder's files nor
	// start another scan.
	base := "/scopes/shared/folders/" + id
	expectRequest(t, admin, http.MethodPost, base+"/scan", nil, http.StatusNotFound)
	for _, suffix := range []string{"/unmatched", "/looser", "/shows", "/unlisted"} {
		expectRequest(t, admin, http.MethodGet, base+suffix, nil, http.StatusNotFound)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "video" {
		t.Fatalf("file after removing the folder: %q %v", data, err)
	}
}
