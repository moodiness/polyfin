package tmdb

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Overviews are a movie's or series' overviews, by language, as TMDB's
// translations give them: an ISO 639-1 code with the region TMDB gives
// it, as "fr-FR", else the code alone. Blank overviews are left out.
type Overviews map[string]string

// translations are TMDB's translations of a movie or series, appended to
// its details.
type translations struct {
	Translations []struct {
		Language string `json:"iso_639_1"`
		Region   string `json:"iso_3166_1"`
		Data     struct {
			Overview string `json:"overview"`
		} `json:"data"`
	} `json:"translations"`
}

// overviews are the overviews of the translations, never nil.
func (t translations) overviews() Overviews {
	kept := Overviews{}
	for _, translation := range t.Translations {
		language, overview := strings.ToLower(strings.TrimSpace(translation.Language)), strings.TrimSpace(translation.Data.Overview)
		if language == "" || overview == "" {
			continue
		}
		if region := strings.ToUpper(strings.TrimSpace(translation.Region)); region != "" {
			language += "-" + region
		}
		kept[language] = overview
	}
	return kept
}

// In returns the overview in the first of languages TMDB has one in, each
// an ISO 639-1 code, with a region or not: the one of that region, else
// of the language alone, else of the language's own region ("fr-FR",
// "de-DE"), else of the US, as TMDB's English is, else the first region
// by name. It is empty when none of languages has one.
func (o Overviews) In(languages ...string) string {
	for _, language := range languages {
		base, region, _ := strings.Cut(language, "-")
		base = strings.ToLower(base)
		if base == "" {
			continue
		}
		candidates := []string{base, base + "-" + strings.ToUpper(base), base + "-US"}
		if region != "" {
			candidates = slices.Insert(candidates, 0, base+"-"+strings.ToUpper(region))
		}
		for _, candidate := range candidates {
			if overview, ok := o[candidate]; ok {
				return overview
			}
		}
		for _, key := range slices.Sorted(maps.Keys(o)) {
			if strings.HasPrefix(key, base+"-") {
				return o[key]
			}
		}
	}
	return ""
}

// EpisodeOverview returns the overview of the episode of a season of the
// series TMDB identifies as id, in language (an ISO 639-1 code, with a
// region or not), empty when TMDB has none in it, from the season's
// answer in that language. An empty language asks TMDB's default,
// English: that answer is the one GuestStars and SeasonVotes read, so a
// season they read lately costs no request. ErrNotFound reports an
// episode the season does not list.
func (c *Client) EpisodeOverview(ctx context.Context, id, season, episode int, language string) (string, error) {
	var query url.Values
	if language != "" {
		query = url.Values{"language": {language}}
	}
	var answer struct {
		Episodes []struct {
			Number   int    `json:"episode_number"`
			Overview string `json:"overview"`
		} `json:"episodes"`
	}
	if err := c.get(ctx, "/tv/"+strconv.Itoa(id)+"/season/"+strconv.Itoa(season), query, &answer); err != nil {
		return "", err
	}
	for _, e := range answer.Episodes {
		if e.Number == episode {
			return strings.TrimSpace(e.Overview), nil
		}
	}
	return "", ErrNotFound
}
