package admin

import (
	"log/slog"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/playlistimport"
	"github.com/moodiness/polyfin/internal/playlists"
)

// My account › Playlists lists the user's own playlists and deletes
// them; a playlist of another user's is not deleted so.
func TestOwnPlaylistsAreDeletedFromMyAccount(t *testing.T) {
	t.Parallel()
	var pool *pgxpool.Pool
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		pool = deps.pool
		imports := playlistimport.New(playlistimport.Options{DB: deps.pool, Playlists: playlists.New(deps.pool), Accounts: o.Accounts,
			Logger: slog.New(slog.DiscardHandler), Version: "test"})
		t.Cleanup(imports.Close)
		o.PlaylistImports = imports
	})
	alex, sam := api.signedIn("alex", false), api.signedIn("sam", false)
	ctx := t.Context()
	var owner accounts.ID
	if err := pool.QueryRow(ctx, "SELECT id FROM users WHERE name = 'alex'").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	lists := playlists.New(pool)
	mine, err := lists.Create(ctx, playlists.Draft{Owner: owner, Name: "Made by hand", Items: []accounts.ID{{1}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lists.Create(ctx, playlists.Draft{Owner: owner, Name: "Another"}); err != nil {
		t.Fatal(err)
	}

	listed := func(b browser) []any {
		t.Helper()
		status, body, _ := b.call(http.MethodGet, "/account/playlist-imports", nil)
		if status != http.StatusOK {
			t.Fatalf("%d %v", status, body)
		}
		own, _ := body["playlists"].([]any)
		return own
	}
	own := listed(alex)
	if len(own) != 2 {
		t.Fatalf("alex's playlists %v", own)
	}
	if p := own[1].(map[string]any); p["id"] != mine.String() || p["name"] != "Made by hand" || p["hasEntries"] != true || p["createdAt"] == nil {
		t.Errorf("listed %v", p)
	}
	if own := listed(sam); len(own) != 0 {
		t.Errorf("sam lists %v", own)
	}
	if status, body, _ := sam.call(http.MethodDelete, "/account/playlists/"+mine.String(), nil); status != http.StatusNotFound {
		t.Errorf("another user's delete: %d %v", status, body)
	}
	if status, body, _ := alex.call(http.MethodDelete, "/account/playlists/"+mine.String(), nil); status != http.StatusNoContent {
		t.Fatalf("delete: %d %v", status, body)
	}
	if own := listed(alex); len(own) != 1 {
		t.Errorf("left %v", own)
	}
	if status, _, _ := alex.call(http.MethodDelete, "/account/playlists/"+mine.String(), nil); status != http.StatusNotFound {
		t.Errorf("deleted twice: %d", status)
	}
}
