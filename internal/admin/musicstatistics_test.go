package admin

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/plays"
)

// A member reads their own music statistics, listens and CSV only,
// whatever user they name; an administrator reads everyone's, or one
// user's.
func TestMembersReadOnlyTheirOwnListens(t *testing.T) {
	t.Parallel()
	var history *plays.History
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		history = plays.NewHistory(deps.pool, o.Accounts.Settings, slog.New(slog.NewTextHandler(io.Discard, nil)))
		o.Plays = history
	})
	administrator := api.signedIn("admin", true)
	member := api.signedIn("member", false)
	users, err := api.store.Users(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]accounts.ID{}
	for _, u := range users {
		ids[u.Name] = u.ID
	}
	start := time.Now().Add(-2 * time.Hour)
	for i, who := range []string{"admin", "member"} {
		history.RecordListen(t.Context(), plays.Listen{User: ids[who], Song: accounts.ID{byte(i + 1)}, Name: "Song of " + who,
			AlbumID: accounts.ID{0x10, byte(i)}, Album: "Album of " + who, Artists: []plays.Artist{{ID: accounts.ID{0x20, byte(i)}, Name: "Artist of " + who}},
			App: "Web", Device: "Phone", Started: start, Ended: start.Add(4 * time.Minute), Played: time.Duration(i+1) * 2 * time.Minute})
	}

	other := "?user=" + ids["admin"].String()
	_, own, _ := member.call(http.MethodGet, "/account/statistics/music"+other, nil)
	songs, _ := own["songs"].([]any)
	if own["listens"] != float64(1) || own["played"] != float64(240) || len(songs) != 1 || songs[0].(map[string]any)["name"] != "Song of member" {
		t.Errorf("the member's music: %v", own)
	}
	_, page, _ := member.call(http.MethodGet, "/account/history/music"+other, nil)
	items, _ := page["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["song"].(map[string]any)["name"] != "Song of member" {
		t.Errorf("the member's listens: %v, want their song alone", page)
	}
	csv := download(t, member, "/account/history/export"+other)
	if !strings.Contains(csv, "Song of member") || strings.Contains(csv, "Song of admin") {
		t.Errorf("the member's CSV:\n%s\nwant their song alone", csv)
	}
	for _, path := range []string{"/statistics/music", "/history/music"} {
		if status, _, _ := member.call(http.MethodGet, path, nil); status != http.StatusForbidden {
			t.Errorf("a member reading %s: %d, want 403", path, status)
		}
	}

	_, all, _ := administrator.call(http.MethodGet, "/statistics/music?period=7d&timeZone=Europe/Paris", nil)
	if all["listens"] != float64(2) || all["played"] != float64(360) || len(all["users"].([]any)) != 2 || len(all["artists"].([]any)) != 2 {
		t.Errorf("everyone's music: %v", all)
	}
	_, one, _ := administrator.call(http.MethodGet, "/statistics/music?user="+ids["member"].String(), nil)
	if one["listens"] != float64(1) {
		t.Errorf("the member's music read by an administrator: %v", one)
	}
	_, everyone, _ := administrator.call(http.MethodGet, "/history/music?limit=1", nil)
	if items, _ := everyone["items"].([]any); len(items) != 1 || everyone["total"] != float64(2) {
		t.Errorf("everyone's listens, one a page: %v", everyone)
	}
	if csv := download(t, administrator, "/history/export"); !strings.Contains(csv, "Song of member") || !strings.Contains(csv, "Song of admin") {
		t.Errorf("everyone's CSV:\n%s\nwant both songs", csv)
	}
	if status, _, _ := administrator.call(http.MethodGet, "/statistics/music?timeZone=Nowhere/Else", nil); status != http.StatusBadRequest {
		t.Errorf("an unknown time zone: %d, want 400", status)
	}
}
