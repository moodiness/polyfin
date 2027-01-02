package admin

import (
	"context"
	"net/http"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/jellyfin"
	"github.com/moodiness/polyfin/internal/library"
)

type tvMenuVersions struct{ Versions }

func (tvMenuVersions) RecentTVTitles(_ context.Context, user accounts.User) ([]jellyfin.TVTitle, error) {
	if user.Name != "member" {
		return nil, nil
	}
	return []jellyfin.TVTitle{
		{Item: library.Item{ID: accounts.ID{1}, Kind: library.KindMovie, Name: "Same title"},
			Menu: jellyfin.VersionMenu{App: "Moonfin", Versions: 62, WithTracks: 28, Remembered: "first"}},
		{Item: library.Item{ID: accounts.ID{2}, Kind: library.KindMovie, Name: "Same title"},
			Menu: jellyfin.VersionMenu{App: "Moonfin", Versions: 28}},
	}, nil
}

func TestRecentTVTitlesKeepCopiesApartForTheSelectedViewer(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10, func(o *Options, _ testDeps) { o.Versions, o.Titles = tvMenuVersions{}, noTitles{} })
	admin := api.signedIn("root", true)
	member := api.signedIn("member", false)
	const path = "/titles/recent-tv"
	var rows []map[string]any
	if status := admin.raw(http.MethodGet, path, "", &rows); status != http.StatusOK || rows == nil || len(rows) != 0 {
		t.Fatalf("admin's recent titles: %d %+v", status, rows)
	}
	asMember := path + "?user=" + api.userID("member").String()
	if status, _, _ := member.call(http.MethodGet, asMember, nil); status != http.StatusForbidden {
		t.Fatalf("non-admin: %d", status)
	}
	if status := admin.raw(http.MethodGet, asMember, "", &rows); status != http.StatusOK || len(rows) != 2 {
		t.Fatalf("viewer's recent titles: %d %+v", status, rows)
	}
	for i, row := range rows {
		item, ok := row["item"].(map[string]any)
		if !ok || item["id"] != (accounts.ID{byte(i + 1)}).String() || row["app"] != "Moonfin" || len(row) != 5 {
			t.Fatalf("unexpected TV title: %+v", row)
		}
	}
	if rows[0]["versions"] != float64(62) || rows[0]["withTracks"] != float64(28) || rows[1]["versions"] != float64(28) {
		t.Fatalf("wrong counts: %+v", rows)
	}
}

func (tvMenuVersions) ExplainVersions(context.Context, accounts.User, accounts.ID) (jellyfin.VersionsExplanation, error) {
	return jellyfin.VersionsExplanation{Menus: []jellyfin.VersionMenu{
		{App: "Moonfin", Versions: 4, PreviousVersions: 12, Incomplete: true},
		{App: "Moonfin", Versions: 4, PreviousVersions: 12, Pending: true},
		{App: "Moonfin", Versions: 12, Playback: &jellyfin.PlaybackCounts{Versions: 58, WithTracks: 24}},
	}}, nil
}

func TestVersionsPageDistinguishesFailedAndPendingTVLookups(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 10, func(o *Options, _ testDeps) { o.Versions, o.Titles = tvMenuVersions{}, noTitles{} })
	admin := api.signedIn("root", true)
	path := "/titles/" + accounts.ID{1}.String() + "/versions"
	var page struct {
		Menus []map[string]any `json:"menus"`
	}
	if status := admin.raw(http.MethodGet, path, "", &page); status != http.StatusOK || len(page.Menus) != 3 {
		t.Fatalf("versions: %d %+v", status, page)
	}
	failed, pending, ready := page.Menus[0], page.Menus[1], page.Menus[2]
	counts, ok := ready["playback"].(map[string]any)
	if !ok || len(counts) != 2 || counts["versions"] != float64(58) || counts["withTracks"] != float64(24) || failed["playback"] != nil {
		t.Fatalf("playback counts: %+v", page.Menus)
	}
	if failed["incomplete"] != true || failed["pending"] != false || failed["previousVersions"] != float64(12) ||
		pending["incomplete"] != nil || pending["pending"] != true || ready["incomplete"] != nil || ready["pending"] != false {
		t.Fatalf("TV lookup states: %+v", page.Menus)
	}
}
