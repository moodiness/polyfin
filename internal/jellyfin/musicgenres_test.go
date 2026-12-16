package jellyfin

import (
	"slices"
	"testing"
)

// TestMusicAppsListTheGenresOfAMusicLibrary replays the genres tab of
// music apps on a music folder whose songs are tagged with genres: /Genres
// with the library as parent, as they ask, and /MusicGenres, as
// jellyfin-web asks, list its genres of music with their counts, sorted
// and paged; a genre's albums are then listed by its identifier.
func TestMusicAppsListTheGenresOfAMusicLibrary(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, true)
	user := s.user("listener", nil)
	token := s.signIn("listener", "phone")
	var views QueryResult
	s.get(t, "/UserViews", token, &views)
	records := ""
	for _, view := range views.Items {
		if view.Name == "Records" {
			records = view.Id
		}
	}
	if records == "" {
		t.Fatalf("views: %v", itemNames(views.Items))
	}
	genres := func(path string) QueryResult {
		t.Helper()
		var page QueryResult
		s.get(t, path, token, &page)
		return page
	}
	tab := "/Genres?ParentId=" + records + "&userId=" + user.ID.String() + "&SortBy=SortName&SortOrder=Ascending" +
		"&Fields=PrimaryImageAspectRatio,ItemCounts&StartIndex=0&Limit=100"
	for _, path := range []string{tab, "/MusicGenres?ParentId=" + records + "&Fields=ItemCounts", "/MusicGenres?Fields=ItemCounts"} {
		page := genres(path)
		if got := itemNames(page.Items); !slices.Equal(got, []string{"Ambient", "Metal"}) || page.TotalRecordCount != 2 {
			t.Errorf("%s: %v of %d", path, got, page.TotalRecordCount)
			continue
		}
		ambient, metal := page.Items[0], page.Items[1]
		if ambient.Type != "MusicGenre" || *ambient.SongCount != 3 || *ambient.AlbumCount != 2 || *metal.SongCount != 1 || *metal.AlbumCount != 1 {
			t.Errorf("%s: %s %d songs %d albums, %d and %d", path, ambient.Type, *ambient.SongCount, *ambient.AlbumCount,
				*metal.SongCount, *metal.AlbumCount)
		}
	}
	page := genres(tab)
	if len(page.Items) != 2 {
		t.Fatalf("the genres tab: %v", itemNames(page.Items))
	}
	if *page.Items[0].ArtistCount != 2 || *page.Items[1].ArtistCount != 1 {
		t.Errorf("artists: %d and %d", *page.Items[0].ArtistCount, *page.Items[1].ArtistCount)
	}
	for path, want := range map[string][]string{
		"/Genres?ParentId=" + records + "&SortBy=SortName&SortOrder=Descending": {"Metal", "Ambient"},
		"/Genres?ParentId=" + records + "&SortBy=SortName&StartIndex=1&Limit=1": {"Metal"},
		"/Genres?ParentId=" + records + "&NameStartsWith=a":                     {"Ambient"},
		"/MusicGenres?ParentId=" + records + "&searchTerm=met":                  {"Metal"},
	} {
		if got := itemNames(genres(path).Items); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
	}
	ambient := page.Items[0].Id
	var albums QueryResult
	s.get(t, "/Users/"+user.ID.String()+"/Items?ParentId="+records+"&GenreIds="+ambient+"&IncludeItemTypes=MusicAlbum&Recursive=true&SortBy=SortName",
		token, &albums)
	if got := itemNames(albums.Items); !slices.Equal(got, []string{"Echo Valley", "Sine Studies"}) {
		t.Errorf("the albums of Ambient: %v", got)
	}
}
