package iptv

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// An entry's name, else its category, tells its audio language by a code
// or a flag, and a tag in brackets, after a year or before the title marks
// a camera copy or a telesync; a title that is such a word is none.
func TestEntriesTellTheirLanguageAndLowQuality(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		raw, category, language string
		low                     bool
	}{
		{"EN - Mesa (2021) 4K", "Movies", "eng", false},
		{"|FR| Mesa (2021)", "", "fre", false},
		{"Mesa (2021) [MULTI]", "", "mul", false},
		{"Mesa (2021)", "DE| Action 1", "ger", false},
		{"Mesa (2021)", "🇮🇹 Film", "ita", false},
		{"Mesa (2021)", "Movies", "", false},
		{"MESA - Cold Front", "", "", false},
		{"EN - Mesa (2021) HDCAM", "", "eng", true},
		{"[CAM] Mesa", "", "", true},
		{"Mesa 2021 TS", "", "", true},
		{"Mesa [HDTS]", "", "", true},
		{"EN - Cam (2018)", "", "eng", false},
		{"Mesa.ts", "", "", false},
		{"CAM - Mesa (2021)", "", "", true},
		{"HDCAM - Mesa (2021)", "", "", true},
		{"HDTS | Mesa (2021)", "", "", true},
		{"EN - HDCAM - Mesa (2021)", "", "eng", true},
		{"Cam: Mesa (2021)", "", "", false},
		{"CAM (2018)", "", "", false},
	} {
		name, _ := titleName(c.raw)
		if language, low := entryLanguage(c.raw, c.category), lowQuality(c.raw, name); language != c.language || low != c.low {
			t.Errorf("%q in %q: %q, low quality %v; want %q, %v", c.raw, c.category, language, low, c.language, c.low)
		}
	}
}

// A copy's language reads as the version rules read it.
func TestCopiesNameTheirLanguage(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]string{"gre": "Greek", "fre": "French", "spa": "Spanish", "mul": "MULTI", "": ""} {
		if got := languageLabel(code); got != want {
			t.Errorf("%q: %q, want %q", code, got, want)
		}
	}
}

// The provider's episode of the numbers asked is the library's when their
// air dates are a few days apart at most; a provider whose numbers are
// shifted by a two-part episode gives another episode, a week apart.
// Titles decide nothing: a provider names episodes in its own language.
// A date one side does not give decides nothing either.
func TestShiftedEpisodesAreRefused(t *testing.T) {
	t.Parallel()
	w := Wanted{Type: typeSeries, Name: "Brindle Coast", Season: 1, Episode: 3, Aired: "2019-03-15"}
	for _, c := range []struct {
		name string
		e    episodeDetails
		same bool
	}{
		{"the same day", episodeDetails{Title: "Brindle Coast - S01E03 - The Long Night FHD", Released: "2019-03-15"}, true},
		{"a day later, elsewhere", episodeDetails{Released: "2019-03-16 20:00:00"}, true},
		{"three days later", episodeDetails{Released: "2019-03-18"}, true},
		{"no date", episodeDetails{Title: "Harbour Lights"}, true},
		{"a date that does not parse", episodeDetails{Released: "15/03/2019"}, true},
		{"another title, the same day", episodeDetails{Title: "Harbour Lights", Released: "2019-03-15"}, true},
		{"translated, the same day", episodeDetails{Title: "Chute libre", Released: "2019-03-15"}, true},
		{"four days later", episodeDetails{Released: "2019-03-19"}, false},
		{"a week later", episodeDetails{Title: "Brindle Coast S01E03", Released: "2019-03-22"}, false},
		{"a week earlier", episodeDetails{Released: "2019-03-08"}, false},
	} {
		if got := sameEpisode(w, c.e); got != c.same {
			t.Errorf("%s: %v, want %v", c.name, got, c.same)
		}
	}
	if !sameEpisode(Wanted{Name: "Brindle Coast"}, episodeDetails{Released: "2019-03-22"}) {
		t.Error("a library episode without a date refused the provider's")
	}
}

// copiesProvider is an Xtream account (user / secret) of the movies given,
// by key with their name and TMDB id, and of one series of TMDB id 4100
// whose details list a special and two episodes; it counts the details
// asked of each title, and holds the answers of get_vod_info until hold
// is closed, when given.
type copiesProvider struct {
	url   string
	mu    sync.Mutex
	asked map[string]int
}

func newCopiesProvider(t *testing.T, movies [][3]string, hold chan struct{}) *copiesProvider {
	t.Helper()
	p := &copiesProvider{asked: map[string]int{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		var answer any
		switch action := query.Get("action"); action {
		case "":
			answer = map[string]any{"user_info": map[string]any{"auth": 1}}
		case "get_vod_categories", "get_series_categories":
			answer = []any{map[string]any{"category_id": "1", "category_name": "All"}}
		case "get_vod_streams":
			list := []any{}
			for _, m := range movies {
				list = append(list, map[string]any{"stream_id": m[0], "name": m[1], "tmdb": m[2], "category_id": "1", "container_extension": "mkv"})
			}
			answer = list
		case "get_series":
			answer = []any{map[string]any{"series_id": "71", "name": "EN - Brindle Coast (2019)", "tmdb": "4100", "category_id": "1", "last_modified": "1"}}
		case "get_vod_info", "get_series_info":
			id := query.Get("vod_id") + query.Get("series_id")
			p.mu.Lock()
			p.asked[id]++
			p.mu.Unlock()
			if action == "get_series_info" {
				episode := func(id string, season, number int) map[string]any {
					return map[string]any{"id": id, "season": season, "episode_num": number, "container_extension": "mkv"}
				}
				answer = map[string]any{"info": map[string]any{"tmdb_id": "4100"}, "episodes": map[string]any{
					"0": []any{episode("7000", 0, 1)}, "1": []any{episode("7101", 1, 1), episode("7102", 1, 2)}}}
				break
			}
			if hold != nil {
				select {
				case <-hold:
				case <-r.Context().Done():
					return
				}
			}
			answer = map[string]any{"info": map[string]any{"tmdb_id": "434343"}, "movie_data": map[string]any{"container_extension": "mkv"}}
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
func (p *copiesProvider) details(id string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked[id]
}

// addCopies adds an Xtream source of p's movies and series, offering its copies
// as the option says.
func (e env) addCopies(p *copiesProvider, offer bool) accounts.ID {
	e.t.Helper()
	on, off := true, false
	return must(e.service.Add(e.t.Context(), addons.Shared(), NewSource{Name: "Box", Account: Account{Kind: addons.KindXtream, Server: p.url,
		Username: "user", Password: "secret"}, Options: &OptionsPatch{LiveTv: &off, Movies: &on, Series: &on, LibraryVersions: &offer}}, false)).ID
}

// The entries a title's ids name are read before its namesakes, however
// many come first. A special has no copies, though the provider's series
// has an episode of its numbers.
func TestCopiesOfTheTitlesIDsComeFirst(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	var movies [][3]string
	for i := range copyCandidates + 5 {
		movies = append(movies, [3]string{fmt.Sprint(100 + i), "EN - Home", ""})
	}
	p := newCopiesProvider(t, append(movies, [3]string{"900", "EN - Home (2015) 4K", "228161"}), nil)
	source := e.addCopies(p, true)
	streams := must(e.service.copyStreams(ctx, source, Wanted{Type: typeMovie, TMDB: "228161", Name: "Home", Year: 2015}))
	if len(streams) != 1 || !strings.HasSuffix(streams[0].URL, "/900.mkv") {
		t.Errorf("the copy of the title's id behind %d namesakes: %+v", copyCandidates+5, streams)
	}
	episode := func(season int) []stremio.Stream {
		return must(e.service.copyStreams(Opening(ctx), source, Wanted{Type: typeSeries, TMDB: "4100", Name: "Brindle Coast", Year: 2019,
			Season: season, Episode: 1}))
	}
	_ = episode(1)
	e.waitConfirmations()
	if regular := episode(1); len(regular) != 1 || !strings.HasSuffix(regular[0].URL, "/7101.mkv") {
		t.Fatalf("a regular episode's copies: %+v", regular)
	}
	if special := episode(0); len(special) != 0 {
		t.Errorf("a special's copies: %+v", special)
	}
}

// A source stores the names matching compares only while it offers its
// copies: turning the option on downloads its lists again and fills them.
func TestNamesAreMatchedOnlyWhileTheOptionIsOn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	p := newCopiesProvider(t, [][3]string{{"51", "EN - Mesa (2021)", ""}, {"52", "EN - Landfall (2016)", ""}}, nil)
	source := e.addCopies(p, false)
	matched := func() int {
		t.Helper()
		var n int
		if err := e.service.db.QueryRow(ctx, "SELECT count(*) FROM iptv_titles WHERE addon_id = $1 AND match_name <> ''", source).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := matched(); n != 0 {
		t.Errorf("%d names stored without the option", n)
	}
	on := true
	if err := e.service.Update(ctx, addons.Shared(), source, Changes{Options: &OptionsPatch{LibraryVersions: &on}}, false); err != nil {
		t.Fatal(err)
	}
	if n := matched(); n != 3 {
		t.Errorf("%d names stored with the option, want the 2 movies' and the series'", n)
	}
}

// Each provider host has its own queue of details: one that holds its
// answers holds only its own, and another's are asked meanwhile.
func TestASlowProviderHoldsOnlyItsOwnDetails(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := Opening(t.Context())
	hold := make(chan struct{})
	slow := newCopiesProvider(t, [][3]string{{"51", "EN - Mesa (2021)", ""}}, hold)
	quick := newCopiesProvider(t, [][3]string{{"61", "EN - Mesa (2021)", ""}}, nil)
	mesa := Wanted{Type: typeMovie, TMDB: "434343", Name: "Mesa", Year: 2021}
	_ = must(e.service.copyStreams(ctx, e.addCopies(slow, true), mesa))
	for deadline := time.Now().Add(10 * time.Second); slow.details("51") == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the slow provider was not asked")
		}
	}
	_ = must(e.service.copyStreams(ctx, e.addCopies(quick, true), mesa))
	for deadline := time.Now().Add(10 * time.Second); quick.details("61") == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			close(hold)
			t.Fatal("the other provider's details waited for the slow one's")
		}
	}
	close(hold)
	e.waitConfirmations()
}

// An entry is a copy of a title when an id its list or its details give
// is the title's and none is another's; one whose details are not known
// waits for them unless its list's id tells; details of another version
// of the entry are not read.
func TestCopiesAreJudgedByTheirIDs(t *testing.T) {
	t.Parallel()
	w := Wanted{Type: typeMovie, TMDB: "10", IMDb: "tt10"}
	version, other := "", "2"
	for _, c := range []struct {
		name string
		c    copyCandidate
		want copyVerdict
	}{
		{"its TMDB id listed", copyCandidate{storedTitle: storedTitle{Title: Title{TMDB: "10"}}}, isCopy},
		{"its IMDb id listed", copyCandidate{storedTitle: storedTitle{Title: Title{IMDb: "tt10"}}}, isCopy},
		{"another IMDb id with its TMDB id", copyCandidate{storedTitle: storedTitle{Title: Title{TMDB: "10", IMDb: "tt11"}}}, notCopy},
		{"no id, no details", copyCandidate{}, unconfirmed},
		{"no id, details of its id", copyCandidate{detailsVersion: &version, detailsTMDB: "10"}, isCopy},
		{"no id, details of another", copyCandidate{detailsVersion: &version, detailsTMDB: "11"}, notCopy},
		{"no id, details of none", copyCandidate{detailsVersion: &version}, notCopy},
		{"its id, details of another", copyCandidate{storedTitle: storedTitle{Title: Title{TMDB: "10"}}, detailsVersion: &version, detailsIMDb: "tt9"}, notCopy},
		{"no id, details of another version", copyCandidate{storedTitle: storedTitle{Title: Title{Version: "3"}}, detailsVersion: &other,
			detailsTMDB: "10"}, unconfirmed},
	} {
		if got := c.c.verdict(w); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// waitConfirmations waits for the details queued for copies to be asked.
func (e env) waitConfirmations() {
	e.t.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		c := &e.service.confirming
		c.mu.Lock()
		idle := len(c.running) == 0
		c.mu.Unlock()
		if idle {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatal("the details queued were not asked")
		}
	}
}

// On a list of thousands of movies and series, a title's copies take one
// statement, by index, as quick as a source's own movie's stream: a movie
// matched by its list's TMDB id asks the provider nothing, one matched by
// name its details once, a series its details once for all its episodes.
// Listings, which do not open titles, ask nothing. The numbers measured
// are logged.
func TestCopiesOfALargeListAreCheap(t *testing.T) {
	t.Parallel()
	statements := &statementCounter{}
	e := tracedEnv(t, statements)
	ctx := t.Context()
	movies, series := 10_000/lineupScale, 1_000/lineupScale
	data := newSynthetic(6, 2).withVOD(movies, series)
	for i := range data.series {
		data.series[i].TMDB = fmt.Sprint(500_000 + i)
	}
	server := newSyntheticServer(data, nil)
	server.Start()
	t.Cleanup(server.Close)
	on := true
	source := must(e.service.Add(ctx, addons.Shared(), NewSource{Name: "Box", Account: Account{Kind: addons.KindXtream, Server: server.URL,
		Username: "user", Password: "secret"}, Options: &OptionsPatch{Movies: &on, Series: &on, LibraryVersions: &on}}, false)).ID
	if _, err := e.service.db.Exec(ctx, "ANALYZE iptv_titles"); err != nil {
		t.Fatal(err)
	}
	wanted := func(i int) Wanted {
		m := data.movies[i]
		name, year := titleName(m.Name)
		return Wanted{Type: typeMovie, TMDB: m.TMDB, IMDb: "tt" + fmt.Sprint(9_000_000+i), Name: name, Year: year}
	}
	byID, byName := []int{}, []int{}
	for i, m := range data.movies {
		if m.TMDB != "" && len(byID) < 300 {
			byID = append(byID, i)
		} else if m.TMDB == "" && len(byName) < 100 {
			byName = append(byName, i)
		}
	}
	// measure runs look for each of n, and returns the median and the
	// slowest time, and the most statements one sent.
	measure := func(n int, look func(i int)) measured {
		times := make([]time.Duration, n)
		var most int64
		for i := range n {
			before, start := statements.statements.Load(), time.Now()
			look(i)
			times[i] = time.Since(start)
			most = max(most, statements.statements.Load()-before)
		}
		slices.Sort(times)
		return measured{times[n/2], times[n-1], most}
	}
	opened := Opening(ctx)
	copies := func(ctx context.Context, w Wanted) int {
		t.Helper()
		return len(must(e.service.copyStreams(ctx, source, w)))
	}

	// A source's own movie's stream, for comparison.
	own := measure(len(byID), func(i int) {
		_ = must(e.service.Streams(ctx, source, titleID(source, typeMovie, fmt.Sprint(data.movies[byID[i]].ID))))
	})
	listed := measure(len(byID), func(i int) {
		if copies(ctx, wanted(byID[i])) != 1 {
			t.Fatalf("no copy of movie %d by its TMDB id", byID[i])
		}
	})
	// A listing's page reads its titles' copies at once.
	page := make([]string, 0, 100)
	for _, i := range byID[:100] {
		page = append(page, CopyID(wanted(i)))
	}
	ahead := measure(5, func(int) {
		answers := must(e.service.StreamsAhead(ctx, source, page))
		if len(answers) != len(page) || len(answers[page[99]]) != 1 {
			t.Fatalf("a page's copies read ahead: %d of %d", len(answers), len(page))
		}
	})
	if server.count("get_vod_info") != 0 {
		t.Errorf("movies matched by their list's id asked %d details", server.count("get_vod_info"))
	}
	// By name: the listing asks nothing, opening asks once, in the
	// background, whose statements are not the lookup's.
	named := measure(len(byName), func(i int) { copies(ctx, wanted(byName[i])) })
	if server.count("get_vod_info") != 0 {
		t.Errorf("a listing asked %d details", server.count("get_vod_info"))
	}
	for _, i := range byName {
		copies(opened, wanted(i))
	}
	e.waitConfirmations()
	byNameAsked := server.count("get_vod_info")
	for _, i := range byName {
		copies(opened, wanted(i))
	}
	e.waitConfirmations()
	if byNameAsked != len(byName) || server.count("get_vod_info") != byNameAsked {
		t.Errorf("movies matched by name asked %d details for %d titles, then %d", byNameAsked, len(byName), server.count("get_vod_info")-byNameAsked)
	}

	// Episodes: each series' details once, then every episode.
	shows := data.series[:min(len(data.series), 50)]
	for _, show := range shows {
		copies(opened, Wanted{Type: typeSeries, TMDB: show.TMDB, Name: show.Name, Year: 2021, Season: 1, Episode: 1})
	}
	e.waitConfirmations()
	type place struct{ show, episode int }
	var places []place
	for i, show := range shows {
		for episode := 1; episode <= show.episodesIn(1); episode++ {
			places = append(places, place{i, episode})
		}
	}
	episodic := measure(len(places), func(i int) {
		show := shows[places[i].show]
		if copies(opened, Wanted{Type: typeSeries, TMDB: show.TMDB, Name: show.Name, Year: 2021, Season: 1, Episode: places[i].episode}) != 1 {
			t.Fatalf("no copy of episode %d of series %d", places[i].episode, show.ID)
		}
	})
	if server.count("get_series_info") != len(shows) {
		t.Errorf("%d series asked their details %d times", len(shows), server.count("get_series_info"))
	}

	// The copies of a title are read by index, whatever the plan.
	var plan []string
	conn := must(e.service.db.Acquire(ctx))
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SET plan_cache_mode = force_generic_plan"); err != nil {
		t.Fatal(err)
	}
	w := wanted(byID[0])
	rows := must(conn.Query(ctx, "EXPLAIN "+copyQuery, source, []string{w.Type}, []string{w.TMDB}, []string{w.IMDb}, []string{FoldName(w.Name)},
		[]int{w.Year}))
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, line)
	}
	if _, err := conn.Exec(ctx, "RESET plan_cache_mode"); err != nil {
		t.Fatal(err)
	}
	if whole := strings.Join(plan, "\n"); strings.Contains(whole, "Seq Scan on iptv_titles") || !strings.Contains(whole, "iptv_titles_tmdb") {
		t.Errorf("the copies are not read by index:\n%s", whole)
	}

	t.Logf("%d movies, %d series; a source's own movie: median %v, slowest %v, %d statements", movies, series, own.median, own.slowest, own.statements)
	t.Logf("copies by TMDB id (%d movies): median %v, slowest %v, %d statement; details asked 0", len(byID), listed.median, listed.slowest, listed.statements)
	t.Logf("a listing's page of %d movies' copies read ahead: median %v, slowest %v, %d statement", len(page), ahead.median, ahead.slowest,
		ahead.statements)
	t.Logf("copies by name and year (%d movies): median %v, slowest %v, %d statement; details asked %d, once each", len(byName),
		named.median, named.slowest, named.statements, byNameAsked)
	t.Logf("episodes (%d of %d series): median %v, slowest %v, %d statements; series details asked %d, once each",
		len(places), len(shows), episodic.median, episodic.slowest, episodic.statements, server.count("get_series_info"))
	if listed.statements != 1 || named.statements != 1 || ahead.statements != 1 {
		t.Errorf("a movie's copies sent %d and %d statements, a page's %d, want 1", listed.statements, named.statements, ahead.statements)
	}
}

// measured is how long looking up titles took, the median and the
// slowest, and the most statements one sent.
type measured struct {
	median, slowest time.Duration
	statements      int64
}
