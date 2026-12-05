package library

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/tmdb"
)

// Overviews from TMDB.
//
// A movie, series or episode shows the overview of its description in the
// user's language, else that of the server's description (see shown). Text
// of nothing but spaces and direction marks counts as none (see blank).
// When no description gives one, and the settings hold the server's TMDB
// key, it shows TMDB's: in the user's metadata language, else English,
// else the title's original language (see overviewLanguages).
//
// A movie's or series' overviews come with its credits (see
// titlecredits.go): TMDB's translations are appended to the request of its
// details, and kept with them, so they cost no request of their own. A
// title's page has them read, as its credits; listings show none, and ask
// TMDB nothing. An episode's come from TMDB's answer about its season in
// a language, kept in memory as TMDB's answers are (see tmdb.Client), and
// asked only as the episode's page opens: its season in the user's
// language, then in English, the answer its guest stars read already,
// then in the series' original language, each only while the ones before
// give none.

// blank reports whether text holds nothing but spaces and direction
// marks, which show as no text.
func blank(text string) bool {
	return strings.TrimFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) }) == ""
}

// nonBlank is text, but empty when it is blank.
func nonBlank(text string) string {
	if blank(text) {
		return ""
	}
	return text
}

// overviewLanguages are the languages a user is shown TMDB's overview of a
// title in, in order: theirs (see peopleLanguage), English, then the
// title's original language, empty when TMDB gives none.
func overviewLanguages(language, original string) []string {
	languages := []string{language, englishBiography}
	if original != "" {
		languages = append(languages, original)
	}
	return languages
}

// tmdbOverview gives a movie or series of no overview TMDB's, as kept
// with its credits (see titlecredits.go), in the first of the user's
// overview languages TMDB has one in. It asks TMDB nothing: the title's
// page has its credits read (see AwaitTitleCredits). The overviews of
// every language are read for this title only, never with the credits
// that listings read.
func (s *Service) tmdbOverview(ctx context.Context, v view, item *Item) {
	if item.Overview != "" || item.Kind != KindMovie && item.Kind != KindSeries || !s.lookups.Enabled() {
		return
	}
	key, ok := titleCreditsKey(item.Kind, item.ProviderIDs)
	if !ok {
		return
	}
	k, ok, err := s.keptOne(ctx, key)
	if err != nil || !ok || !k.describes(item.ID) {
		return
	}
	var overviews tmdb.Overviews
	if err := s.db.QueryRow(ctx, `SELECT overviews FROM title_credits WHERE kind = $1 AND provider = $2 AND id = $3`,
		string(key.kind), key.provider, key.id).Scan(&overviews); err != nil {
		return
	}
	item.Overview = stremio.Cut(overviews.In(overviewLanguages(v.peopleLanguage, k.originalLanguage)...), stremio.MaxOverview)
}

// EpisodeOverview returns the overview an episode shows as user opens its
// page: its own, else TMDB's, in the first of the user's overview
// languages TMDB has one in, the season of the episode asked in each
// language until one does. TMDB is not asked without the server's TMDB
// key, for another kind of item, or for an episode TMDB does not number.
// It waits s.creditsWait at most: an answer TMDB gives later is kept for
// the next open (see tmdb.Client).
func (s *Service) EpisodeOverview(ctx context.Context, user accounts.User, episode Item) string {
	if !s.asksEpisodeOverview(episode) {
		return episode.Overview
	}
	ctx, cancel := context.WithTimeout(ctx, s.creditsWait)
	defer cancel()
	found := make(chan string, 1)
	go func() { found <- s.tmdbEpisodeOverview(ctx, user, episode) }()
	select {
	case overview := <-found:
		return overview
	case <-ctx.Done():
		return ""
	}
}

// asksEpisodeOverview reports whether TMDB is asked for the overview of
// episode (see EpisodeOverview).
func (s *Service) asksEpisodeOverview(episode Item) bool {
	return episode.Kind == KindEpisode && episode.Overview == "" && s.tmdb.Enabled() && episode.SeriesID != (accounts.ID{})
}

// tmdbEpisodeOverview is TMDB's overview of episode for user (see
// EpisodeOverview), however long TMDB takes to give it, empty when TMDB
// has none.
func (s *Service) tmdbEpisodeOverview(ctx context.Context, user accounts.User, episode Item) string {
	place, err := s.tmdbEpisode(ctx, episode)
	if err != nil {
		if !errors.Is(err, tmdb.ErrNotFound) && ctx.Err() == nil {
			s.logger.Debug("An episode's overview could not be read", "episode", episode.ID.String(), "error", err)
		}
		return ""
	}
	original := ""
	if key, ok := titleCreditsKey(KindSeries, s.providerIDs(place.series.ID, *place.series.Meta)); ok && s.lookups.Enabled() {
		if k, ok, err := s.keptOne(ctx, key); err == nil && ok && k.details {
			original = k.originalLanguage
		}
	}
	// English is TMDB's default language: asked without one, the season is
	// the answer the episode's guest stars read.
	var asked []string
	for _, language := range overviewLanguages(peopleLanguage(user, s.settings()), original) {
		if strings.EqualFold(language, englishBiography) {
			language = ""
		}
		if slices.Contains(asked, language) {
			continue
		}
		asked = append(asked, language)
		overview, err := s.tmdb.EpisodeOverview(ctx, place.id, place.season, place.number, language)
		if err != nil {
			if !errors.Is(err, tmdb.ErrNotFound) && ctx.Err() == nil {
				s.logger.Debug("An episode's overview could not be read", "episode", episode.ID.String(), "error", err)
			}
			return ""
		}
		if overview = nonBlank(overview); overview != "" {
			return stremio.Cut(overview, stremio.MaxOverview)
		}
	}
	return ""
}
