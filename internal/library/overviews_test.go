package library

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

// translate gives the details TMDB answers at path an original language
// and translations, each a language with a region ("fr-FR") followed by
// its overview.
func (f *fakeCreditsTMDB) translate(path, original string, overviews ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var translations []any
	for i := 0; i+1 < len(overviews); i += 2 {
		language, region, _ := strings.Cut(overviews[i], "-")
		translations = append(translations, map[string]any{"iso_639_1": language, "iso_3166_1": region,
			"data": map[string]any{"overview": overviews[i+1]}})
	}
	answer := f.answers[path].(map[string]any)
	answer["original_language"] = original
	answer["translations"] = map[string]any{"translations": translations}
}

// describe has the addon describe a title of its catalogs with overview.
func (e creditsEnv) describe(key, overview string) {
	meta := e.addon.metas[key]
	meta.Description = overview
	e.addon.metas[key] = meta
}

// A movie no description gives an overview shows TMDB's, read with its
// credits in their one request: in the user's metadata language, the
// server's here, else English, else its original language. A blank
// overview is none, and an overview its addon gives stays.
func TestTitlesWithoutAnOverviewShowTMDBs(t *testing.T) {
	t.Parallel()
	e := newCreditsEnv(t, "k3y", time.Hour)
	e.service.UseTitleCredits(e.queue)
	e.tmdb.translate("/movie/1001", "en", "fr-FR", "Un port.", "en-US", "A harbor.")
	e.tmdb.translate("/movie/1002", "en", "en-US", "A pier.", "fr-FR", " \u200f\n ")
	e.tmdb.translate("/movie/1012", "ja", "ja-JP", "Konbu.", "de-DE", "Seetang.")
	e.tmdb.translate("/movie/1011", "en", "fr-FR", "Une route.")
	e.tmdb.translate("/movie/1014", "en", "fr-FR", "Une crique.")
	e.tmdb.translate("/movie/1013", "ja", "ja-JP", "Yakin.", "en-US", "A night shift.")
	e.describe("movie/tmdb:1011", " \t\n")
	e.describe("movie/tmdb:1014", "The addon's cove.")

	for name, want := range map[string]string{"Harbor Lights": "Un port.", "Quiet Pier": "A pier.", "Kelp Bay": "Konbu.",
		"Salt Road": "Une route.", "Hidden Cove": "The addon's cove.", "Night Shift": "A night shift."} {
		if got := e.open(e.admin, name).Overview; got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	for _, id := range []string{"1001", "1002", "1012", "1011", "1014", "1013"} {
		if asked := e.tmdb.requests("/3/movie/" + id + "?"); len(asked) != 1 || !strings.Contains(asked[0], "translations") {
			t.Errorf("TMDB was asked %v", asked)
		}
	}
}

// Credits kept before their overviews were are due once: a page reads
// them again, which gives the title TMDB's overview.
func TestCreditsKeptWithoutOverviewsAreDueOnce(t *testing.T) {
	t.Parallel()
	e := newCreditsEnv(t, "k3y", time.Hour)
	e.service.UseTitleCredits(e.queue)
	e.tmdb.translate("/movie/1001", "en", "fr-FR", "Un port.")
	e.open(e.admin, "Harbor Lights")
	e.settle()
	key := creditsKey{kind: "movie", provider: "imdb", id: "tt0882001"}
	if _, err := e.service.db.Exec(t.Context(), `UPDATE title_credits SET overviews = NULL, original_language = NULL`); err != nil {
		t.Fatal(err)
	}
	e.service.forgetCredits(key)
	kept, err := e.service.readTitleCredits(t.Context(), []creditsKey{key})
	if k := kept[key]; err != nil || k.details || !k.due(time.Now(), e.service.creditsAsk(), e.titles["Harbor Lights"]) {
		t.Fatalf("a row kept before: %+v %v", k, err)
	}
	if got := e.open(e.admin, "Harbor Lights").Overview; got != "Un port." {
		t.Errorf("read again: %q", got)
	}
	e.settle()
	kept, err = e.service.readTitleCredits(t.Context(), []creditsKey{key})
	if k := kept[key]; err != nil || !k.details || k.due(time.Now(), e.service.creditsAsk(), e.titles["Harbor Lights"]) {
		t.Errorf("read again once: %+v %v", k, err)
	}
}

// fakeSeason has TMDB number Tidewater's two episodes as the addon does,
// and give them overviews: English ones in the season's answer without a
// language, French ones in its answer in French.
func (e creditsEnv) fakeSeason(english, french [2]string) {
	answer := e.tmdb.answers["/tv/2031"].(map[string]any)
	answer["seasons"] = []any{map[string]any{"season_number": 1, "episode_count": 2, "air_date": "2018-01-01"}}
	answer["season/1"] = map[string]any{"episodes": []any{
		map[string]any{"season_number": 1, "episode_number": 1, "name": "Pilot", "air_date": "2018-01-01"},
		map[string]any{"season_number": 1, "episode_number": 2, "name": "Low Water", "air_date": "2018-01-08"},
	}}
	season := func(overviews [2]string) map[string]any {
		return map[string]any{"episodes": []any{map[string]any{"episode_number": 1, "overview": overviews[0]},
			map[string]any{"episode_number": 2, "overview": overviews[1]}}}
	}
	e.tmdb.answers["/tv/2031/season/1"] = season(english)
	e.tmdb.answers["/tv/2031/season/1?language=fr"] = season(french)
	tidewater := e.addon.metas["series/tt0882031"]
	tidewater.Videos = []stremio.Video{
		{ID: "tt0882031:1:1", Title: "Pilot", Season: 1, Episode: 1, Released: "2018-01-01T00:00:00Z"},
		{ID: "tt0882031:1:2", Title: "Low Water", Season: 1, Episode: 2, Released: "2018-01-08T00:00:00Z", Overview: "  "},
	}
	e.addon.metas["series/tt0882031"] = tidewater
}

// An episode no description gives an overview, or a blank one, shows
// TMDB's as its page opens: from its season in the user's language, else
// in English, the answer its guest stars read, each season asked once.
func TestAnEpisodeWithoutAnOverviewShowsTMDBs(t *testing.T) {
	t.Parallel()
	e := newCreditsEnv(t, "k3y", time.Hour)
	e.service.UseTitleCredits(e.queue)
	e.fakeSeason([2]string{"The pilot.", "Low water."}, [2]string{"Le pilote.", "\u200f"})

	e.open(e.admin, "Tidewater")
	e.settle()
	episodes, err := e.service.Episodes(t.Context(), e.admin, e.titles["Tidewater"], nil)
	if err != nil || len(episodes) != 2 {
		t.Fatalf("episodes: %d, %v", len(episodes), err)
	}
	var got []string
	for _, episode := range episodes {
		e.service.GuestStars(t.Context(), e.admin, episode)
		got = append(got, e.service.EpisodeOverview(t.Context(), e.admin, episode))
	}
	if want := []string{"Le pilote.", "Low water."}; !slices.Equal(got, want) {
		t.Errorf("overviews %q, want %q", got, want)
	}
	for _, query := range []string{"", "language=fr"} {
		if asked := slices.DeleteFunc(e.tmdb.requests("/3/tv/2031/season/1?"), func(asked string) bool {
			return asked != "/3/tv/2031/season/1?"+query
		}); len(asked) != 1 {
			t.Errorf("TMDB was asked for the season %d times in %q", len(asked), query)
		}
	}
	original, err := e.service.Original(t.Context(), e.admin, episodes[0].ID)
	if err != nil || original.Overview != "Le pilote." {
		t.Errorf("what an edit is made against: %q, %v", original.Overview, err)
	}
}

// An episode of no overview in the user's language nor in English shows
// the one of its series' original language, its season asked once in it.
func TestAnEpisodeFallsBackToItsSeriesOriginalLanguage(t *testing.T) {
	t.Parallel()
	e := newCreditsEnv(t, "k3y", time.Hour)
	e.service.UseTitleCredits(e.queue)
	e.fakeSeason([2]string{"The pilot.", ""}, [2]string{"Le pilote.", ""})
	e.tmdb.translate("/tv/2031", "ja", "ja-JP", "Shio.")
	e.tmdb.answers["/tv/2031/season/1?language=ja"] = map[string]any{"episodes": []any{
		map[string]any{"episode_number": 1, "overview": "Pairotto."}, map[string]any{"episode_number": 2, "overview": "Shiohi."}}}

	e.open(e.admin, "Tidewater")
	e.settle()
	episodes, err := e.service.Episodes(t.Context(), e.admin, e.titles["Tidewater"], nil)
	if err != nil || len(episodes) != 2 {
		t.Fatalf("episodes: %d, %v", len(episodes), err)
	}
	var got []string
	for _, episode := range episodes {
		got = append(got, e.service.EpisodeOverview(t.Context(), e.admin, episode))
	}
	if want := []string{"Le pilote.", "Shiohi."}; !slices.Equal(got, want) {
		t.Errorf("overviews %q, want %q", got, want)
	}
	if asked := e.tmdb.requests("/3/tv/2031/season/1?language=ja"); len(asked) != 1 {
		t.Errorf("TMDB was asked for the season in Japanese %d times", len(asked))
	}
}

// Without the server's TMDB key, titles and episodes keep the overview
// their descriptions give, none here, and TMDB is never asked; once the
// key is taken off, the overviews read with it no longer show.
func TestWithoutAKeyTMDBIsAskedNoOverview(t *testing.T) {
	t.Parallel()
	e := newCreditsEnv(t, "", time.Hour)
	e.service.UseTitleCredits(e.queue)
	e.tmdb.translate("/movie/1001", "en", "fr-FR", "Un port.")
	e.fakeSeason([2]string{"The pilot.", "Low water."}, [2]string{"Le pilote.", ""})
	shown := func() (string, string) {
		t.Helper()
		harbor := e.open(e.admin, "Harbor Lights")
		e.open(e.admin, "Tidewater")
		episodes, err := e.service.Episodes(t.Context(), e.admin, e.titles["Tidewater"], nil)
		if err != nil || len(episodes) != 2 {
			t.Fatalf("episodes: %d, %v", len(episodes), err)
		}
		episode := e.service.EpisodeOverview(t.Context(), e.admin, episodes[0])
		e.settle()
		return harbor.Overview, episode
	}

	if title, episode := shown(); title != "" || episode != "" {
		t.Errorf("without a key: %q, %q", title, episode)
	}
	if asked := e.tmdb.requests("/3/"); len(asked) > 0 {
		t.Errorf("TMDB was asked %v", asked)
	}
	e.setting(func(s *accounts.Settings) { s.TMDBKey = "k3y" })
	if title, episode := shown(); title != "Un port." || episode != "Le pilote." {
		t.Errorf("with a key: %q, %q", title, episode)
	}
	e.setting(func(s *accounts.Settings) { s.TMDBKey = "" })
	asked := len(e.tmdb.requests("/3/"))
	if title, episode := shown(); title != "" || episode != "" {
		t.Errorf("once the key is taken off: %q, %q", title, episode)
	}
	if again := e.tmdb.requests("/3/"); len(again) != asked {
		t.Errorf("TMDB was asked %v", again[asked:])
	}
}

// Listings show the overview of descriptions only: they ask TMDB for no
// overview, of titles or of episodes. The title's page does.
func TestListingsAskTMDBNoOverview(t *testing.T) {
	t.Parallel()
	e := newCreditsEnv(t, "k3y", time.Hour)
	e.service.UseTitleCredits(e.queue)
	e.tmdb.translate("/movie/1001", "en", "fr-FR", "Un port.")
	e.tmdb.translate("/tv/2031", "en", "fr-FR", "Une marée.")
	e.fakeSeason([2]string{"The pilot.", "Low water."}, [2]string{"Le pilote.", ""})

	for _, library := range []string{"Top", "Shows"} {
		for _, item := range e.children(e.admin, library, 0, 20).Items {
			if item.Overview != "" {
				t.Errorf("%s listed with %q", item.Name, item.Overview)
			}
		}
	}
	items, err := e.service.Items(t.Context(), e.admin, []accounts.ID{e.titles["Harbor Lights"], e.titles["Tidewater"]})
	if err != nil || len(items) != 2 {
		t.Fatalf("items %d, %v", len(items), err)
	}
	episodes, err := e.service.Episodes(t.Context(), e.admin, e.titles["Tidewater"], nil)
	if err != nil || len(episodes) != 2 {
		t.Fatalf("episodes: %d, %v", len(episodes), err)
	}
	for _, item := range append(items, episodes...) {
		if item.Overview != "" {
			t.Errorf("%s listed with %q", item.Name, item.Overview)
		}
	}
	e.settle()
	overviews := func() []string {
		return slices.DeleteFunc(e.tmdb.requests("/3/"), func(asked string) bool {
			return !strings.Contains(asked, "translations") && !strings.Contains(asked, "/season/")
		})
	}
	if asked := overviews(); len(asked) > 0 {
		t.Errorf("listings asked TMDB %v", asked)
	}
	if got := e.open(e.admin, "Harbor Lights").Overview; got != "Un port." || len(overviews()) != 1 {
		t.Errorf("Harbor Lights' page: %q, TMDB asked %v", got, overviews())
	}
}

// A description in the user's language whose texts are blank leaves the
// server's: its name, overview and episodes' names and overviews. An
// episode's blank title gives way to its name.
func TestBlankTextsInALanguageLeaveTheServers(t *testing.T) {
	t.Parallel()
	base := stremio.Meta{Name: "Tidewater", Description: "A tide.", Videos: []stremio.Video{
		{ID: "s:1:1", Season: 1, Episode: 1, Title: "Pilot", Overview: "The pilot."},
		{ID: "s:1:2", Season: 1, Episode: 2, Title: "Low Water", Overview: "Low water."},
	}}
	translated := stremio.Meta{Name: " \u200e ", Description: "\n\t ", Videos: []stremio.Video{
		{ID: "s:1:1", Season: 1, Episode: 1, Title: "  ", Overview: " "},
		{ID: "s:1:2", Season: 1, Episode: 2, Title: " ", Name: "Marée basse", Overview: "Marée basse."},
	}}
	shown := translation(base, translated)
	if shown.Name != "Tidewater" || shown.Description != "A tide." {
		t.Errorf("shown %q: %q", shown.Name, shown.Description)
	}
	var got []string
	for _, video := range shown.Videos {
		got = append(got, video.DisplayName()+"/"+video.Overview)
	}
	if want := []string{"Pilot/The pilot.", "Marée basse/Marée basse."}; !slices.Equal(got, want) {
		t.Errorf("episodes %q, want %q", got, want)
	}
}
