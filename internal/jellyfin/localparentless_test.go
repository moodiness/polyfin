package jellyfin

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/localfiles"
	"github.com/moodiness/polyfin/internal/stremio"
)

// describingAddon describes a rated movie and a rated series, and lists a
// movie of its own in its catalog.
func describingAddon(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var answer any
		switch r.URL.EscapedPath() {
		case "/manifest.json":
			answer = stremio.Manifest{ID: "described", Name: "Described", Version: "1", Types: []string{"movie", "series"},
				IDPrefixes: []string{"tt"}, Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}},
				Catalogs: []stremio.Catalog{{Type: "movie", ID: "top", Name: "Top"}}}
		case "/catalog/movie/top.json":
			answer = map[string]any{"metas": []stremio.Meta{{ID: "tt5003", Type: "movie", Name: "Far Signal", Year: "2012"}}}
		case "/meta/movie/tt5001.json":
			answer = map[string]any{"meta": stremio.Meta{ID: "tt5001", Type: "movie", Name: "Harbor Lights", Year: "2010",
				Released: "2010-05-01T00:00:00.000Z", Extras: &stremio.Extras{Certification: "R"}}}
		case "/meta/series/tt5002.json":
			answer = map[string]any{"meta": stremio.Meta{ID: "tt5002", Type: "series", Name: "Quiet Orchard", Year: "2015-",
				Released: "2015-01-01T00:00:00.000Z", Extras: &stremio.Extras{Certification: "TV-MA"},
				Videos: []stremio.Video{{ID: "tt5002:1:1", Title: "Pilot", Season: 1, Episode: 1, Released: "2015-01-01T00:00:00.000Z"}}}}
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(server.Close)
	return server.URL + "/manifest.json"
}

// Without a ParentId, a listing through the folders lists every title of
// the user's local folders, identified or plain videos, with the types,
// sort and paging asked, and none of a remote catalog: by name without a
// sort, and so sorted by name; by date added as asked. A user whose
// parental control hides some titles lists those their libraries list.
func TestListingsWithoutALibraryListLocalFolders(t *testing.T) {
	t.Parallel()
	var folders *localfiles.Service
	s := newProbingServer(t, 10, "ffprobe-not-installed", func(o *Options, pool *pgxpool.Pool) {
		folders = localfiles.New(pool, addons.New(pool, stremio.NewClient("test")), o.Library, slog.New(slog.NewTextHandler(io.Discard, nil)),
			o.Accounts.Settings, nil)
		t.Cleanup(folders.Close)
		o.Library.UseLocal(folders)
	})
	if _, err := s.addons.Install(t.Context(), addons.Shared(), describingAddon(t), false); err != nil {
		t.Fatal(err)
	}
	s.user("member", nil)
	token := s.signIn("member", "tv")
	base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	write := func(dir, rel string, day int) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(rel), 0o644); err != nil {
			t.Fatal(err)
		}
		at := base.AddDate(0, 0, day)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	add := func(name, kind string, files map[string]int, unit, imdb string) {
		t.Helper()
		dir := t.TempDir()
		for rel, day := range files {
			write(dir, rel, day)
		}
		folder, err := folders.Add(t.Context(), localfiles.NewFolder{Name: name, Path: dir, Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		if err := folders.Scan(t.Context(), folder.ID); err != nil {
			t.Fatal(err)
		}
		if err := folders.Link(t.Context(), folder.ID, unit, imdb); err != nil {
			t.Fatal(err)
		}
	}
	add("Movies", localfiles.KindMovies, map[string]int{"Harbor Lights (2010).mkv": 1, "Bramble.mkv": 3, "Cobalt.mkv": 0},
		"Harbor Lights (2010).mkv", "tt5001")
	add("Shows", localfiles.KindShows, map[string]int{"Quiet Orchard/Season 01/Quiet Orchard S01E01.mkv": 2,
		"Ember/Season 01/Ember S01E01.mkv": 4}, "Quiet Orchard", "tt5002")
	views := s.viewIDs(t, token)
	if views["Movies"] == "" || views["Shows"] == "" || views["Top"] == "" {
		t.Fatalf("libraries: %v", views)
	}

	listing := func(extra url.Values) string {
		query := url.Values{"Recursive": {"true"}, "IncludeItemTypes": {"Movie,Series,Episode,Video"}}
		for key, values := range extra {
			query[key] = values
		}
		return "/Items?" + query.Encode()
	}
	byName := []string{"Bramble", "Cobalt", "Ember", "Harbor Lights", "Quiet Orchard"}
	for _, tc := range []struct {
		name  string
		query url.Values
		want  []string
		total int
	}{
		{"without a sort", nil, byName, 5},
		{"by name", url.Values{"SortBy": {"SortName"}, "Limit": {"20"}}, byName, 5},
		{"by name, a page", url.Values{"SortBy": {"SortName"}, "StartIndex": {"1"}, "Limit": {"2"}}, byName[1:3], 5},
		{"by name descending", url.Values{"SortBy": {"SortName"}, "SortOrder": {"Descending"}, "Limit": {"20"}},
			[]string{"Quiet Orchard", "Harbor Lights", "Ember", "Cobalt", "Bramble"}, 5},
		{"by date added", url.Values{"SortBy": {"DateCreated,SortName"}, "SortOrder": {"Descending"}, "Limit": {"3"}},
			[]string{"Ember", "Bramble", "Quiet Orchard"}, 5},
		{"movies", url.Values{"IncludeItemTypes": {"Movie"}}, []string{"Bramble", "Cobalt", "Harbor Lights"}, 3},
		{"series by name", url.Values{"IncludeItemTypes": {"Series"}, "SortBy": {"SortName"}, "Limit": {"20"}},
			[]string{"Ember", "Quiet Orchard"}, 2},
	} {
		names, total := s.pageNames(t, listing(tc.query), token)
		if !slices.Equal(names, tc.want) || total != tc.total {
			t.Errorf("%s: %v of %d, want %v of %d", tc.name, names, total, tc.want, tc.total)
		}
	}

	// A child sees the titles their libraries list them.
	s.user("child", func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{MaxRating: new(0)} })
	childToken := s.signIn("child", "tv")
	var visible []string
	for _, library := range []string{views["Movies"], views["Shows"]} {
		names, _ := s.pageNames(t, listing(url.Values{"ParentId": {library}, "SortBy": {"SortName"}, "Limit": {"20"}}), childToken)
		visible = append(visible, names...)
	}
	slices.Sort(visible)
	if names, total := s.pageNames(t, listing(nil), childToken); len(visible) == 0 || !slices.Equal(names, visible) ||
		total != len(visible) || slices.Contains(names, "Harbor Lights") || slices.Contains(names, "Quiet Orchard") {
		t.Errorf("for a child: %v of %d, their libraries list %v", names, total, visible)
	}
}
