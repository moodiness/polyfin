package library

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

type unavailableFolder struct{ describingShelf }

func (unavailableFolder) Streams(context.Context, accounts.ID, string) ([]stremio.Stream, error) {
	return nil, errors.New("folder read failed")
}

func TestFailedFolderReadDoesNotConfirmAMissingMovie(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	e := newEnv(t)
	folder := describingShelf{&shelfLocal{titles: []stremio.Meta{{ID: "tt7001", Type: "movie", Name: "Open Door"}}}}
	e.service.UseLocal(unavailableFolder{folder})
	if _, err := e.addons.Create(ctx, addons.Shared(), addons.KindLocal, "/media/shelf", func(accounts.ID) stremio.Manifest {
		return stremio.Manifest{ID: "polyfin.local.shelf", Version: "1", Name: "Shelf", Types: []string{"movie"},
			Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}, {Name: "stream"}},
			Catalogs:  []stremio.Catalog{{Type: "movie", ID: "local", Name: "Shelf"}}}
	}, func(pgx.Tx, addons.Addon) error { return nil }); err != nil {
		t.Fatal(err)
	}
	page := e.children(e.member, "Shelf", 0, 1)
	if len(page.Items) != 1 {
		t.Fatalf("got %d movies", len(page.Items))
	}
	check := func(wantComplete bool) {
		t.Helper()
		versions, complete, err := e.service.CatalogVersions(ctx, e.member, page.Items[0].ID, accounts.ID{}, nil)
		if err != nil || len(versions) != 0 || complete != wantComplete {
			t.Fatalf("versions %d, complete %v, want %v, error %v", len(versions), complete, wantComplete, err)
		}
	}
	check(false)
	e.service.UseLocal(folder)
	check(true)
}

func TestCatalogPriorityRequiresAFreshAnswerForThisViewer(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := PerRequest(t.Context())
	source := e.ownAddon(stremio.Manifest{ID: "own", Name: "Own", Version: "1", Types: []string{"movie"}, Resources: []stremio.Resource{{Name: "stream"}}})
	item := Item{Kind: KindMovie, StremioType: "movie", StremioID: "tt7001"}
	key := streamKey{source, item.StremioType, item.StremioID}
	answer := list[stremio.Stream]{at: e.service.now(), items: []stremio.Stream{{URL: "https://streams.example/file"}}}
	e.service.streamLists.Put(key, answer)
	if !e.service.CatalogCheckReady(ctx, e.member, item) || e.service.CatalogCheckReady(ctx, e.admin, item) {
		t.Fatal("only the user who installed the addon should get priority")
	}
	answer.at = answer.at.Add(-e.service.listLife() - time.Second)
	e.service.streamLists.Put(key, answer)
	if e.service.CatalogCheckReady(ctx, e.member, item) {
		t.Fatal("a stale list needs another request")
	}
	e.service.streamLists.Put(key, list[stremio.Stream]{at: e.service.now()})
	if e.service.CatalogCheckReady(ctx, e.member, item) {
		t.Fatal("an empty answer should not take priority")
	}
}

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
	pageCtx, err := e.service.withPreloaded(ctx, []accounts.ID{series})
	if err != nil {
		t.Fatal(err)
	}
	first := items[0].ID
	sample := func(wantRow bool) context.Context {
		t.Helper()
		_, turn, err := e.service.CatalogSample(pageCtx, e.member, series, func([]EpisodeOutline) []int { return []int{14, 16} })
		if err != nil || !isPreloaded(turn, series) || isPreloaded(pageCtx, first) || isPreloaded(turn, first) != wantRow || isPreloaded(turn, items[1].ID) {
			t.Fatalf("expected a private first row %v, got %v, error %v", wantRow, isPreloaded(turn, first), err)
		}
		return turn
	}
	sample(true)
	// A different writer changed the row. The next check must read the
	// merged record after the save, never the older entry or the preview.
	if _, err := e.service.db.Exec(ctx, `UPDATE items SET data = data || '{"rating":"PG"}' WHERE id = $1`, first); err != nil {
		t.Fatal(err)
	}
	for _, read := range []bool{false, true} {
		r, err := e.service.load(sample(read), first)
		if err != nil || r.Rating == nil || *r.Rating != "PG" {
			t.Fatalf("lost the stored rating, %v", err)
		}
	}
	if err = e.service.userData.Hide(ctx, e.member.ID, series, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err = e.service.CatalogEpisodes(ctx, e.member, series, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hidden series: %v", err)
	}
}
