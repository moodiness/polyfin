package library

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/tmdb"
)

// Episodes' guest stars.
//
// While the settings hold the server's TMDB key, an episode's page lists
// after its own people the guest stars TMDB credits the episode, at most
// Settings.TMDBCastLimit of them in billing order, each with their TMDB
// identifier, character and photo. They come from the answer about the
// episode's season (see tmdb.Client.GuestStars), which TMDB's episode
// ratings share and which is kept for a while: an episode whose season
// was read lately costs no request, another one request for its whole
// season. The episode is found in TMDB's numbering as its series' lengths
// find theirs (see lengths.go). Each guest star not in the series' own
// people is recorded as credited in the series, so that their page opens
// and lists it; the series' next credits from TMDB leave them out again
// until one of its episodes' pages opens.

// GuestStars returns the guest stars TMDB credits episode in, as user
// opens its page, but those it already credits: none without the
// server's TMDB key, for another kind of item, or when TMDB does not
// know the episode. It waits s.creditsWait at most.
func (s *Service) GuestStars(ctx context.Context, user accounts.User, episode Item) []Person {
	if episode.Kind != KindEpisode || !s.tmdb.Enabled() || episode.SeriesID == (accounts.ID{}) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, s.creditsWait)
	defer cancel()
	guests, err := s.guestStars(ctx, user, episode)
	if err != nil {
		if !errors.Is(err, tmdb.ErrNotFound) && ctx.Err() == nil {
			s.logger.Debug("An episode's guest stars could not be read", "episode", episode.ID.String(), "error", err)
		}
		return nil
	}
	return guests
}

// tmdbPlace is an episode in TMDB's numbering: the record of its series,
// the series' TMDB identifier, and the episode's season and number there.
type tmdbPlace struct {
	series             record
	id, season, number int
}

// tmdbEpisode finds episode in TMDB's numbering, as its series' lengths
// find theirs (see lengths.go): tmdb.ErrNotFound for an episode TMDB does
// not number.
func (s *Service) tmdbEpisode(ctx context.Context, episode Item) (tmdbPlace, error) {
	r, err := s.load(ctx, episode.SeriesID)
	if err != nil {
		return tmdbPlace{}, err
	}
	if r.Meta == nil {
		return tmdbPlace{}, tmdb.ErrNotFound
	}
	series := r.Meta.ID
	ids := s.providerIDs(r.ID, *r.Meta)
	tmdbID, imdb := describedNumber(stremio.Text(ids["Tmdb"])), cmp.Or(r.Meta.ImdbID, series)
	known, err := s.knownEpisodes(ctx, []string{series})
	if err != nil {
		return tmdbPlace{}, err
	}
	numbering, err := s.numbering(ctx, s.serverView(ctx), series, tmdbID, imdb, known[series])
	if err != nil {
		return tmdbPlace{}, err
	}
	if tmdbID == 0 {
		if tmdbID, err = s.seriesTMDB(ctx, series, imdb); err != nil {
			return tmdbPlace{}, err
		}
	}
	season, number, ok := numbering.ToTMDB(episode.ParentIndexNumber, episode.IndexNumber)
	if tmdbID <= 0 || !ok {
		return tmdbPlace{}, tmdb.ErrNotFound
	}
	return tmdbPlace{series: r, id: tmdbID, season: season, number: number}, nil
}

func (s *Service) guestStars(ctx context.Context, user accounts.User, episode Item) ([]Person, error) {
	place, err := s.tmdbEpisode(ctx, episode)
	if err != nil {
		return nil, err
	}
	r := place.series
	credits, err := s.tmdb.GuestStars(ctx, place.id, place.season, place.number, s.settings().TMDBCastLimit)
	if err != nil {
		return nil, err
	}
	if len(credits) == 0 {
		return nil, nil
	}
	seriesItem, err := s.Item(ctx, user, episode.SeriesID)
	if err != nil {
		return nil, err
	}
	credited := func(p Person) bool {
		return slices.ContainsFunc(episode.People, func(o Person) bool { return o.ID == p.ID })
	}
	var guests []Person
	var records []*record
	for _, p := range s.tmdbPeople(credits, episode.People) {
		if credited(p) || slices.ContainsFunc(guests, func(o Person) bool { return o.ID == p.ID }) {
			continue
		}
		guests = append(guests, p)
		if slices.ContainsFunc(seriesItem.People, func(o Person) bool { return o.ID == p.ID }) {
			continue
		}
		key := personKey(p.Name)
		if p.ID != PersonID(p.Name) {
			key = personTMDBKey(p.TMDB)
		}
		records = append(records, &record{ID: p.ID, Key: key, Kind: KindPerson, Person: &Person{Name: p.Name, Image: p.Image}, TMDBID: p.TMDB,
			Credits: map[string][]string{episode.SeriesID.String(): {tmdb.GuestStar}}, Confined: r.Confined})
	}
	slices.SortFunc(records, func(a, b *record) int { return bytes.Compare(a.ID[:], b.ID[:]) })
	if len(records) > 0 {
		if err := s.upsert(context.WithoutCancel(ctx), records, mergedPerson); err != nil {
			return nil, err
		}
	}
	return guests, nil
}
