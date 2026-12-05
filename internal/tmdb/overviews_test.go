package tmdb

import (
	"errors"
	"strings"
	"testing"
)

// A title's details give its overviews in every language of its
// translations, blank ones left out, and its original language, from the
// one request of its credits.
func TestTitleDetailsGiveTheOverviewsOfEveryLanguage(t *testing.T) {
	t.Parallel()
	translation := func(language, region, overview string) map[string]any {
		return map[string]any{"iso_639_1": language, "iso_3166_1": region, "data": map[string]any{"overview": overview}}
	}
	client, asked := creditsServer(t, map[string]any{"/3/tv/2031": map[string]any{"original_language": "JA",
		"translations": map[string]any{"translations": []any{translation("fr", "FR", " Une marée. "), translation("en", "US", "A tide."),
			translation("ja", "JP", "Shio."), translation("de", "DE", " \n ")}}}})
	details, err := client.TitleDetails(t.Context(), TV, "2031", "fr", jellyfinLimit)
	if err != nil {
		t.Fatal(err)
	}
	want := Overviews{"fr-FR": "Une marée.", "en-US": "A tide.", "ja-JP": "Shio."}
	if len(details.Overviews) != len(want) || details.OriginalLanguage != "ja" {
		t.Fatalf("overviews %q, original language %q", details.Overviews, details.OriginalLanguage)
	}
	for language, overview := range want {
		if details.Overviews[language] != overview {
			t.Errorf("%s: %q, want %q", language, details.Overviews[language], overview)
		}
	}
	if got := asked(); len(got) != 1 ||
		!strings.Contains(got[0], "append_to_response=aggregate_credits%2Ccredits%2Cwatch%2Fproviders%2Ctranslations") {
		t.Errorf("TMDB was asked %v", got)
	}
}

// An overview is the first of the languages asked TMDB has one in: of the
// region asked, else the language alone, its own region, the US, else the
// first region by name.
func TestOverviewsInTheFirstLanguageTMDBHasOneIn(t *testing.T) {
	t.Parallel()
	o := Overviews{"fr-CA": "Québec", "fr-FR": "France", "en-GB": "Britain", "en-US": "States", "pt-BR": "Brasil", "zh-TW": "Taiwan",
		"zh-CN": "China"}
	for _, c := range []struct {
		languages []string
		want      string
	}{
		{[]string{"fr"}, "France"},
		{[]string{"fr-CA"}, "Québec"},
		{[]string{"fr-BE"}, "France"},
		{[]string{"en"}, "States"},
		{[]string{"en-GB"}, "Britain"},
		{[]string{"pt"}, "Brasil"},
		{[]string{"zh"}, "China"},
		{[]string{"de", "en"}, "States"},
		{[]string{"de", "it", ""}, ""},
	} {
		if got := o.In(c.languages...); got != c.want {
			t.Errorf("%v: %q, want %q", c.languages, got, c.want)
		}
	}
}

// An episode's overview comes from its season's answer in the language
// asked, TMDB's default without one, which guest stars share.
func TestAnEpisodesOverviewIsReadInALanguage(t *testing.T) {
	t.Parallel()
	client, asked := creditsServer(t, map[string]any{"/3/tv/2031/season/1": map[string]any{"episodes": []any{
		map[string]any{"episode_number": 1, "overview": " The pilot. ", "guest_stars": []any{map[string]any{"id": 7, "name": "Guest"}}},
		map[string]any{"episode_number": 2, "overview": ""},
	}}})
	if overview, err := client.EpisodeOverview(t.Context(), 2031, 1, 1, ""); err != nil || overview != "The pilot." {
		t.Errorf("the pilot: %q, %v", overview, err)
	}
	if overview, err := client.EpisodeOverview(t.Context(), 2031, 1, 2, ""); err != nil || overview != "" {
		t.Errorf("the second episode: %q, %v", overview, err)
	}
	if _, err := client.EpisodeOverview(t.Context(), 2031, 1, 3, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("an episode the season does not list: %v", err)
	}
	if guests, err := client.GuestStars(t.Context(), 2031, 1, 1, jellyfinLimit); err != nil || len(guests) != 1 {
		t.Errorf("guest stars %+v, %v", guests, err)
	}
	if _, err := client.EpisodeOverview(t.Context(), 2031, 1, 1, "fr"); err != nil {
		t.Fatal(err)
	}
	if got := asked(); len(got) != 2 || got[0] != "/3/tv/2031/season/1?" || got[1] != "/3/tv/2031/season/1?language=fr" {
		t.Errorf("TMDB was asked %v", got)
	}
}
