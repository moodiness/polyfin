package jellyfin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/addons"
)

// namesakesAddon is an Eclipse addon whose search finds, under an
// artist's name, an account named after them, listed first, whose page it
// cannot give (HTTP 500), as some addons find accounts and channels named
// after artists. "Tide" is the band of the song Undertow, on Low Water;
// "Orrin Vale", of the song and album Copper Fields, has only such an
// account. bandFirst lists the band before the account. Once moved is set,
// the band's page is at another identifier, which the search finds, and
// lists one more album: the first one's page answers HTTP 500. pages
// counts the requests for each artist page.
type namesakesAddon struct {
	url       string
	bandFirst atomic.Bool
	moved     atomic.Bool
	mu        sync.Mutex
	pages     map[string]int
}

func newNamesakesAddon(t *testing.T) *namesakesAddon {
	t.Helper()
	a := &namesakesAddon{pages: map[string]int{}}
	undertow := map[string]any{"id": "undertow", "title": "Undertow", "artist": "Tide", "album": "Low Water", "albumId": "low-water", "duration": 200}
	copper := map[string]any{"id": "copper", "title": "Copper Fields", "artist": "Orrin Vale", "album": "Copper Fields", "albumId": "copper-fields",
		"duration": 180}
	lowWater := map[string]any{"id": "low-water", "title": "Low Water", "artist": "Tide", "year": "2020"}
	springTide := map[string]any{"id": "spring-tide", "title": "Spring Tide", "artist": "Tide", "year": "2026"}
	copperFields := map[string]any{"id": "copper-fields", "title": "Copper Fields", "artist": "Orrin Vale", "year": "2019"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		band, albums := "tide", []any{lowWater}
		if a.moved.Load() {
			band, albums = "tide-2", []any{springTide, lowWater}
		}
		switch {
		case r.URL.Path == "/manifest.json":
			answer(map[string]any{"id": "com.example.namesakes", "name": "Namesakes", "version": "1.0.0",
				"resources": []string{"search", "stream", "catalog"}, "types": []string{"track", "album", "artist"}})
		case r.URL.Path == "/search":
			switch q := strings.ToLower(r.URL.Query().Get("q")); {
			case strings.Contains(q, "tide") || strings.Contains(q, "undertow"):
				artists := []any{map[string]string{"id": "tide-account", "name": "Tide"}, map[string]string{"id": band, "name": "Tide"}}
				if a.bandFirst.Load() {
					slices.Reverse(artists)
				}
				answer(map[string]any{"tracks": []any{undertow}, "albums": []any{lowWater}, "artists": artists})
			case strings.Contains(q, "orrin") || strings.Contains(q, "copper"):
				answer(map[string]any{"tracks": []any{copper}, "albums": []any{copperFields},
					"artists": []any{map[string]string{"id": "orrin-account", "name": "Orrin Vale"}}})
			default:
				answer(map[string]any{})
			}
		case strings.HasPrefix(r.URL.Path, "/artist/"):
			id := strings.TrimPrefix(r.URL.Path, "/artist/")
			a.mu.Lock()
			a.pages[id]++
			a.mu.Unlock()
			if id != band {
				http.Error(w, "not an artist", http.StatusInternalServerError)
				return
			}
			answer(map[string]any{"id": id, "name": "Tide", "topTracks": []any{undertow}, "albums": albums})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	a.url = server.URL + "/manifest.json"
	return a
}

// asked returns how many times the page of the artist id was asked for.
func (a *namesakesAddon) asked(id string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pages[id]
}

// namesakesServer is a test server with the namesakes addon installed for
// every user, and the token of a user.
func namesakesServer(t *testing.T) (testServer, *namesakesAddon, string) {
	t.Helper()
	s := newTestServer(t, 10)
	s.user("listener", nil)
	addon := newNamesakesAddon(t)
	if _, err := s.addons.Install(t.Context(), addons.Shared(), addon.url, false); err != nil {
		t.Fatal(err)
	}
	return s, addon, s.signIn("listener", "web")
}

// songArtist is the artist of the first song a search for term finds, as
// an app opens them from the song.
func songArtist(t *testing.T, s testServer, token, term string) string {
	t.Helper()
	var songs QueryResult
	s.get(t, "/Items?searchTerm="+term+"&IncludeItemTypes=Audio&Recursive=true", token, &songs)
	if len(songs.Items) == 0 || songs.Items[0].ArtistItems == nil || len(*songs.Items[0].ArtistItems) != 1 {
		t.Fatalf("songs found for %q: %+v", term, songs.Items)
	}
	return (*songs.Items[0].ArtistItems)[0].Id
}

// artistPage lists an artist's albums as music apps ask for them, and the
// album count of their details, which the web player shows their albums
// by.
func artistPage(t *testing.T, s testServer, token, artist string) ([]string, int) {
	t.Helper()
	var albums QueryResult
	s.get(t, "/Items?AlbumArtistIds="+artist+"&IncludeItemTypes=MusicAlbum&Recursive=true", token, &albums)
	var details BaseItemDto
	s.get(t, "/Items/"+artist, token, &details)
	return itemNames(albums.Items), countOf(details.AlbumCount)
}

// countOf is a count an item gives, -1 when it gives none.
func countOf(count *int) int {
	if count == nil {
		return -1
	}
	return *count
}

// A song's artist opens the page of the first artist of their name whose
// page the addon gives, passing over an account of that name listed
// before them, whose page it cannot give.
func TestASongsArtistOpensThePageOfTheArtistOfTheirName(t *testing.T) {
	t.Parallel()
	s, addon, token := namesakesServer(t)
	artist := songArtist(t, s, token, "undertow")
	for range 2 {
		if albums, count := artistPage(t, s, token, artist); !slices.Equal(albums, []string{"Low Water"}) || count != 1 {
			t.Fatalf("Tide's albums: %v, %d counted, want [Low Water], 1", albums, count)
		}
	}
	if asked := addon.asked("tide-account"); asked != 1 {
		t.Errorf("the account's page was asked for %d times, want once", asked)
	}
}

// An artist of whose name the addon gives no page shows the albums and
// songs its search finds by that name, from a song as from the artists
// the search lists, and the page the addon could not give is not asked
// for again meanwhile.
func TestAnArtistWithoutAPageShowsWhatTheSearchFindsByTheirName(t *testing.T) {
	t.Parallel()
	s, addon, token := namesakesServer(t)
	var listed QueryResult
	s.get(t, "/Artists?searchTerm=orrin", token, &listed)
	if len(listed.Items) != 1 {
		t.Fatalf("artists found: %+v", listed.Items)
	}
	for _, artist := range []string{songArtist(t, s, token, "copper"), listed.Items[0].Id} {
		for range 2 {
			if albums, count := artistPage(t, s, token, artist); !slices.Equal(albums, []string{"Copper Fields"}) || count != 1 {
				t.Fatalf("Orrin Vale's albums: %v, %d counted, want [Copper Fields], 1", albums, count)
			}
		}
		var songs QueryResult
		s.get(t, "/Items?ArtistIds="+artist+"&IncludeItemTypes=Audio&Recursive=true", token, &songs)
		if got := itemNames(songs.Items); !slices.Equal(got, []string{"Copper Fields"}) {
			t.Errorf("Orrin Vale's songs: %v", got)
		}
	}
	if asked := addon.asked("orrin-account"); asked != 1 {
		t.Errorf("the account's page was asked for %d times, want once", asked)
	}
}

// An artist whose page the addon moved to another identifier is found
// again by name, once their page kept is due, and shows the albums of
// their new page.
func TestAnArtistWhosePageMovedIsFoundAgain(t *testing.T) {
	t.Parallel()
	s, addon, token := namesakesServer(t)
	addon.bandFirst.Store(true)
	var clock struct {
		sync.Mutex
		now time.Time
	}
	clock.now = time.Now()
	s.library.SetClock(func() time.Time {
		clock.Lock()
		defer clock.Unlock()
		return clock.now
	})
	artist := songArtist(t, s, token, "undertow")
	if albums, _ := artistPage(t, s, token, artist); !slices.Equal(albums, []string{"Low Water"}) {
		t.Fatalf("Tide's albums: %v", albums)
	}
	addon.moved.Store(true)
	// Past the time their page and the searches are kept.
	clock.Lock()
	clock.now = clock.now.Add(31 * time.Hour)
	clock.Unlock()
	if albums, count := artistPage(t, s, token, artist); !slices.Equal(albums, []string{"Spring Tide", "Low Water"}) || count != 2 {
		t.Fatalf("Tide's albums once moved: %v, %d counted, want [Spring Tide Low Water], 2", albums, count)
	}
}
