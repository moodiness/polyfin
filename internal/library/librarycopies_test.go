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
	"github.com/moodiness/polyfin/internal/tmdb"
)

// copiesXtream is an Xtream account (user / secret) of movies and one
// series, counting the details asked of each title.
type copiesXtream struct {
	url   string
	mu    sync.Mutex
	asked map[string]int
}

func newCopiesXtream(t *testing.T, movies ...map[string]any) *copiesXtream {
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
			if len(movies) > 0 {
				answer = movies
				break
			}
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

// A catalog no longer returns a movie it listed by IMDb. The only
// playable result is an Xtream file listed by TMDB, even in its details.
func TestKeptMovieFindsItsXtreamVersion(t *testing.T) {
	t.Parallel()
	for _, first := range []string{"search", "play", "edited", "ambiguous", "offline", "conflict", "two files", "other year", "known"} {
		t.Run(first, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			e := newEnv(t)
			mesa := stremio.Meta{ID: "tt0005000", Type: "movie", Name: "Mesa", ReleaseInfo: "2021"}
			finder := searchAddon("finder", "Finder", true)
			finder.catalogs["movie/finder_search"] = []stremio.Meta{mesa}
			finder.metas = map[string]stremio.Meta{"movie/" + mesa.ID: mesa}
			e.install(addons.Shared(), finder)
			search := func(term string) []Item {
				t.Helper()
				found, err := e.service.Search(ctx, e.member, term, []Kind{KindMovie}, 100)
				if err != nil {
					t.Fatal(err)
				}
				return found
			}
			found := search("Mes")
			if len(found) != 1 {
				t.Fatalf("first search: %v", names(found))
			}
			kept := found[0].ID
			finder.mu.Lock()
			delete(finder.catalogs, "movie/finder_search")
			finder.mu.Unlock()
			channels := iptv.New(e.service.db, e.addons, stremio.NewClient("test"), slog.New(slog.DiscardHandler), e.users.Settings)
			e.service.UseIPTV(channels)
			name := "Mesa (2021)"
			if first == "other year" {
				name = "Mesa (1990)"
			}
			movies := []map[string]any{{"stream_id": 51, "name": name, "category_id": "1", "tmdb": "434343", "container_extension": "mkv"}}
			if first == "two files" {
				movies = append(movies, map[string]any{"stream_id": 52, "name": "FR - Mesa (2021) FHD", "category_id": "2", "tmdb": "434343", "container_extension": "mp4"})
			}
			provider := newCopiesXtream(t, movies...)
			on, off := true, false
			source, err := channels.Add(ctx, addons.Shared(), iptv.NewSource{Name: "Box", Account: iptv.Account{Kind: addons.KindXtream,
				Server: provider.url, Username: "user", Password: "secret"}, Options: &iptv.OptionsPatch{LiveTv: &off, Movies: &on, Series: &off,
				LibraryVersions: &on}, UsedBy: addons.UsedBy{Listed: true, Users: []accounts.ID{e.member.ID}}}, false)
			if err != nil {
				t.Fatal(err)
			}
			playable := func(user accounts.User) bool {
				t.Helper()
				versions, err := e.service.Versions(ctx, user, kept)
				if err != nil {
					t.Fatal(err)
				}
				return len(versions) == 1 && versions[0].URL == provider.url+"/movie/user/secret/51.mkv"
			}
			if items := search("Mesa"); len(items) != len(movies)+1 {
				t.Fatalf("without a mapping: %v", names(items))
			}
			if playable(e.member) {
				t.Fatal("the name and year alone matched")
			}
			fake := newFakeCreditsTMDB(t)
			if first == "known" {
				// A previously confirmed pair needs no key or online lookup.
				if err := e.service.keepIMDb(ctx, tmdbTitle{tmdb.Movie, 434343}, mesa.ID, true); err != nil {
					t.Fatal(err)
				}
			} else if first == "edited" || first == "two files" || first == "other year" {
				editIDs(t, e.service, KindMovie, mesa, new("434343"), nil)
			} else {
				fake.movie(mesa.ID, 434343, nil, nil)
				if first == "offline" {
					fake.failing["/find/"+mesa.ID] = true
				}
				if first == "conflict" {
					if err := e.service.keepIMDb(ctx, tmdbTitle{tmdb.Movie, 434343}, "tt7654321", true); err != nil {
						t.Fatal(err)
					}
				}
				if first == "ambiguous" {
					fake.finds[mesa.ID]["movie_results"] = []any{map[string]int{"id": 434343}, map[string]int{"id": 123}}
				}
				client := tmdb.New(fake.URL+"/3", fake.URL+"/img/", "test", e.users.Settings)
				e.service.UseTMDB(client)
				queue := tmdb.NewQueue(client, tmdb.QueueOptions{Interval: time.Millisecond, PassCheck: time.Hour})
				t.Cleanup(queue.Close)
				e.service.UseTitleCredits(queue)
				e.setting(func(s *accounts.Settings) { s.TMDBKey = "test" })
				if first == "play" {
					// A loaded builder may finish the lookup after the
					// first request's deadline.
					_ = playable(e.member)
				} else {
					_ = search("Mesa")
				}
				if err := queue.Settled(ctx); err != nil {
					t.Fatal(err)
				}
				if first == "play" && !playable(e.member) {
					t.Error("opening the original movie found no file")
				}
				if n := len(fake.requests("/3/find/" + mesa.ID)); n != 1 {
					t.Errorf("got %d IMDb lookups", n)
				}
			}
			items := search("Mesa")
			if first == "two files" || first == "other year" {
				if len(items) != len(movies)+1 {
					t.Errorf("a distinct entry disappeared: %v", names(items))
				}
				return
			}
			if first == "offline" || first == "ambiguous" || first == "conflict" {
				if len(items) != 2 || playable(e.member) {
					t.Fatal("an ambiguous result joined the movies")
				}
				return
			}
			if len(items) != 1 || items[0].ID != kept || !playable(e.member) {
				t.Errorf("want the original item and its file, got %v, playable %t", names(items), playable(e.member))
			}
			raw, _, err := e.service.searchFor(ctx, e.member, "Mesa", []Kind{KindMovie}, 100, searchOptions{copies: true})
			if err != nil || len(raw) != 2 {
				t.Errorf("availability lost a source: %v, %v", names(raw), err)
			}
			if playable(e.admin) {
				t.Fatal("another user gained the file")
			}
			if err := channels.Update(ctx, addons.Shared(), source.ID, iptv.Changes{Options: &iptv.OptionsPatch{LibraryVersions: &off}}, false); err != nil {
				t.Fatal(err)
			}
			if len(search("Mesa")) != 2 || playable(e.member) {
				t.Error("disabling copies did not restore separate results")
			}
		})
	}
}
