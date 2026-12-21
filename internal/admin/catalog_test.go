package admin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/jellyfin"
	"github.com/moodiness/polyfin/internal/library"
)

func TestAccountCatalogUsesOnlyTheSignedInProfile(t *testing.T) {
	t.Parallel()
	id := accounts.ID{1}
	api := newTestAPI(t, 10, func(o *Options, _ testDeps) {
		o.Catalog = func(_ context.Context, user accounts.User, q jellyfin.CatalogQuery) (jellyfin.CatalogPage, error) {
			if user.Name != "Alex" {
				return jellyfin.CatalogPage{}, library.ErrNotFound
			}
			item := jellyfin.CatalogTitle{Name: q.Search}
			if q.Series == id && q.Season != nil && *q.Season == 0 && q.Page == 2 {
				item.Name = "Specials"
			}
			return jellyfin.CatalogPage{Items: []jellyfin.CatalogTitle{item}}, nil
		}
	})
	const path = "/account/catalog"
	expectRequest(t, api.browser(), "GET", path, nil, 401)
	alex := api.signedIn("Alex", false)
	other := api.signedIn("Taylor", false)
	episode := "?series=" + id.String() + "&season=0&page=2"
	expectRequest(t, other, "GET", path+episode, nil, 404)
	for query, want := range map[string]string{"?search=+Porte+": "Porte", episode: "Specials"} {
		status, body, headers := fetchExport(t, alex, path+query)
		var page jellyfin.CatalogPage
		if status != 200 || !strings.Contains(headers.Header.Get("Cache-Control"), "no-store") || json.Unmarshal(body, &page) != nil || len(page.Items) != 1 || page.Items[0].Name != want {
			t.Fatalf("%s returned %d %s", query, status, body)
		}
	}
	for _, query := range []string{"?userId=1", "?season=2", "?page=2", "?search=%20", "?search=a&search=b", "?search=" + strings.Repeat("ü", 201), "?search=a&season=1", "?library=no", "?library=" + (accounts.ID{}).String(), episode + "&search=o", episode + "&library=" + id.String(), "?search=test&page=-1", "?search=test&page=1000001"} {
		expectRequest(t, alex, "GET", path+query, nil, 400)
	}
}
