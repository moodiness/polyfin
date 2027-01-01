package admin

import (
	"compress/gzip"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/localfiles"
)

func scannedShows(t *testing.T, folders *localfiles.Service, dir string) addons.Addon {
	t.Helper()
	folder, err := folders.Add(t.Context(), localfiles.NewFolder{Name: "Shows", Path: dir, Kind: localfiles.KindShows})
	if err != nil {
		t.Fatal(err)
	}
	if err := folders.Scan(t.Context(), folder.ID); err != nil {
		t.Fatal(err)
	}
	return folder
}

// Giving the titles of two discs their episodes is one edit. Only an
// explicit empty string removes an assignment, even after another scan.
func TestFolderDiscEpisodes(t *testing.T) {
	t.Parallel()
	api, folders := newFolderAPI(t, nil)
	dir := t.TempDir()
	season := filepath.Join(dir, "Harbor Lights [imdbid-tt0950000]", "Season 01")
	if err := os.MkdirAll(season, 0o700); err != nil {
		t.Fatal(err)
	}
	disc, err := os.Open(filepath.Join("..", "localfiles", "testdata", "bluray.iso.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer disc.Close()
	z, err := gzip.NewReader(disc)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	image, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Disc 1.iso", "Disc 2.iso"} {
		if err := os.WriteFile(filepath.Join(season, name), image, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	folder := scannedShows(t, folders, dir)
	base := "/scopes/shared/folders/" + folder.ID.String()
	admin := api.signedIn("root", true)
	var unmatched struct{ Files []unmatchedJSON }
	if status := admin.raw(http.MethodGet, base+"/unmatched", "", &unmatched); status != http.StatusOK || len(unmatched.Files) != 2 {
		t.Fatalf("disc titles: %d %+v", status, unmatched.Files)
	}
	for i, suggested := range []string{"S01E01", "S01E02"} {
		file := unmatched.Files[i]
		title := file.DiscTitle
		if file.Reason != "disc_episode" || title == nil || title.Length == nil || *title.Length != 190 ||
			title.Episode != nil || title.Suggested == nil || *title.Suggested != suggested {
			t.Fatalf("disc %d: %+v %+v", i+1, file, title)
		}
	}
	first, second := unmatched.Files[0].Path, unmatched.Files[1].Path
	episodes := base + "/episodes"
	save := func(body any) []givenEpisodeJSON {
		t.Helper()
		var result addonJSON
		if status := admin.raw(http.MethodPut, episodes, string(mustJSON(body)), &result); status != http.StatusOK || result.Folder == nil {
			t.Fatalf("save episodes: %d", status)
		}
		return result.Folder.Episodes
	}
	assign := map[string]any{"episodes": []map[string]string{{"path": first, "episode": "S01E02-E03"}, {"path": second, "episode": "S01E04"}}}
	expectRequest(t, api.signedIn("viewer", false), http.MethodPut, episodes, assign, http.StatusForbidden)
	if given := save(assign); len(given) != 2 || given[0].Path != first || given[0].Episode != "S01E02-E03" || given[1].Episode != "S01E04" {
		t.Fatalf("assigned: %+v", given)
	}
	for _, incomplete := range []map[string]any{{"path": second}, {"path": second, "episode": nil}} {
		body := map[string]any{"episodes": []map[string]any{{"path": first, "episode": "S01E01"}, incomplete}}
		if status, answer, _ := admin.call(http.MethodPut, episodes, body); status != http.StatusBadRequest || answer["error"] != "invalid_episode" {
			t.Errorf("incomplete assignment %v: %d %v", incomplete, status, answer["error"])
		}
	}
	if err := folders.Scan(t.Context(), folder.ID); err != nil {
		t.Fatal(err)
	}
	current, err := folders.Folder(t.Context(), folder.ID)
	if err != nil || len(current.Episodes) != 2 || current.Episodes[0].Episode != "S01E02-E03" || current.Episodes[1].Episode != "S01E04" {
		t.Fatalf("episodes after refused edits: %+v %v", current.Episodes, err)
	}
	clearSecond := map[string]any{"episodes": []map[string]string{{"path": second, "episode": ""}}}
	if given := save(clearSecond); len(given) != 1 || given[0].Path != first || given[0].Episode != "S01E02-E03" {
		t.Fatalf("after removal: %+v", given)
	}
}

// A show numbered per season on disk can use a catalog that keeps counting
// across seasons. An extra file remains visible and the change is reversible.
func TestFolderShowNumbering(t *testing.T) {
	t.Parallel()
	api, folders := newFolderAPI(t, newSearchAddon(t))
	dir := t.TempDir()
	const show = "Harbor Lights [imdbid-tt0950000]"
	if err := os.Mkdir(filepath.Join(dir, show), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"S02E01.mkv", "S02E03.mkv"} {
		if err := os.WriteFile(filepath.Join(dir, show, name), []byte("video"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	folder := scannedShows(t, folders, dir)
	base := "/scopes/shared/folders/" + folder.ID.String()
	series := base + "/shows/tt0950000"
	admin, viewer := api.signedIn("root", true), api.signedIn("viewer", false)
	numbering := series + "/numbering"
	perSeason := map[string]string{"numbering": "per_season"}
	expectRequest(t, viewer, http.MethodPut, numbering, perSeason, http.StatusForbidden)
	expectRequest(t, admin, http.MethodPut, numbering, perSeason, http.StatusOK)
	expectRequest(t, admin, http.MethodPut, numbering, map[string]string{}, http.StatusBadRequest)
	groups := expectRequest(t, admin, http.MethodGet, series+"/groups", nil, http.StatusOK)
	if list, ok := groups["groups"].([]any); !ok || len(list) != 0 || groups["lookup"] != "no_key" {
		t.Fatalf("groups without a key: %v", groups)
	}
	order := map[string]string{"numbering": "order", "group": "disc"}
	expectRequest(t, admin, http.MethodPut, numbering, order, http.StatusConflict)

	var list struct{ Shows []folderShowJSON }
	if status := admin.raw(http.MethodGet, base+"/shows", "", &list); status != http.StatusOK || len(list.Shows) != 1 {
		t.Fatalf("shows: %d %+v", status, list)
	}
	got := list.Shows[0]
	if got.Numbering != "per_season" || got.Mapped != 1 || len(got.Unmapped) != 1 {
		t.Fatalf("numbering after refused edits: %+v", got)
	}
	if file := got.Unmapped[0]; file.Path != show+"/S02E03.mkv" || file.Reason != "outside_season" || file.Listed != (episodeNumberJSON{2, 4}) {
		t.Errorf("extra file: %+v", file)
	}
	unlisted := func(numbering string, episode int) {
		t.Helper()
		var result struct{ Shows []unlistedShowJSON }
		if status := admin.raw(http.MethodGet, base+"/unlisted", "", &result); status != http.StatusOK || len(result.Shows) != 1 {
			t.Fatalf("unlisted: %d %+v", status, result)
		}
		s := result.Shows[0]
		if s.Numbering != numbering || !s.Described || s.CatalogFirst == nil || *s.CatalogFirst != (episodeNumberJSON{1, 1}) ||
			s.CatalogLast == nil || *s.CatalogLast != (episodeNumberJSON{2, 3}) || len(s.Seasons) != 1 {
			t.Fatalf("catalog: %+v", s)
		}
		if season := s.Seasons[0]; season.Season != 2 || len(season.Files) != 1 || season.Files[0] != [2]int{episode, episode} ||
			len(season.Catalog) != 1 || season.Catalog[0] != [2]int{2, 3} {
			t.Errorf("%s: %+v", numbering, season)
		}
	}
	unlisted("per_season", 4)
	expectRequest(t, admin, http.MethodPut, numbering, map[string]string{"numbering": "catalog"}, http.StatusOK)
	unlisted("catalog", 1)

	settings := api.store.Settings()
	settings.TMDBKey = "test"
	if _, err := api.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	var available struct{ Groups []episodeGroupJSON }
	if status := admin.raw(http.MethodGet, series+"/groups", "", &available); status != http.StatusOK ||
		len(available.Groups) != 1 || available.Groups[0] != (episodeGroupJSON{ID: "disc", Name: "DVD order", Type: "dvd", Episodes: 3, Seasons: 2}) {
		t.Fatalf("available orders: %d %+v", status, available)
	}
}
