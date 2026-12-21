package library

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// Measure only the records made from an existing episode order. The
// three cases match a series preview, a page and the full series.
func BenchmarkCatalogSelection(b *testing.B) {
	list := &outlinedEpisodes{meta: stremio.Meta{ID: "tt100", Type: "series", Name: "Show"}}
	for n := range 1200 {
		id := fmt.Sprintf("tt100:1:%04d", n+1)
		list.aired = append(list.aired, n)
		list.meta.Videos = append(list.meta.Videos, stremio.Video{ID: id, Season: 1, Episode: stremio.Number(n + 1)})
		list.outlines = append(list.outlines, EpisodeOutline{ID: itemID(episodeKey(id))})
	}
	list.shown = list.meta
	for _, size := range []int{3, 12, len(list.aired)} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			keep := make(map[accounts.ID]bool, size)
			for i := range size {
				keep[list.outlines[i].ID] = true
			}
			b.ReportAllocs()
			for b.Loop() {
				if got := len(list.records(keep)); got != size+1 {
					b.Fatalf("got %d records for one season and %d episodes", got, size)
				}
			}
		})
	}
}

func TestAvailabilityTitlesKeepPlayableCopiesAndHideOnlyForThisUser(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	shelf := []stremio.Meta{{ID: "polyfin-plain:lantern", Type: "movie", Name: "Lantern Bay", Year: "2001", ImdbID: "tt0000101"}}
	e := newScopeEnv(t, []map[string]any{xtreamMovie(1, "Ridge", 0, "1")}, shelf, nil)
	remote := searchAddon("remote", "Remote", false)
	remote.catalogs["movie/remote_search"] = []stremio.Meta{{ID: "tt0000101", Type: "movie", Name: "Lantern Bay", ReleaseInfo: "2001"}}
	e.install(addons.Shared(), remote)
	find := func(user accounts.User) []Item {
		t.Helper()
		page, err := e.service.AvailabilityTitles(ctx, user, "lantern", accounts.ID{}, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		return page.Items
	}
	all := find(e.member)
	if len(all) != 2 || all[0].ID == all[1].ID || !slices.Equal(CatalogGroups(all), []int{0, 0}) {
		t.Fatalf("expected two IDs for one movie, got %d titles in groups %v", len(all), CatalogGroups(all))
	}
	if err := e.service.userData.Hide(ctx, e.member.ID, all[0].ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := find(e.member); len(got) != 1 || got[0].ID != all[1].ID {
		t.Fatalf("hidden copy changed the other result, got %d titles", len(got))
	}
	if got := find(e.admin); len(got) != 2 {
		t.Fatalf("another profile lost a copy, got %d", len(got))
	}
}

func TestCatalogEpisodesOnlyStoreTheSelection(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	e := newEnv(t)
	preview := stremio.Meta{ID: "tt100", Type: "series", Name: "Show"}
	show := preview
	for n := 1; n <= 1200; n++ {
		show.Videos = append(show.Videos, stremio.Video{ID: fmt.Sprintf("tt100:1:%d", n), Season: 1, Episode: stremio.Number(n), Released: "2010-01-01T00:00:00Z"})
	}
	e.install(addons.Shared(), &fakeAddon{
		manifest: stremio.Manifest{ID: "a", Name: "A", Version: "1", Types: []string{"series"},
			Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta", Types: []string{"series"}, IDPrefixes: []string{"tt"}}},
			Catalogs:  []stremio.Catalog{{Type: "series", ID: "top", Name: "Top"}}},
		catalogs: map[string][]stremio.Meta{"series/top": {preview}},
		metas:    map[string]stremio.Meta{"series/tt100": show},
	})
	page := e.children(e.member, "Top", 0, 10)
	if len(page.Items) != 1 {
		t.Fatalf("got %d shows", len(page.Items))
	}
	series := page.Items[0].ID
	var skipped accounts.ID
	items, err := e.service.CatalogEpisodes(ctx, e.member, series, func(episodes []EpisodeOutline) []int {
		if len(episodes) != len(show.Videos) {
			t.Fatalf("got %d episodes", len(episodes))
		}
		skipped = episodes[15].ID
		return []int{14, 16}
	})
	if err != nil || len(items) != 2 || items[0].IndexNumber != 15 || items[1].IndexNumber != 17 {
		t.Fatalf("wanted episodes 15 and 17, got %d, %v", len(items), err)
	}
	if _, err = e.service.load(ctx, items[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = e.service.load(ctx, skipped); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unselected episode stored: %v", err)
	}
	if err = e.service.userData.Hide(ctx, e.member.ID, series, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err = e.service.CatalogEpisodes(ctx, e.member, series, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hidden series: %v", err)
	}
}
