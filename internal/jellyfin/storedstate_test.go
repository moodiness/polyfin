package jellyfin

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/localfiles"
	"github.com/moodiness/polyfin/internal/stremio"
)

// localFoldersServer is a server with local folders, and add, which adds
// and scans a folder of name and kind holding files, empty but for their
// names, which nothing probes. Each file is a minute older than the one
// before it, so that the folder's catalog, the newest first, lists them in
// their order.
func localFoldersServer(t *testing.T) (s testServer, add func(name, kind string, files ...string)) {
	t.Helper()
	var folders *localfiles.Service
	s = newProbingServer(t, 10, "ffprobe-not-installed", func(o *Options, pool *pgxpool.Pool) {
		folders = localfiles.New(pool, addons.New(pool, stremio.NewClient("test")), o.Library, slog.New(slog.NewTextHandler(io.Discard, nil)),
			o.Accounts.Settings, nil)
		t.Cleanup(folders.Close)
		o.Library.UseLocal(folders)
	})
	return s, func(name, kind string, files ...string) {
		t.Helper()
		dir := t.TempDir()
		newest := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
		for i, rel := range files {
			path := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(rel), 0o644); err != nil {
				t.Fatal(err)
			}
			at := newest.Add(-time.Duration(i) * time.Minute)
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
		}
		folder, err := folders.Add(t.Context(), localfiles.NewFolder{Name: name, Path: dir, Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		if err := folders.Scan(t.Context(), folder.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// A local folder's titles narrowed by what the user did, or sorted by when
// they played them, are those of the whole folder: the filter keeps the
// titles played, unplayed or started, the titles the user hid left out,
// and the total counts them all, whichever page is asked. Titles played at
// the same time come by name, and unplayed ones by name though the
// catalog lists the newest first. Sorted by date played without a filter,
// the folder lists every title, the unplayed ones after. A shows folder's
// series are played once every episode is, its episodes are listed from
// the user's data, and a favorite series never started tells its unplayed
// episodes.
func TestStoredLibrariesNarrowedByTheUsersStateListWholly(t *testing.T) {
	t.Parallel()
	s, add := localFoldersServer(t)
	member := s.user("member", nil)
	token := s.signIn("member", "tv")
	add("Movies", localfiles.KindMovies, "Gum.mkv", "Alder.mkv", "Birch.mkv", "Cedar.mkv", "Dogwood.mkv", "Elm.mkv", "Fir.mkv")
	add("Shows", localfiles.KindShows, "Ember/Season 01/Ember S01E01.mkv", "Ember/Season 01/Ember S01E02.mkv",
		"Juniper/Season 01/Juniper S01E01.mkv", "Hazel/Season 01/Hazel S01E01.mkv", "Hazel/Season 01/Hazel S01E02.mkv")
	views := s.viewIDs(t, token)
	movies, shows := views["Movies"], views["Shows"]
	if movies == "" || shows == "" {
		t.Fatalf("libraries: %v", views)
	}
	ids := func(parent, kind string) map[string]string {
		t.Helper()
		var page QueryResult
		s.get(t, "/Items?"+url.Values{"ParentId": {parent}, "Recursive": {"true"}, "IncludeItemTypes": {kind}, "Limit": {"50"}}.Encode(), token, &page)
		found := map[string]string{}
		for _, item := range page.Items {
			found[item.Name] = item.Id
		}
		return found
	}
	send := func(path string, body any) {
		t.Helper()
		if status, answer := s.call(http.MethodPost, path, app("tv", token), body); status >= 300 {
			t.Fatalf("%s: %d %s", path, status, answer)
		}
	}
	film := ids(movies, "Movie")
	for name, day := range map[string]string{"Alder": "01", "Birch": "02", "Elm": "02", "Dogwood": "03", "Fir": "05"} {
		send("/UserPlayedItems/"+film[name]+"?datePlayed=2025-01-"+day+"T10:00:00Z", nil)
	}
	send("/UserItems/"+film["Cedar"]+"/UserData", map[string]any{"PlaybackPositionTicks": 50_000_000, "LastPlayedDate": nil})
	send("/Polyfin/UserItems/"+film["Fir"]+"/Hidden", nil)
	series := ids(shows, "Series")
	send("/UserPlayedItems/"+series["Juniper"]+"?datePlayed=2025-01-04T10:00:00Z", nil)
	var ember QueryResult
	s.get(t, "/Shows/"+series["Ember"]+"/Episodes?userId="+member.ID.String(), token, &ember)
	if len(ember.Items) != 2 {
		t.Fatalf("Ember's episodes: %v", itemNames(ember.Items))
	}
	send("/UserPlayedItems/"+ember.Items[0].Id, nil)

	listing := func(parent, kind string, query url.Values) string {
		query.Set("ParentId", parent)
		query.Set("Recursive", "true")
		query.Set("IncludeItemTypes", kind)
		return "/Users/" + member.ID.String() + "/Items?" + query.Encode()
	}
	byName := url.Values{"SortBy": {"SortName,ProductionYear"}, "SortOrder": {"Ascending"}}
	with := func(base url.Values, pairs ...string) url.Values {
		query := url.Values{}
		for key, values := range base {
			query[key] = slices.Clone(values)
		}
		for i := 0; i < len(pairs); i += 2 {
			query.Set(pairs[i], pairs[i+1])
		}
		return query
	}
	for _, tc := range []struct {
		name   string
		parent string
		kind   string
		query  url.Values
		want   []string
		total  int
	}{
		{"played", movies, "Movie", with(byName, "IsPlayed", "true"), []string{"Alder", "Birch", "Dogwood", "Elm"}, 4},
		{"played, a page", movies, "Movie", with(byName, "Filters", "IsPlayed", "StartIndex", "1", "Limit", "2"), []string{"Birch", "Dogwood"}, 4},
		{"played, past the end", movies, "Movie", with(byName, "IsPlayed", "true", "StartIndex", "4", "Limit", "2"), nil, 4},
		{"unplayed", movies, "Movie", with(byName, "IsPlayed", "false"), []string{"Cedar", "Gum"}, 2},
		{"unplayed, a page", movies, "Movie", with(byName, "Filters", "IsUnplayed", "StartIndex", "1", "Limit", "1"), []string{"Gum"}, 2},
		{"started", movies, "Movie", with(byName, "Filters", "IsResumable"), []string{"Cedar"}, 1},
		{"played, last played first", movies, "Movie", url.Values{"SortBy": {"DatePlayed"}, "SortOrder": {"Descending"}, "Filters": {"IsPlayed"}},
			[]string{"Dogwood", "Birch", "Elm", "Alder"}, 4},
		{"played, by date then name descending", movies, "Movie",
			url.Values{"SortBy": {"DatePlayed,SortName"}, "SortOrder": {"Descending"}, "IsPlayed": {"true"}, "Limit": {"3"}},
			[]string{"Dogwood", "Elm", "Birch"}, 4},
		{"by date played", movies, "Movie", url.Values{"SortBy": {"DatePlayed,SortName"}, "SortOrder": {"Descending,Ascending"}, "Limit": {"3"}},
			[]string{"Dogwood", "Birch", "Elm"}, 6},
		{"by date played, the last page", movies, "Movie",
			url.Values{"SortBy": {"DatePlayed,SortName"}, "SortOrder": {"Descending,Ascending"}, "StartIndex": {"4"}, "Limit": {"3"}},
			[]string{"Cedar", "Gum"}, 6},
		{"played series", shows, "Series", with(byName, "IsPlayed", "true"), []string{"Juniper"}, 1},
		{"unplayed series", shows, "Series", with(byName, "Filters", "IsUnplayed"), []string{"Ember", "Hazel"}, 2},
	} {
		names, total := s.pageNames(t, listing(tc.parent, tc.kind, tc.query), token)
		if !slices.Equal(names, tc.want) || total != tc.total {
			t.Errorf("%s: %v of %d, want %v of %d", tc.name, names, total, tc.want, tc.total)
		}
	}
	if _, total := s.pageNames(t, listing(shows, "Episode", with(byName, "IsPlayed", "true")), token); total != 2 {
		t.Errorf("played episodes: %d, want 2", total)
	}
	send("/UserFavoriteItems/"+series["Hazel"], nil)
	for _, path := range []string{
		listing(shows, "Series", url.Values{"Filters": {"IsFavorite"}}),
		"/Users/" + member.ID.String() + "/Items?Recursive=true&IncludeItemTypes=Series&Filters=IsFavorite",
	} {
		var page QueryResult
		s.get(t, path, token, &page)
		if len(page.Items) != 1 || page.Items[0].UserData.UnplayedItemCount == nil ||
			*page.Items[0].UserData.UnplayedItemCount != 2 {
			t.Errorf("%s: %+v, want Hazel with 2 unplayed episodes", path, page.Items)
		}
	}
}

// A folder of more titles than a listing used to read to fill a page of
// its unplayed ones lists them all: those after the 2,000 first by name,
// all of them played but the last 50, come with their total, on each page.
// Its played titles, and the folder sorted by date played, page through
// the whole folder too, the last played first and the unplayed ones after.
func TestAFolderPastTwoThousandTitlesListsItsUnplayedOnes(t *testing.T) {
	t.Parallel()
	s, add := localFoldersServer(t)
	member := s.user("member", nil)
	token := s.signIn("member", "tv")
	const titles, played = 2100, 2050
	files := make([]string, titles)
	names := make([]string, titles)
	for i := range titles {
		// Five digits: no number the scan would take for a year.
		names[i] = fmt.Sprintf("Film %05d", i)
		files[i] = names[i] + ".mkv"
	}
	add("Movies", localfiles.KindMovies, files...)
	movies := s.viewIDs(t, token)["Movies"]
	listing := func(query url.Values) string {
		query.Set("ParentId", movies)
		query.Set("Recursive", "true")
		query.Set("IncludeItemTypes", "Movie")
		return "/Users/" + member.ID.String() + "/Items?" + query.Encode()
	}
	var all QueryResult
	s.get(t, listing(url.Values{"SortBy": {"SortName"}, "Limit": {"5000"}}), token, &all)
	if got := itemNames(all.Items); !slices.Equal(got, names) {
		t.Fatalf("the folder lists %d titles, want %d", len(got), titles)
	}
	// The first titles by name are played a minute apart, the first first.
	ids := make([]string, played)
	for i := range played {
		ids[i] = all.Items[i].Id
	}
	if _, err := s.pool.Exec(t.Context(), `INSERT INTO user_data (user_id, item_id, played, play_count, last_played_at)
		SELECT $1, id::uuid, true, 1, $3::timestamptz + (n - 1) * interval '1 minute' FROM unnest($2::text[]) WITH ORDINALITY AS t(id, n)`,
		member.ID, ids, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	byName := url.Values{"SortBy": {"SortName,ProductionYear"}, "SortOrder": {"Ascending"}}
	page := func(query url.Values, pairs ...string) url.Values {
		paged := url.Values{}
		for key, values := range query {
			paged[key] = slices.Clone(values)
		}
		for i := 0; i < len(pairs); i += 2 {
			paged.Set(pairs[i], pairs[i+1])
		}
		return paged
	}
	byDate := url.Values{"SortBy": {"DatePlayed,SortName"}, "SortOrder": {"Descending,Ascending"}}
	for _, tc := range []struct {
		name  string
		query url.Values
		want  []string
		total int
	}{
		{"unplayed", page(byName, "IsPlayed", "false", "Limit", "20"), names[played : played+20], titles - played},
		{"unplayed, the last page", page(byName, "Filters", "IsUnplayed", "StartIndex", "40", "Limit", "20"), names[played+40:], titles - played},
		{"played, a page past the bound", page(byName, "IsPlayed", "true", "StartIndex", "2040", "Limit", "20"), names[2040:played], played},
		{"by date played", page(byDate, "Limit", "2"), []string{names[played-1], names[played-2]}, titles},
		{"by date played, across the played and unplayed", page(byDate, "StartIndex", "2049", "Limit", "2"),
			[]string{names[0], names[played]}, titles},
		{"played by date played, the last page", page(byDate, "Filters", "IsPlayed", "StartIndex", "2048", "Limit", "20"),
			[]string{names[1], names[0]}, played},
	} {
		got, total := s.pageNames(t, listing(tc.query), token)
		if !slices.Equal(got, tc.want) || total != tc.total {
			t.Errorf("%s: %v of %d, want %v of %d", tc.name, got, total, tc.want, tc.total)
		}
	}
}
