package library

import (
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// A second catalog may belong to another account, disappear, be hidden
// or disagree with the first. Its ID must not stick to the shared item.
func TestStreamCopiesStayWithTheirViewer(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.install(addons.Shared(), catalogOf("movie", "tt", stremio.Meta{ID: "tt99", Name: "Peak", Type: "movie", Year: "2004"}))
	e.install(addons.Shared(), streamsOnly("links", "tmdb:", "Second", "movie/tmdb:9", "movie/tmdb:19"))
	link := func(scope addons.Scope, id, tmdb, year string) Item {
		t.Helper()
		a := catalogOf("movie", id, stremio.Meta{ID: id, ImdbID: "tt99", TmdbID: stremio.Text(tmdb), Name: "Peak", Type: "movie", Year: stremio.Text(year)})
		a.manifest.ID, a.manifest.Name, a.manifest.Catalogs[0].Name = id, id, id
		e.install(scope, a)
		return e.children(e.admin, id, 0, 1).Items[0]
	}
	item := e.children(e.member, "Top", 0, 1).Items[0]
	private := link(addons.Personal(e.admin.ID), "private", "9", "2004")
	link(addons.Shared(), "remake", "19", "2024")
	check := func(user accounts.User, want ...string) {
		t.Helper()
		versions, err := e.service.Versions(ctx, user, item.ID)
		if err != nil || !slices.Equal(versionNames(versions), want) {
			t.Fatalf("versions %v, want %v, err %v", versionNames(versions), want, err)
		}
	}
	check(e.admin, "Second")
	check(e.member)
	if err := e.service.userData.Hide(ctx, e.admin.ID, private.ID, e.service.now()); err != nil {
		t.Fatal(err)
	}
	check(e.admin)
	link(addons.Shared(), "shared", "9", "2004")
	check(e.member, "Second")
	link(addons.Shared(), "conflict", "19", "2004")
	check(e.member)
}

func TestStreamCopiesUseTheSeriesAndEpisodeNumbers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	show := stremio.Meta{ID: "tmdb:123", Type: "series", Name: "Ridge", Year: "2003", Videos: []stremio.Video{
		{ID: "tmdb:123:2:3", Season: 2, Episode: 3},
	}}
	e.install(addons.Shared(), catalogOf("series", "tmdb:", show))
	alternate := catalogOf("series", "tt", stremio.Meta{ID: "tt123", TmdbID: "123", Name: "Ridge", Type: "series", Year: "2003"})
	alternate.manifest.ID, alternate.manifest.Name, alternate.manifest.Catalogs[0].Name = "other", "Other", "Other"
	e.install(addons.Shared(), alternate)
	e.children(e.member, "Other", 0, 1)
	e.install(addons.Shared(), streamsOnly("imdb", "tt", "IMDb", "series/tt123:2:3"))
	e.install(addons.Shared(), streamsOnly("tmdb", "tmdb:", "TMDB", "series/tmdb:123:2:3"))
	if got := e.versionNames(2, 3); !slices.Equal(got, []string{"IMDb", "TMDB"}) {
		t.Fatalf("versions %v", got)
	}
}

func TestStreamCopiesReadOncePerListingIncludingMisses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.install(addons.Shared(), catalogOf("movie", "tt",
		stremio.Meta{ID: "tt1", Type: "movie", Name: "First"},
		stremio.Meta{ID: "tt2", Type: "movie", Name: "Second"},
		stremio.Meta{ID: "tt3", Type: "movie", Name: "Third", TmdbID: "13"}))
	items := e.children(e.member, "Top", 0, 10).Items
	if len(items) != 3 {
		t.Fatalf("movies %v", names(items))
	}
	const query = "data->'meta'->>'imdb_id' = ANY("
	check := func(items []Item, want int) {
		t.Helper()
		after, log := e.restartedLogging()
		ahead := after.service.ListingAhead(ctx, after.member, items)
		for _, item := range items {
			after.service.CachedVersions(ahead, after.member, item.ID)
		}
		if n := log.sending(query); n != want {
			t.Fatalf("%d reads, want %d", n, want)
		}
	}
	check(items, 0)
	e.install(addons.Shared(), streamsOnly("links", "tmdb:", "Second", "movie/tmdb:13"))
	check(items[2:], 0)
	check(items, 1)
}

func TestStreamCopiesRespectMovieDescriptionsAndEdits(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	preview := stremio.Meta{ID: "tt99", Name: "Peak", Type: "movie", Year: "2004", TmdbID: "9"}
	r := record{ID: itemID(titleKey(KindMovie, preview.ID)), Kind: KindMovie, Meta: &preview}
	full := preview
	full.TmdbID = ""
	if ids := e.service.movieIDs(r, &full); ids["Tmdb"] != "9" {
		t.Errorf("missing the catalog ID: %v", ids)
	}
	full.Year = "2024"
	if ids := e.service.movieIDs(r, &full); ids["Tmdb"] != "" {
		t.Errorf("used a different year's ID: %v", ids)
	}
	full.Year, full.TmdbID = "2004", "19"
	if ids := e.service.movieIDs(r, &full); ids["Tmdb"] != "19" {
		t.Errorf("lost the description's ID: %v", ids)
	}
	editIDs(t, e.service, KindMovie, preview, new("29"), nil)
	if ids := e.service.movieIDs(r, &full); ids["Tmdb"] != "29" {
		t.Errorf("ignored the administrator's edit: %v", ids)
	}
	editIDs(t, e.service, KindMovie, preview, new(""), nil)
	if ids := e.service.movieIDs(r, &full); ids["Tmdb"] != "19" {
		t.Errorf("lost the original identifier after clearing the edit: %v", ids)
	}
}

func TestStreamCopiesFindAnAdministratorsEditedLink(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.install(addons.Shared(), catalogOf("movie", "tmdb:", stremio.Meta{ID: "tmdb:17", Name: "Peak", Type: "movie"}))
	copy := stremio.Meta{ID: "tt99", TmdbID: "19", Name: "Peak", Type: "movie"}
	a := catalogOf("movie", "tt", copy)
	a.manifest.ID, a.manifest.Name, a.manifest.Catalogs[0].Name = "other", "Other", "Other"
	e.install(addons.Shared(), a)
	e.children(e.member, "Other", 0, 1)
	e.install(addons.Shared(), streamsOnly("links", "tt", "First", "movie/tt99"))
	editIDs(t, e.service, KindMovie, copy, new("17"), nil)
	if got := e.versionNames(0, 0); !slices.Equal(got, []string{"First"}) {
		t.Fatalf("missed the edited link: %v", got)
	}
	editIDs(t, e.service, KindMovie, copy, new(""), nil)
	if got := e.versionNames(0, 0); len(got) != 0 {
		t.Fatalf("kept the cleared link: %v", got)
	}
}
