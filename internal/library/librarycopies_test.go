package library

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/stremio"
)

// copiesXtream is an Xtream account (user / secret) of movies and one
// series, counting the details asked of each title.
type copiesXtream struct {
	url   string
	mu    sync.Mutex
	asked map[string]int
}

func newCopiesXtream(t *testing.T) *copiesXtream {
	t.Helper()
	p := &copiesXtream{asked: map[string]int{}}
	movie := func(id int, name, category, tmdb, extension string) map[string]any {
		return map[string]any{"stream_id": id, "name": name, "category_id": category, "tmdb": tmdb, "container_extension": extension}
	}
	// The TMDB id get_vod_info gives each movie.
	detailed := map[string]string{"51": "434343", "52": "434343", "53": "777", "56": "999"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.URL.Path != "/player_api.php" || query.Get("username") != "user" || query.Get("password") != "secret" {
			http.NotFound(w, r)
			return
		}
		var answer any
		switch action := query.Get("action"); action {
		case "":
			answer = map[string]any{"user_info": map[string]any{"auth": 1, "allowed_output_formats": []string{"ts"}}}
		case "get_vod_categories":
			answer = []any{map[string]any{"category_id": "1", "category_name": "4K Movies"}, map[string]any{"category_id": "2", "category_name": "Movies"}}
		case "get_series_categories":
			answer = []any{map[string]any{"category_id": "3", "category_name": "Shows"}}
		case "get_vod_streams":
			answer = []any{
				movie(51, "EN - Mesa (2021) 4K", "1", "434343", "mkv"),
				// Of the same name and year, without an id: its details
				// tell it is the same movie, and another's.
				movie(52, "FR - Mesa (2021) FHD", "2", "", "mp4"),
				movie(56, "DE - Mesa (2021)", "2", "", "mp4"),
				// Of the same name, another year.
				movie(53, "EN - Mesa (1990)", "2", "", "mp4"),
				// A camera copy, and a second English 4K.
				movie(54, "EN - Mesa (2021) HDCAM", "2", "434343", "mkv"),
				movie(55, "EN - Mesa (2021) 4K", "2", "434343", "mkv"),
			}
		case "get_series":
			answer = []any{map[string]any{"series_id": 71, "name": "EN - Brindle Coast (2019)", "category_id": "3", "tmdb": "4100", "last_modified": "1"}}
		case "get_vod_info", "get_series_info":
			id := query.Get("vod_id") + query.Get("series_id")
			p.mu.Lock()
			p.asked[id]++
			p.mu.Unlock()
			if action == "get_vod_info" {
				answer = map[string]any{"info": map[string]any{"tmdb_id": detailed[id]}, "movie_data": map[string]any{"stream_id": id}}
				break
			}
			// The provider lists a two-part episode as one: its third
			// episode is the library's fourth, a week later.
			episodes := []any{}
			for e, aired := range map[int]string{1: "2019-03-01", 2: "2019-03-08", 3: "2019-03-22"} {
				title := fmt.Sprintf("Brindle Coast S01E%02d", e)
				if e == 3 {
					title += " - Four"
				}
				episodes = append(episodes, map[string]any{"id": 7100 + e, "episode_num": e, "season": 1, "container_extension": "mkv",
					"title": title, "info": map[string]any{"releasedate": aired}})
			}
			answer = map[string]any{"info": map[string]any{"tmdb_id": "4100"}, "episodes": map[string]any{"1": episodes}}
		default:
			answer = []any{}
		}
		_ = json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(server.Close)
	p.url = server.URL
	return p
}

// details counts the details asked of a title.
func (p *copiesXtream) details(id string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked[id]
}

// An Xtream source that offers its copies of the other libraries' titles
// gives an addon catalog's movie the entries of its TMDB id, and those of
// its name and year whose details give it, one per audio language and
// quality, without the camera copy; not a namesake of another year, nor
// one whose details give another id. An episode gets its series' copy
// once the series' details are read. A user the source is not used by
// gets none, nor does anyone once the option is off.
func TestASourceOffersItsCopiesOfTheLibrarysTitles(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	other, err := e.users.CreateUser(ctx, accounts.NewUser{Name: "other", Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	mesa := stremio.Meta{ID: "tt5000", Type: "movie", Name: "Mesa", ReleaseInfo: "2021", TmdbID: "434343"}
	coast := stremio.Meta{ID: "tt5100", Type: "series", Name: "Brindle Coast", ReleaseInfo: "2019-", TmdbID: "4100",
		Videos: []stremio.Video{{ID: "tt5100:1:1", Season: 1, Episode: 1, Title: "One", Released: "2019-03-01T00:00:00.000Z"},
			{ID: "tt5100:1:2", Season: 1, Episode: 2, Title: "Two", Released: "2019-03-08T00:00:00.000Z"},
			{ID: "tt5100:1:3", Season: 1, Episode: 3, Title: "Three", Released: "2019-03-15T00:00:00.000Z"}}}
	e.install(addons.Shared(), &fakeAddon{
		manifest: stremio.Manifest{ID: "cinemeta", Name: "Catalog", Version: "1", Types: []string{"movie", "series"},
			Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}},
			Catalogs:  []stremio.Catalog{{Type: "movie", ID: "top", Name: "Top"}, {Type: "series", ID: "shows", Name: "Shows"}}},
		catalogs: map[string][]stremio.Meta{"movie/top": {mesa}, "series/shows": {{ID: coast.ID, Type: "series", Name: coast.Name}}},
		metas:    map[string]stremio.Meta{"movie/tt5000": mesa, "series/tt5100": coast},
	})
	channels := iptv.New(e.service.db, e.addons, stremio.NewClient("test"), slog.New(slog.NewTextHandler(io.Discard, nil)), e.users.Settings)
	e.service.UseIPTV(channels)
	provider := newCopiesXtream(t)
	on, off := true, false
	source, err := channels.Add(ctx, addons.Shared(), iptv.NewSource{Name: "Box", Account: iptv.Account{Kind: addons.KindXtream,
		Server: provider.url, Username: "user", Password: "secret"}, Options: &iptv.OptionsPatch{LiveTv: &off, Movies: &on, Series: &on,
		LibraryVersions: &on}, UsedBy: addons.UsedBy{Listed: true, Users: []accounts.ID{e.member.ID}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	movie := e.children(e.member, "Top", 0, 10).Items[0].ID
	urls := func(user accounts.User, id accounts.ID) []string {
		t.Helper()
		versions, err := e.service.Versions(ctx, user, id)
		if err != nil {
			t.Fatal(err)
		}
		var found []string
		for _, v := range versions {
			found = append(found, strings.TrimPrefix(v.URL, provider.url)+" "+v.Name)
		}
		return found
	}
	eventually := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}

	// The movie's TMDB id in the list: a copy at once. The entries of its
	// name and year are confirmed in the background.
	first := "/movie/user/secret/51.mkv Box · 4K · 4K Movies · English"
	if got := urls(e.member, movie); !slices.Equal(got, []string{first}) {
		t.Fatalf("the movie's versions, first: %q", got)
	}
	eventually("the details of the entries of the same name", func() bool { return provider.details("52") == 1 && provider.details("56") == 1 })
	want := []string{first, "/movie/user/secret/52.mp4 Box · FHD · Movies · French"}
	eventually("the confirmed copy", func() bool { return slices.Equal(urls(e.member, movie), want) })
	if provider.details("53") != 0 || provider.details("51") != 0 {
		t.Errorf("details asked of the namesake of another year, or of the copy by its id: %v", provider.asked)
	}
	if got := urls(e.member, movie); !slices.Equal(got, want) || provider.details("52") != 1 || provider.details("56") != 1 {
		t.Errorf("listed again: %q, details asked %v", got, provider.asked)
	}

	// An episode: its series' details are read once, in the background.
	// The provider's third episode, a week later and of another title,
	// is another episode: the library's third gets no copy.
	shows := e.children(e.member, "Shows", 0, 10).Items
	episodes, err := e.service.Episodes(ctx, e.member, shows[0].ID, nil)
	if err != nil || len(episodes) != 3 {
		t.Fatalf("episodes: %v %v", names(episodes), err)
	}
	second, third := episodes[1].ID, episodes[2].ID
	_ = urls(e.member, second)
	episode := []string{"/series/user/secret/7102.mkv Box · Shows · English"}
	eventually("the episode's copy", func() bool { return slices.Equal(urls(e.member, second), episode) })
	if provider.details("71") != 1 {
		t.Errorf("the series' details asked %d times", provider.details("71"))
	}
	if got := urls(e.member, third); len(got) != 0 {
		t.Errorf("the episode the provider's numbers shifted: %q", got)
	}

	// A user the source is not used by.
	if got := urls(other, movie); len(got) != 0 {
		t.Errorf("a user without the source: %q", got)
	}

	// The option off.
	if err := channels.Update(ctx, addons.Shared(), source.ID, iptv.Changes{Options: &iptv.OptionsPatch{LibraryVersions: &off}}, false); err != nil {
		t.Fatal(err)
	}
	if got, again := urls(e.member, movie), urls(e.member, second); len(got) != 0 || len(again) != 0 {
		t.Errorf("the option off: %q and %q", got, again)
	}
}

// An IPTV source is asked no copies of a special: catalogs and providers
// number specials differently. A regular episode is asked by its numbers
// and its air date.
func TestSpecialsAreAskedNoCopies(t *testing.T) {
	t.Parallel()
	s := &Service{}
	series := &stremio.Meta{ID: "tt5100", Type: "series", Name: "Brindle Coast", ReleaseInfo: "2019-",
		Videos: []stremio.Video{{Season: 0, Episode: 1, Released: "2018-12-24T00:00:00.000Z"}, {Season: 1, Episode: 1, Released: "2019-03-01T00:00:00.000Z"}}}
	episode := func(season int) target {
		return target{kind: KindEpisode, metaType: "series", id: fmt.Sprintf("tt5100:%d:1", season), name: "Brindle Coast", season: season, episode: 1,
			described: series}
	}
	if request := s.copyRequest(t.Context(), view{}, episode(0), nil); request != nil {
		t.Errorf("a special is asked: %+v", request)
	}
	request := s.copyRequest(t.Context(), view{}, episode(1), nil)
	want := iptv.CopyID(iptv.Wanted{Type: "series", IMDb: "tt5100", Name: "Brindle Coast", Year: 2019, Season: 1, Episode: 1, Aired: "2019-03-01"})
	if request == nil || request.id != want {
		t.Errorf("a regular episode is asked %+v, want %q", request, want)
	}
}
