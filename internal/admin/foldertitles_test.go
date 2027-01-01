package admin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localfiles"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/tmdb"
)

// newSearchAddon serves a metadata addon whose movie and series search
// catalogs find the titles whose names hold the term: twelve movies of the
// Harbor Lights saga, one more known only by the addon's own identifier,
// and a show. It also serves the show's episode groups for the test TMDB client.
func newSearchAddon(t *testing.T) *httptest.Server {
	t.Helper()
	titles := []stremio.Meta{{ID: "kitsu:7", Type: "movie", Name: "Harbor Lights Special", Year: "1951", Poster: "https://images.example/special.jpg"}}
	for i := range 12 {
		meta := stremio.Meta{ID: fmt.Sprintf("tt09000%02d", i), Type: "movie", Name: fmt.Sprintf("Harbor Lights %d", i+1),
			Year: stremio.Text(fmt.Sprint(1940 + i))}
		if i%2 == 0 {
			meta.Poster = fmt.Sprintf("https://images.example/%d.jpg", i)
		}
		titles = append(titles, meta)
	}
	titles = append(titles, stremio.Meta{ID: "tt0950000", Type: "series", Name: "Harbor Lights", Year: "1958–1960"})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.EscapedPath()
		switch {
		case path == "/manifest.json":
			search := []stremio.Extra{{Name: "search", IsRequired: true}}
			_ = json.NewEncoder(w).Encode(stremio.Manifest{ID: "meta", Name: "Meta", Version: "1", Types: []string{"movie", "series"},
				IDPrefixes: []string{"tt"}, Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}},
				Catalogs: []stremio.Catalog{{Type: "movie", ID: "search", Name: "Search", Extra: search},
					{Type: "series", ID: "search", Name: "Search", Extra: search}}})
		case strings.HasPrefix(path, "/catalog/"):
			typ, query, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(path, "/catalog/"), ".json"), "/search/search=")
			term, _ := url.PathUnescape(query)
			metas := []stremio.Meta{}
			for _, meta := range titles {
				if meta.Type == typ && strings.Contains(strings.ToLower(meta.Name), strings.ToLower(term)) {
					metas = append(metas, meta)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"metas": metas})
		case path == "/meta/series/tt0950000.json":
			// The catalog numbers episodes across seasons.
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": stremio.Meta{ID: "tt0950000", Type: "series", Name: "Harbor Lights", TmdbID: "77",
				Videos: []stremio.Video{
					{ID: "tt0950000:1:1", Title: "Pilot", Season: 1, Episode: 1},
					{ID: "tt0950000:2:2", Title: "Return", Season: 2, Episode: 2},
					{ID: "tt0950000:2:3", Title: "Finale", Season: 2, Episode: 3},
				}}})
		case path == "/3/tv/77/episode_groups":
			_, _ = io.WriteString(w, `{"results":[{"id":"disc","name":"DVD order","type":3,"episode_count":3,"group_count":2}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func newFolderAPI(t *testing.T, addon *httptest.Server) (testAPI, *localfiles.Service) {
	t.Helper()
	var folders *localfiles.Service
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		lib := library.New(deps.pool, deps.addons, deps.client, o.Logger, o.Accounts.Settings)
		if addon != nil {
			if _, err := deps.addons.Install(t.Context(), addons.Shared(), addon.URL+"/manifest.json", false); err != nil {
				t.Fatal(err)
			}
			lib.UseTMDB(tmdb.New(addon.URL+"/3", addon.URL+"/images", "test", o.Accounts.Settings))
		}
		folders = localfiles.New(deps.pool, deps.addons, lib, o.Logger, o.Accounts.Settings, nil)
		t.Cleanup(folders.Close)
		o.Folders = folders
	})
	return api, folders
}

// The title search of a local folder finds titles of the folder's kind
// with an IMDb identifier, those of the year asked first, ten at most; an
// unknown folder is not found, and only administrators may search.
func TestFolderTitleSearch(t *testing.T) {
	t.Parallel()
	addon := newSearchAddon(t)
	api, folders := newFolderAPI(t, addon)
	movies, err := folders.Add(t.Context(), localfiles.NewFolder{Name: "Movies", Path: t.TempDir(), Kind: localfiles.KindMovies})
	if err != nil {
		t.Fatal(err)
	}
	shows, err := folders.Add(t.Context(), localfiles.NewFolder{Name: "Shows", Path: t.TempDir(), Kind: localfiles.KindShows})
	if err != nil {
		t.Fatal(err)
	}
	admin := api.signedIn("root", true)
	member := api.signedIn("sam", false)
	search := func(b browser, folder, query string) (int, []titleJSON) {
		t.Helper()
		status, answer, _ := b.call(http.MethodGet, "/scopes/shared/folders/"+folder+"/titles?"+query, nil)
		var body struct{ Titles []titleJSON }
		encoded, _ := json.Marshal(answer)
		_ = json.Unmarshal(encoded, &body)
		return status, body.Titles
	}

	status, titles := search(admin, movies.ID.String(), "query=harbor+lights&year=1945")
	if status != http.StatusOK || len(titles) != 10 {
		t.Fatalf("movies: %d %+v", status, titles)
	}
	if first := titles[0]; first.ImdbID != "tt0900005" || first.Name != "Harbor Lights 6" || first.Year == nil || *first.Year != 1945 ||
		first.Kind != "movie" || first.PosterID != nil {
		t.Errorf("the year's title first: %+v", first)
	}
	posters := 0
	for _, title := range titles {
		if !strings.HasPrefix(title.ImdbID, "tt09000") || title.Kind != "movie" {
			t.Errorf("not a movie with an IMDb identifier: %+v", title)
		}
		if title.PosterID != nil {
			posters++
		}
	}
	if posters == 0 {
		t.Error("no poster")
	}
	if status, titles := search(admin, shows.ID.String(), "query=harbor"); status != http.StatusOK || len(titles) != 1 ||
		titles[0].ImdbID != "tt0950000" || titles[0].Kind != "show" || titles[0].Year == nil || *titles[0].Year != 1958 {
		t.Errorf("shows: %d %+v", status, titles)
	}
	if status, titles := search(admin, movies.ID.String(), "query="); status != http.StatusOK || len(titles) != 0 {
		t.Errorf("no query: %d %+v", status, titles)
	}
	if status, _ := search(admin, movies.ID.String(), "query=harbor&year=soon"); status != http.StatusBadRequest {
		t.Errorf("a wrong year: %d", status)
	}
	if status, _ := search(admin, "0123456789abcdef0123456789abcdef", "query=harbor"); status != http.StatusNotFound {
		t.Errorf("an unknown folder: %d", status)
	}
	if status, _ := search(member, movies.ID.String(), "query=harbor"); status != http.StatusForbidden {
		t.Errorf("a member: %d", status)
	}
	// An addon that cannot be reached is told, as other addon failures are.
	addon.Close()
	if status, answer, _ := admin.call(http.MethodGet, "/scopes/shared/folders/"+movies.ID.String()+"/titles?query=lights", nil); status != http.StatusBadGateway ||
		answer["error"] != "addon_unreachable" {
		t.Errorf("an unreachable addon: %d %v", status, answer)
	}
}

// A manual match applies to the whole series, survives a scan and can
// be removed with the very same path the dashboard listed.
func TestFolderMatchSurvivesScanningUntilUnlinked(t *testing.T) {
	t.Parallel()
	api, folders := newFolderAPI(t, nil)
	dir := t.TempDir()
	const show = "North & South"
	if err := os.Mkdir(filepath.Join(dir, show), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"S01E01.mkv", "S01E02.mkv"} {
		if err := os.WriteFile(filepath.Join(dir, show, file), []byte("video"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	folder := scannedShows(t, folders, dir)
	admin, viewer := api.signedIn("root", true), api.signedIn("viewer", false)
	base := "/scopes/shared/folders/" + folder.ID.String()
	call := func(b browser, method, suffix string, body any, want int) map[string]any {
		t.Helper()
		return expectRequest(t, b, method, base+suffix, body, want)
	}
	unmatched := func() string {
		t.Helper()
		answer := call(admin, http.MethodGet, "/unmatched", nil, http.StatusOK)
		files, _ := answer["files"].([]any)
		if len(files) != 2 || files[0].(map[string]any)["unit"] != show {
			t.Fatalf("unmatched: %v", answer)
		}
		return files[0].(map[string]any)["path"].(string)
	}
	path := unmatched()
	link := map[string]string{"path": path, "imdbId": "tt0100000"}
	call(viewer, http.MethodPut, "/links", link, http.StatusForbidden)
	call(admin, http.MethodPut, "/links", map[string]string{"path": path, "imdbId": "invalid"}, http.StatusBadRequest)
	call(admin, http.MethodPut, "/links", link, http.StatusOK)
	call(viewer, http.MethodPost, "/scan", nil, http.StatusForbidden)
	call(admin, http.MethodPost, "/scan", nil, http.StatusAccepted)
	if err := folders.Scan(t.Context(), folder.ID); err != nil {
		t.Fatal(err)
	}
	shows := call(admin, http.MethodGet, "/shows", nil, http.StatusOK)
	list, _ := shows["shows"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["imdbId"] != link["imdbId"] || list[0].(map[string]any)["files"] != float64(2) {
		t.Fatalf("after the scan: %v", shows)
	}
	orders := "/shows/" + link["imdbId"] + "/groups"
	for _, suffix := range []string{"/unmatched", "/unlisted", "/looser", "/shows", orders} {
		call(viewer, http.MethodGet, suffix, nil, http.StatusForbidden)
	}
	for _, suffix := range []string{"/unlisted", "/looser"} {
		call(admin, http.MethodGet, suffix, nil, http.StatusOK)
	}
	if groups := call(admin, http.MethodGet, orders, nil, http.StatusOK); groups["lookup"] != "unknown" {
		t.Errorf("a show without metadata: %v", groups)
	}
	unlink := "/links?path=" + url.QueryEscape(path)
	call(viewer, http.MethodDelete, unlink, nil, http.StatusForbidden)
	call(admin, http.MethodDelete, unlink, nil, http.StatusOK)
	unmatched()
}

// The dashboard shows both years before a user rejects an approximate
// match. Scanning the movie again must respect that decision.
func TestFolderRejectsApproximateMatch(t *testing.T) {
	t.Parallel()
	api, _ := newFolderAPI(t, newSearchAddon(t))
	admin := api.signedIn("root", true)
	dir := t.TempDir()
	const movie = "Harbor Lights 1 (1941).mkv"
	if err := os.WriteFile(filepath.Join(dir, movie), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	id, folder := scannedShelf(t, admin, dir)
	base := "/scopes/shared/folders/" + id
	var matches struct{ Units []looserJSON }
	if status := admin.raw(http.MethodGet, base+"/looser", "", &matches); status != http.StatusOK || len(matches.Units) != 1 {
		t.Fatalf("looser matches: %d %+v", status, matches)
	}
	match := matches.Units[0]
	if match.Path != movie || match.Rule != "year" || match.Year == nil || *match.Year != 1941 ||
		match.ImdbID != "tt0900000" || match.TitleYear == nil || *match.TitleYear != 1940 {
		t.Fatalf("different year: %+v", match)
	}
	expectRequest(t, admin, http.MethodDelete, base+"/links?path="+url.QueryEscape(match.Unit), nil, http.StatusOK)
	expectRequest(t, admin, http.MethodPost, base+"/scan", nil, http.StatusAccepted)
	waitUntil(t, func() bool { return folder()["scanning"] == false })
	var unmatched struct{ Files []unmatchedJSON }
	if status := admin.raw(http.MethodGet, base+"/unmatched", "", &unmatched); status != http.StatusOK ||
		len(unmatched.Files) != 1 || unmatched.Files[0].Path != movie || unmatched.Files[0].Reason != "other_year" {
		t.Fatalf("after rejecting the match: %d %+v", status, unmatched.Files)
	}
}

// Changing what a server folder holds keeps the group restriction the
// administrator set on adding it.
func TestFolderKeepsItsAudienceWhenRetyped(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	api, _ := newFolderAPI(t, nil)
	admin, viewer := api.signedIn("root", true), api.signedIn("viewer", false)
	group, err := api.store.CreateGroup(t.Context(), "Family", nil)
	if err != nil {
		t.Fatal(err)
	}
	const folders = "/scopes/shared/folders"
	body := map[string]any{"name": "Family", "kind": "movies", "path": dir}
	expectRequest(t, viewer, http.MethodPost, "/scopes/me/folders", body, http.StatusNotFound)
	expectRequest(t, viewer, http.MethodPost, folders, body, http.StatusForbidden)
	body["usedBy"] = map[string]any{"mode": "listed", "groups": []string{"unknown"}}
	expectRequest(t, admin, http.MethodPost, folders, body, http.StatusBadRequest)
	body["usedBy"] = map[string]any{"mode": "listed", "groups": []string{group.ID.String()}}
	added := expectRequest(t, admin, http.MethodPost, folders, body, http.StatusCreated)
	id := added["id"].(string)
	base := folders + "/" + id
	expectRequest(t, viewer, http.MethodPatch, base, map[string]string{"kind": "homevideos"}, http.StatusForbidden)
	updated := expectRequest(t, admin, http.MethodPatch, base, map[string]string{"kind": "homevideos"}, http.StatusOK)
	if f, _ := updated["folder"].(map[string]any); updated["id"] != id || f["kind"] != "homevideos" {
		t.Fatalf("retyped folder: %v", updated)
	}
	for _, source := range []map[string]any{added, updated} {
		if mode, groups, _ := usedByOf(t, source); mode != "listed" || len(groups) != 1 || groups[0] != group.ID.String() {
			t.Fatalf("folder used by: %s %v", mode, groups)
		}
	}
}
