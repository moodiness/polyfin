package mediasegments

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// animeEpisode is the third episode of an anime's second season, which the
// anime mapping places as episode 3 of its own entry: MyAnimeList's 5114,
// AniList's 2108. It is listed as 24 minutes long.
var animeEpisode = Title{Item: accounts.ID{20}, IMDb: "tt0910000", Season: 2, Episode: 3, Runtime: 24 * time.Minute,
	MyAnimeList: 5114, AniList: 2108, AnimeEpisode: 3}

// aniSkipPath is where AniSkip answers about animeEpisode.
const aniSkipPath = "/v2/skip-times/5114/3"

// animeSkip stands in for Anime Skip's GraphQL API: it answers the shows
// linked to an AniList entry, found by the start of its identifier as
// Anime Skip does, and the episodes of each show, and records each query
// and the client ID it came with.
type animeSkip struct {
	mu       sync.Mutex
	status   int
	shows    string
	episodes map[string]string
	asked    []string
	url      string
}

func newAnimeSkip(t *testing.T) *animeSkip {
	t.Helper()
	a := &animeSkip{status: http.StatusOK, episodes: map[string]string{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		a.mu.Lock()
		defer a.mu.Unlock()
		asked := r.Method + " " + r.URL.Path + " " + r.Header.Get("X-Client-ID")
		w.Header().Set("Content-Type", "application/json")
		if a.status != http.StatusOK {
			a.asked = append(a.asked, asked)
			w.WriteHeader(a.status)
			_, _ = io.WriteString(w, `{"error":"refused"}`)
			return
		}
		switch {
		case strings.Contains(body.Query, "findShowsByExternalId"):
			a.asked = append(a.asked, asked+" shows "+body.Variables["id"].(string))
			_, _ = io.WriteString(w, `{"data":{"findShowsByExternalId":`+a.shows+`}}`)
		case strings.Contains(body.Query, "findEpisodesByShowId"):
			show := body.Variables["show"].(string)
			a.asked = append(a.asked, asked+" episodes "+show)
			_, _ = io.WriteString(w, `{"data":{"findEpisodesByShowId":`+a.episodes[show]+`}}`)
		default:
			a.asked = append(a.asked, asked)
			_, _ = io.WriteString(w, `{"errors":[{"message":"unknown query"}],"data":null}`)
		}
	}))
	t.Cleanup(server.Close)
	a.url = server.URL
	return a
}

func (a *animeSkip) requests() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.asked)
}

func (a *animeSkip) answer(status int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.status = status
}

// animeService returns a service asking the fake AniSkip, Anime Skip and
// TheIntroDB in the default order, Anime Skip with the client ID, if any.
func animeService(t *testing.T, d *databases, a *animeSkip, clientID string) *Service {
	t.Helper()
	s, _ := service(t, d)
	s.sources = []Source{{Name: AniSkip, URL: d.url}, {Name: AnimeSkip, URL: a.url}, {Name: TheIntroDB, URL: d.url}}
	useSettings(s, accounts.Settings{AnimeSkipKey: clientID, SegmentOrder: accounts.SegmentSources})
	return s
}

// An anime episode gets its intro and credits from AniSkip, asked by its
// MyAnimeList entry and the entry's own episode number, before the other
// databases in the default order; they fill the types it lacks.
func TestAniSkipGivesAnAnimeEpisodesSegmentsFirst(t *testing.T) {
	t.Parallel()
	d := newDatabases(t)
	d.reply(aniSkipPath, http.StatusOK, `{"found":true,"results":[
		{"interval":{"startTime":89.5,"endTime":179.5},"skipType":"op","skipId":"a","episodeLength":1440.2},
		{"interval":{"startTime":1300,"endTime":1390},"skipType":"ed","skipId":"b","episodeLength":1440.2}],
		"message":"Successfully found skip times","statusCode":200}`)
	d.reply(theIntroDBPath, http.StatusOK, `{"intro":[{"start_ms":0,"end_ms":30000}],"recap":[{"start_ms":30000,"end_ms":60000}]}`)
	s := animeService(t, d, newAnimeSkip(t), "")
	got := spans(s.Segments(t.Context(), animeEpisode))
	want := []Segment{
		{Type: Recap, Start: at(30), End: at(60)},
		{Type: Intro, Start: at(89.5), End: at(179.5)},
		{Type: Outro, Start: at(1300), End: at(1390)},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	q := d.last(aniSkipPath)
	if q.Get("episodeLength") != "0" || !slices.Equal(q["types"], []string{"op", "ed", "recap", "mixed-op", "mixed-ed"}) {
		t.Errorf("AniSkip was asked %v", q)
	}
	// TheIntroDB is still asked by the series' numbers.
	if q := d.last(theIntroDBPath); q.Get("season") != "2" || q.Get("episode") != "3" {
		t.Errorf("TheIntroDB was asked %v", q)
	}
}

// AniSkip answers with the segments of every release: of each type, the
// plain segment of the release closest to the version's length is taken,
// within a tenth of it; else that of the title's listed runtime. Both are
// picked from the answer kept, without asking again.
func TestAniSkipPicksTheReleaseClosestToTheVersion(t *testing.T) {
	t.Parallel()
	d := newDatabases(t)
	d.reply(aniSkipPath, http.StatusOK, `{"found":true,"results":[
		{"interval":{"startTime":95,"endTime":185},"skipType":"mixed-op","skipId":"a","episodeLength":1440},
		{"interval":{"startTime":10,"endTime":100},"skipType":"op","skipId":"b","episodeLength":1500},
		{"interval":{"startTime":20,"endTime":110},"skipType":"op","skipId":"c","episodeLength":1420},
		{"interval":{"startTime":1350,"endTime":1440},"skipType":"ed","skipId":"d","episodeLength":1500},
		{"interval":{"startTime":1300,"endTime":1390},"skipType":"mixed-ed","skipId":"e","episodeLength":1300},
		{"interval":{"startTime":0,"endTime":60},"skipType":"recap","skipId":"f","episodeLength":1700}]}`)
	s := animeService(t, d, newAnimeSkip(t), "")
	// By the listed runtime, 1440 s: the plain intro timed on 1420 s, the
	// credits of 1500 s, plain too; the recap's 1700 s is too far.
	want := []Segment{{Type: Intro, Start: at(20), End: at(110)}, {Type: Outro, Start: at(1350), End: at(1440)}}
	if got := spans(s.Segments(t.Context(), animeEpisode)); !slices.Equal(got, want) {
		t.Errorf("by the runtime: got %+v, want %+v", got, want)
	}
	// A version analyzed as 1500 s takes the intro of its own release.
	version := animeEpisode
	version.Length = 1500 * time.Second
	want = []Segment{{Type: Intro, Start: at(10), End: at(100)}, {Type: Outro, Start: at(1350), End: at(1440)}}
	if got := spans(s.Segments(t.Context(), version)); !slices.Equal(got, want) {
		t.Errorf("by the version: got %+v, want %+v", got, want)
	}
	// A version of 1300 s still takes the intro of 1420 s, within a tenth
	// of it, but no plain credits: the mixed ones of 1300 s fit.
	version.Length = 1300 * time.Second
	want = []Segment{{Type: Intro, Start: at(20), End: at(110)}, {Type: Outro, Start: at(1300), End: at(1390)}}
	if got := spans(s.Segments(t.Context(), version)); !slices.Equal(got, want) {
		t.Errorf("a far version: got %+v, want %+v", got, want)
	}
	if asked := d.authorizations(aniSkipPath); len(asked) != 1 {
		t.Errorf("AniSkip was asked %d times", len(asked))
	}
}

// Anime Skip's timestamps are points: a part runs from its timestamp to
// the next of another type, the last to the end. Only the shows linked to
// the AniList entry exactly are read, of the episodes with the entry's
// number the one timed on the release closest to the runtime, and the
// show's other episodes are then read without asking again.
func TestAnimeSkipTimestampsBecomeSegments(t *testing.T) {
	t.Parallel()
	d := newDatabases(t)
	a := newAnimeSkip(t)
	// Anime Skip finds 21080 by the start of its identifier too.
	a.shows = `[{"id":"decoy","externalLinks":[{"service":"anilist.co","serviceId":"21080"}]},
		{"id":"show","externalLinks":[{"service":"anilist.co","serviceId":"2108"}]}]`
	a.episodes["show"] = `[
		{"number":"3","baseDuration":1650,"timestamps":[{"at":40,"type":{"name":"Intro"}},{"at":130,"type":{"name":"Canon"}}]},
		{"number":"3","baseDuration":1438.4,"timestamps":[
			{"at":95,"type":{"name":"Canon"}},{"at":5,"type":{"name":"Intro"}},{"at":30,"type":{"name":"New Intro"}},
			{"at":1300,"type":{"name":"Credits"}},{"at":1380,"type":{"name":"Preview"}},{"at":0,"type":{"name":"Branding"}},
			{"at":700,"type":{"name":"Filler"}}]},
		{"number":"4","baseDuration":1440,"timestamps":[{"at":0,"type":{"name":"Recap"}},{"at":45,"type":{"name":"Canon"}}]},
		{"number":null,"baseDuration":1440,"timestamps":[{"at":0,"type":{"name":"Intro"}}]}]`
	a.episodes["decoy"] = `[{"number":"3","baseDuration":1440,"timestamps":[{"at":500,"type":{"name":"Intro"}}]}]`
	s, _ := service(t, d)
	s.sources = []Source{{Name: AnimeSkip, URL: a.url}}
	useSettings(s, accounts.Settings{AnimeSkipKey: "client-1"})
	want := []Segment{
		{Type: Intro, Start: at(5), End: at(95)},
		{Type: Outro, Start: at(1300), End: at(1380)},
		{Type: Preview, Start: at(1380), End: 24 * time.Minute},
	}
	if got := spans(s.Segments(t.Context(), animeEpisode)); !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	next := animeEpisode
	next.Item, next.Episode, next.AnimeEpisode = accounts.ID{21}, 4, 4
	if got := spans(s.Segments(t.Context(), next)); !slices.Equal(got, []Segment{{Type: Recap, Start: 0, End: at(45)}}) {
		t.Errorf("the next episode: %+v", got)
	}
	if got, want := a.requests(), []string{"POST /graphql client-1 shows 2108", "POST /graphql client-1 episodes show"}; !slices.Equal(got, want) {
		t.Errorf("asked %v, want %v", got, want)
	}
}

// Without a client ID Anime Skip is never asked, and with one it refuses,
// it is not asked again until another is saved.
func TestAnimeSkipIsAskedOnlyWithAClientID(t *testing.T) {
	t.Parallel()
	d := newDatabases(t)
	a := newAnimeSkip(t)
	a.shows = `[]`
	s, _ := service(t, d)
	s.sources = []Source{{Name: AnimeSkip, URL: a.url}}
	if s.AsksAnime() || s.Segments(t.Context(), animeEpisode) != nil || len(a.requests()) != 0 {
		t.Fatalf("asked without a client ID: %v", a.requests())
	}
	a.answer(http.StatusUnauthorized)
	useSettings(s, accounts.Settings{AnimeSkipKey: "client-1"})
	if !s.AsksAnime() {
		t.Error("a client ID does not have Anime Skip asked")
	}
	s.Segments(t.Context(), animeEpisode)
	other := animeEpisode
	other.Item, other.AniList = accounts.ID{22}, 2109
	s.Segments(t.Context(), other)
	if got := a.requests(); !slices.Equal(got, []string{"POST /graphql client-1"}) {
		t.Errorf("with a refused client ID, asked %v", got)
	}
	a.answer(http.StatusOK)
	useSettings(s, accounts.Settings{AnimeSkipKey: "client-2"})
	s.Segments(t.Context(), animeEpisode)
	if got := a.requests(); len(got) != 2 || got[1] != "POST /graphql client-2 shows 2108" {
		t.Errorf("with another client ID, asked %v", got)
	}
}

// A title the anime mapping does not know, without a MyAnimeList or
// AniList entry, is never asked of AniSkip or Anime Skip, while the other
// databases are asked about it; and a title known by its anime entry alone
// is asked of the anime databases only.
func TestOnlyAnimeAreAskedOfTheAnimeDatabases(t *testing.T) {
	t.Parallel()
	d := newDatabases(t)
	a := newAnimeSkip(t)
	a.shows = `[]`
	s := animeService(t, d, a, "client-1")
	s.Segments(t.Context(), episode)
	d.mu.Lock()
	for path := range d.asked {
		if strings.HasPrefix(path, "/v2/") {
			t.Errorf("AniSkip was asked %s", path)
		}
	}
	d.mu.Unlock()
	if theIntroDB, _ := d.calls(); theIntroDB != 1 || len(a.requests()) != 0 {
		t.Errorf("asked TheIntroDB %d times, Anime Skip %v", theIntroDB, a.requests())
	}
	onlyAnime := Title{Item: accounts.ID{23}, Season: 1, Episode: 3, Runtime: 24 * time.Minute, MyAnimeList: 5114, AniList: 2108, AnimeEpisode: 3}
	s.Segments(t.Context(), onlyAnime)
	if theIntroDB, _ := d.calls(); theIntroDB != 1 || len(d.authorizations(aniSkipPath)) != 1 || len(a.requests()) != 1 {
		t.Errorf("by the anime entry alone: TheIntroDB %d, AniSkip %d, Anime Skip %v", theIntroDB, len(d.authorizations(aniSkipPath)),
			a.requests())
	}
}

// An answer kept about an episode the anime mapping places elsewhere now
// is dropped and asked again.
func TestAniSkipAnswersFollowTheMapping(t *testing.T) {
	t.Parallel()
	d := newDatabases(t)
	d.reply(aniSkipPath, http.StatusOK, `{"found":true,"results":[
		{"interval":{"startTime":10,"endTime":100},"skipType":"op","skipId":"a","episodeLength":1440}]}`)
	d.reply("/v2/skip-times/5114/4", http.StatusOK, `{"found":true,"results":[
		{"interval":{"startTime":20,"endTime":110},"skipType":"op","skipId":"b","episodeLength":1440}]}`)
	s := animeService(t, d, newAnimeSkip(t), "")
	s.Segments(t.Context(), animeEpisode)
	moved := animeEpisode
	moved.AnimeEpisode = 4
	if got := spans(s.Segments(t.Context(), moved)); !slices.Equal(got, []Segment{{Type: Intro, Start: at(20), End: at(110)}}) {
		t.Errorf("after the mapping moved the episode: %+v", got)
	}
}

// One Anime Skip show linked to an AniList entry may hold several seasons,
// each numbering its episodes from 1, timed on releases of close lengths:
// the episode's TVDB season picks its rows when the entry numbers its
// episodes as that season does. Without the season, for an entry that
// starts mid-season, or with some rows lacking a season, the episode gets
// nothing from Anime Skip rather than another episode's segments.
func TestAnimeSkipTellsTheSeasonsOfAShowApart(t *testing.T) {
	t.Parallel()
	d := newDatabases(t)
	a := newAnimeSkip(t)
	a.shows = `[{"id":"show","externalLinks":[{"service":"anilist.co","serviceId":"2108"}]}]`
	a.episodes["show"] = `[
		{"season":"1","number":"3","baseDuration":1440,"timestamps":[{"at":5,"type":{"name":"Intro"}},{"at":95,"type":{"name":"Canon"}}]},
		{"season":"2","number":"3","baseDuration":1447,"timestamps":[{"at":0,"type":{"name":"Recap"}},{"at":220,"type":{"name":"Canon"}},
			{"at":1250,"type":{"name":"New Credits"}},{"at":1340,"type":{"name":"Canon"}}]},
		{"season":"02","number":"3","baseDuration":1450,"timestamps":[{"at":60,"type":{"name":"Intro"}},{"at":150,"type":{"name":"Canon"}}]},
		{"season":"","number":"4","baseDuration":1440,"timestamps":[{"at":5,"type":{"name":"Intro"}},{"at":95,"type":{"name":"Canon"}}]},
		{"season":"1","number":"4","baseDuration":1440,"timestamps":[{"at":10,"type":{"name":"Intro"}},{"at":100,"type":{"name":"Canon"}}]}]`
	s, _ := service(t, d)
	s.sources = []Source{{Name: AnimeSkip, URL: a.url}}
	useSettings(s, accounts.Settings{AnimeSkipKey: "client-1"})
	// at3 is episode number of the entry, episode seasonEpisode of season
	// on TVDB.
	at3 := func(item byte, season, seasonEpisode, number int) Title {
		title := animeEpisode
		title.Item, title.AnimeSeason, title.AnimeSeasonEpisode, title.AnimeEpisode = accounts.ID{item}, season, seasonEpisode, number
		return title
	}
	// Season 2's rows, "2" and "02", are its; season 1's intro is not.
	want := []Segment{{Type: Recap, Start: 0, End: at(220)}, {Type: Intro, Start: at(60), End: at(150)}, {Type: Outro, Start: at(1250), End: at(1340)}}
	if got := spans(s.Segments(t.Context(), at3(30, 2, 3, 3))); !slices.Equal(got, want) {
		t.Errorf("season 2: got %+v, want %+v", got, want)
	}
	if got := spans(s.Segments(t.Context(), at3(31, 1, 3, 3))); !slices.Equal(got, []Segment{{Type: Intro, Start: at(5), End: at(95)}}) {
		t.Errorf("season 1: %+v", got)
	}
	for name, title := range map[string]Title{
		"season unknown":          at3(32, 0, 0, 3),
		"no row of that season":   at3(33, 3, 3, 3),
		"some rows lack a season": at3(34, 1, 4, 4),
		// The entry starts at TVDB's 13th episode of season 1: its
		// episode 3, TVDB's S1E15, is not the season's episode 3.
		"an entry starting mid-season": at3(35, 1, 15, 3),
	} {
		if got := s.Segments(t.Context(), title); got != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// One show read, for all of them.
	if got := a.requests(); len(got) != 2 {
		t.Errorf("asked %v", got)
	}
}
