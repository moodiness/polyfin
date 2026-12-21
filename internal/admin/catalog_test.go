package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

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

func TestAccountCatalogFlushesTitlesBeforeAvailability(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	api := newTestAPI(t, 10, func(o *Options, _ testDeps) {
		o.Catalog = func(ctx context.Context, user accounts.User, q jellyfin.CatalogQuery) (jellyfin.CatalogPage, error) {
			page := jellyfin.CatalogPage{Items: []jellyfin.CatalogTitle{{Name: user.Name, State: "checking"}}}
			if q.Progress == nil {
				return page, library.ErrNotFound
			}
			if err := q.Progress(page); err != nil {
				return page, err
			}
			select {
			case <-release:
				page.Items[0].State = "available"
				return page, nil
			case <-ctx.Done():
				return page, ctx.Err()
			}
		}
	})
	b := api.signedIn("Alex", false)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", api.url+"/admin/api/account/catalog?search=test", nil)
	req.Header.Set("Accept", "application/x-ndjson")
	res, err := b.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/x-ndjson" || !strings.Contains(res.Header.Get("Cache-Control"), "no-store") {
		t.Fatalf("headers %d %v", res.StatusCode, res.Header)
	}
	d := json.NewDecoder(res.Body)
	for i, state := range []string{"checking", "available"} {
		var frame struct {
			jellyfin.CatalogPage
			Done bool
		}
		if err := d.Decode(&frame); err != nil || len(frame.Items) != 1 || frame.Items[0].State != state || frame.Items[0].Name != "Alex" || frame.Done != (i == 1) {
			t.Fatalf("frame %+v: %v", frame, err)
		}
		if i == 0 {
			close(release)
		}
	}
}
