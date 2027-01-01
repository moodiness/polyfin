package admin

import (
	"context"
	"net/http"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/jellyfin"
)

type tvMenuVersions struct{ Versions }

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
