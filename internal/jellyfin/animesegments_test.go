package jellyfin

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/anime"
	"github.com/moodiness/polyfin/internal/mediasegments"
)

// animeSegmentMapping is an anime mapping that knows the skip addon's show
// as one anime entry, its first season on TVDB, and its movie as another.
func animeSegmentMapping(t *testing.T) *anime.Service {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ids.json" {
			_, _ = w.Write([]byte(`[
				{"type":"TV","anidb_id":2,"kitsu_id":12,"mal_id":22,"anilist_id":32,"imdb_id":["tt7654321"],"tvdb_id":500},
				{"type":"MOVIE","anidb_id":4,"kitsu_id":14,"mal_id":24,"anilist_id":34,"imdb_id":["tt1234567"]}
			]`))
			return
		}
		_, _ = w.Write([]byte(`<anime-list>
			<anime anidbid="2" tvdbid="500" defaulttvdbseason="1"><name>Show</name></anime>
			<anime anidbid="4" tvdbid="movie" defaulttvdbseason="1"><name>Movie</name></anime>
		</anime-list>`))
	}))
	t.Cleanup(server.Close)
	m := anime.New(anime.Options{Dir: t.TempDir(), Version: "test", IDsURL: server.URL + "/ids.json", EpisodesURL: server.URL + "/episodes.xml"})
	t.Cleanup(m.Close)
	eventually(t, "the anime mapping being read", m.Ready)
	return m
}

// An anime's episodes and movie are asked of AniSkip by the MyAnimeList
// entry the anime mapping gives, the movie as its episode 1. In the
// default order AniSkip comes first; with TheIntroDB first, AniSkip still
// gives the credits TheIntroDB lacks.
func TestAnimeGetsSegmentsFromAniSkip(t *testing.T) {
	t.Parallel()
	p := skippingWith(t, animeSegmentMapping(t), mediasegments.AniSkip, mediasegments.TheIntroDB)
	// The third episode, listed as 53 minutes long, takes the plain intro
	// of the release closest to it, and its credits, over TheIntroDB's.
	want := []span{{"Intro", 900_000_000, 1_800_000_000}, {"Outro", 30_000_000_000, 30_900_000_000}}
	if got := spans(p.segments(t, "/MediaSegments/"+p.third)); !slices.Equal(got, want) {
		t.Errorf("third episode: got %v, want %v", got, want)
	}
	// The movie's intro is AniSkip's, its credits TheIntroDB's.
	want = []span{{"Intro", 1_000_000_000, 1_900_000_000}, {"Outro", 69_000_000_000, 72_000_000_000}}
	if got := spans(p.segments(t, "/MediaSegments/"+p.movie)); !slices.Equal(got, want) {
		t.Errorf("movie: got %v, want %v", got, want)
	}
	var aniSkip []string
	for _, request := range p.databases.requests() {
		if strings.HasPrefix(request, "/v2/") {
			aniSkip = append(aniSkip, request)
		}
	}
	const types = "?episodeLength=0&types=op&types=ed&types=recap&types=mixed-op&types=mixed-ed"
	if !slices.Equal(aniSkip, []string{"/v2/skip-times/22/3" + types, "/v2/skip-times/24/1" + types}) {
		t.Errorf("AniSkip was asked %v", aniSkip)
	}

	settings := p.store.Settings()
	settings.SegmentOrder = []string{"theintrodb", "aniskip", "animeskip", "introdb", "publicmetadb", "skipdb"}
	if _, err := p.store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	want = []span{{"Intro", 3_214_000_000, 4_004_000_000}, {"Outro", 30_720_000_000, 33_040_000_000}}
	if got := spans(p.segments(t, "/MediaSegments/"+p.third)); !slices.Equal(got, want) {
		t.Errorf("third episode, TheIntroDB first: got %v, want %v", got, want)
	}
	want = []span{{"Intro", 600_000_000, 950_000_000}, {"Outro", 26_000_000_000, 26_900_000_000}}
	if got := spans(p.segments(t, "/MediaSegments/"+p.episode)); !slices.Equal(got, want) {
		t.Errorf("second episode, TheIntroDB first: got %v, want %v", got, want)
	}
}
