package jellyfin

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/localfiles"
	"github.com/moodiness/polyfin/internal/stremio"
)

func TestHomeVideoDirectories(t *testing.T) {
	t.Parallel()
	var folders *localfiles.Service
	s := newProbingServer(t, 10, "ffprobe-not-installed", func(o *Options, pool *pgxpool.Pool) {
		folders = localfiles.New(pool, addons.New(pool, stremio.NewClient("test")), o.Library, o.Logger, o.Accounts.Settings, nil)
		t.Cleanup(folders.Close)
		o.Library.UseLocal(folders)
	})
	s.user("viewer", nil)
	token := s.signIn("viewer", "tv")
	dir := t.TempDir()
	write := func(rel, data string) {
		t.Helper()
		file := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("F-E/tvshow.nfo", "<tvshow><title>Formula E</title><originaltitle>F-E</originaltitle><year>2026</year><genre>Sport</genre></tvshow>")
	write("F-E/2025-26/season.nfo", "<season><title>Season 12</title><seasonnumber>2026</seasonnumber><plot>From December to August</plot></season>")
	for _, name := range []string{"folder", "backdrop", "banner"} {
		write("F-E/"+name+".jpg", string(jpegOf(t, 80, 60)))
	}
	const race = "F-E/2025-26/1 Spring/"
	write(race+"a.mp4", "second")
	write(race+"a.nfo", "<episodedetails><title>Final</title><episode>2</episode><season>2026</season></episodedetails>")
	write(race+"b.mp4", "first")
	write(race+"b.nfo", "<episodedetails><title>São Paulo</title><episode>1</episode></episodedetails>")
	write("No videos/season.nfo", "<season><title>Hidden</title></season>")
	source, err := folders.Add(t.Context(), localfiles.NewFolder{Name: "Racing", Path: dir, Kind: localfiles.KindHomeVideos})
	if err != nil {
		t.Fatal(err)
	}
	scan := func() {
		t.Helper()
		if err := folders.Scan(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
	}
	scan()
	var views QueryResult
	s.get(t, "/UserViews", token, &views)
	var root string
	for _, v := range views.Items {
		if v.Name == "Racing" {
			root = v.Id
		}
	}
	if root == "" {
		t.Fatal("missing Racing library")
	}
	list := func(parent, extra string) QueryResult {
		t.Helper()
		var result QueryResult
		route := "/Items?ParentId=" + parent + "&Fields=OriginalTitle,Overview,Genres,ParentId,ChildCount,RecursiveItemCount" + extra
		if code := s.get(t, route, token, &result); code != http.StatusOK {
			t.Fatalf("listing %s: %d", parent, code)
		}
		return result
	}
	folder := func(parent, name string) BaseItemDto {
		t.Helper()
		page := list(parent, "&Recursive=false&IncludeItemTypes=Folder,Photo,PhotoAlbum,Video")
		if page.TotalRecordCount != 1 || len(page.Items) != 1 || !page.Items[0].IsFolder || page.Items[0].Type != "Folder" ||
			page.Items[0].ParentId != parent || page.Items[0].Name != name {
			t.Fatalf("expected folder %s, got %+v", name, page)
		}
		return page.Items[0]
	}
	show := folder(root, "Formula E")
	if show.OriginalTitle != "F-E" || show.Genres == nil || !slices.Equal(*show.Genres, []string{"Sport"}) ||
		show.ProductionYear == nil || *show.ProductionYear != 2026 || show.ImageTags["Primary"] == "" || show.ImageTags["Banner"] == "" ||
		len(show.BackdropImageTags) != 1 || show.RecursiveItemCount == nil || *show.RecursiveItemCount != 2 {
		t.Fatalf("show metadata: %+v", show)
	}
	if code, b := s.call(http.MethodGet, "/Items/"+show.Id+"/Images/Primary", app("tv", token), nil); code != http.StatusOK || len(b) == 0 {
		t.Fatalf("poster: %d", code)
	}
	if code, _ := s.call(http.MethodGet, "/Items/"+show.Id+"/Images/Primary?tag="+show.ImageTags["Primary"], "", nil); code != http.StatusOK {
		t.Fatalf("tagged poster: %d", code)
	}
	if code, _ := s.call(http.MethodGet, "/Items/"+show.Id+"/Images/Primary?tag=wrong", "", nil); code != http.StatusNotFound {
		t.Fatalf("poster with a wrong tag: %d", code)
	}
	season := folder(show.Id, "Season 12")
	if season.Overview == nil || *season.Overview != "From December to August" || season.IndexNumber == nil || *season.IndexNumber != 2026 {
		t.Fatalf("season metadata: %+v", season)
	}
	spring := folder(season.Id, "1 Spring")
	page := list(spring.Id, "&Limit=1")
	if page.TotalRecordCount != 2 || len(page.Items) != 1 || page.Items[0].Name != "São Paulo" ||
		page.Items[0].Type != "Video" || page.Items[0].IndexNumber == nil || *page.Items[0].IndexNumber != 1 ||
		page.Items[0].ParentIndexNumber == nil || *page.Items[0].ParentIndexNumber != 2026 {
		t.Fatalf("season order and page: %+v", page)
	}
	first := page.Items[0].Id
	if page := list(spring.Id, "&StartIndex=1"); len(page.Items) != 1 || page.Items[0].Name != "Final" {
		t.Fatalf("second video: %+v", page)
	}
	for _, q := range []string{"&IncludeItemTypes=Video", "&Recursive=true&IncludeItemTypes=Video"} {
		page := list(root, q)
		if len(page.Items) != 2 ||
			!slices.ContainsFunc(page.Items, func(i BaseItemDto) bool {
				return i.Id == first && i.ParentId == spring.Id && i.IndexNumber != nil && *i.IndexNumber == 1
			}) {
			t.Fatalf("flat listing: %+v", page)
		}
	}
	if page := list(show.Id, "&Recursive=true&IncludeItemTypes=Video&SearchTerm=Final"); len(page.Items) != 1 || page.Items[0].Name != "Final" {
		t.Fatalf("nested search: %+v", page)
	}
	var latest []BaseItemDto
	s.get(t, "/Items/Latest?ParentId="+show.Id+"&Fields=ParentId&Limit=1", token, &latest)
	if len(latest) != 1 || latest[0].ParentId != spring.Id {
		t.Fatalf("nested latest: %+v", latest)
	}
	var selected QueryResult
	s.get(t, "/Items?Ids="+spring.Id+","+show.Id, token, &selected)
	if len(selected.Items) != 2 || selected.Items[0].Id != spring.Id || selected.Items[1].Id != show.Id {
		t.Fatalf("folder identifiers: %+v", selected)
	}
	var details BaseItemDto
	if code := s.get(t, "/Items/"+first, token, &details); code != 200 || details.ParentId != spring.Id ||
		details.IndexNumber == nil || *details.IndexNumber != 1 {
		t.Fatalf("details: %d %+v", code, details)
	}
	var parents []BaseItemDto
	s.get(t, "/Items/"+first+"/Ancestors", token, &parents)
	if len(parents) != 4 || parents[0].Id != spring.Id || parents[3].Id != root {
		t.Fatalf("ancestors: %+v", parents)
	}
	if status, body := s.call(http.MethodPost, "/UserPlayedItems/"+first, app("tv", token), nil); status != http.StatusOK {
		t.Fatalf("played: %d %s", status, body)
	}
	played := list(show.Id, "&Recursive=true&IncludeItemTypes=Video&IsPlayed=true")
	if len(played.Items) != 1 || played.Items[0].Id != first {
		t.Errorf("played in nested directories: %v", itemNames(played.Items))
	}
	for _, test := range []struct {
		name   string
		change func(*accounts.UserChanges)
	}{
		{"child", func(c *accounts.UserChanges) { c.Parental = &accounts.ParentalControl{BlockUnrated: []string{"Other"}} }},
		{"hidden", func(c *accounts.UserChanges) { c.HiddenLibraries = &[]accounts.ID{mustID(t, root)} }},
	} {
		s.user(test.name, test.change)
		restricted := s.signIn(test.name, "tv")
		for _, route := range []string{"/Items/" + show.Id, "/Items?ParentId=" + spring.Id, "/Items/" + show.Id + "/Images/Primary"} {
			if code, _ := s.call(http.MethodGet, route, app("tv", restricted), nil); code == 200 {
				t.Errorf("%s reached %s", test.name, route)
			}
		}
	}
	write("F-E/2025-26/season.nfo", "<season><title>Renamed season</title></season>")
	scan()
	if renamed := folder(show.Id, "Renamed season"); renamed.Id != season.Id {
		t.Fatal("changing the season title changed the folder ID")
	}
}
