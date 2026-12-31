package library

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/userdata"
)

// Next Up and Upcoming are kept for each user and each series the user
// watches or marked favorite, in next_up_series: the episode Next Up
// offers, the one a rewatch offers, the next one to come out, when its
// regular episodes last came out, and its coming episodes, worked out
// from the series' episodes and the user's data of them (see nextUpOf).
// Next Up and Upcoming read those rows, and describe only the episodes
// they answer (see NextUpEpisodes). NextUpChoices also compares the kept
// outlines of series with matching seasons. Neither asks an addon.
//
// A row is stale once what it is made of may have changed: the user's
// data of the series' episodes or of the series (see userdata.Store.
// ChangeEach), the series' order or dates as administrators edit them,
// or a listing of its episodes by the user. A read works out the stale
// rows of its user that the refresh did not try yet, from the
// descriptions kept, nextUpInline at most, the latest watched first; the
// refresh works out the others, and reads again the episodes of the
// series that may have new ones (see nextuprefresh.go).

const (
	// NextUpWindow is how long a series the user had watched to its last
	// released episode comes back to Next Up once a new episode is out,
	// when the app sets no date (nextUpDateCutoff): from that episode's
	// release, the latest one's when several came out.
	NextUpWindow = 60 * 24 * time.Hour
	// nextUpInline bounds the stale rows a read works out itself.
	nextUpInline = 64
	// nextUpUpcoming bounds the coming episodes kept of a series.
	nextUpUpcoming = 100
)

// errNotDescribed is the failure of a read of what is kept (see
// describedOnly) that would ask an addon.
var errNotDescribed = errors.New("the description is not kept")

type describedOnlyKey struct{}

// describedOnly marks ctx as a read of what Polyfin keeps: it asks no
// addon for a description it does not keep, and opens no IPTV series,
// whose provider it would ask for its details; the series' descriptions
// are read in the user's language as far as it is kept, as listings read
// them (see shown).
func describedOnly(ctx context.Context) context.Context {
	return withListing(context.WithValue(ctx, describedOnlyKey{}, true))
}

// DescribedOnly marks ctx as a read of what Polyfin keeps (see
// describedOnly): Next Up asked for one series reads its episodes so.
func DescribedOnly(ctx context.Context) context.Context { return describedOnly(ctx) }

func isDescribedOnly(ctx context.Context) bool {
	marked, _ := ctx.Value(describedOnlyKey{}).(bool)
	return marked
}

// NextUpSeries is what Polyfin keeps of a series a user watches or marked
// favorite, for Next Up and Upcoming, as of now.
type NextUpSeries struct {
	Series accounts.ID
	// seasonKeys narrow the search for the same season under another
	// series ID. A key alone never establishes a match.
	seasonKeys []int64
	// Alternate names the same next episode under a second series ID
	// when NextUpChoices verified the two seasons.
	Alternate accounts.ID
	// Watched is the latest date the user played or started one of its
	// episodes, nil when they did neither; Played tells whether they
	// played one.
	Watched *time.Time
	Played  bool
	// Next is the episode Next Up offers (see NextEpisode), and NextDate
	// when the furthest episode played was played, nil when none was.
	// Back is set when Next came out after that play, and after the
	// furthest episode played came out, the user having watched every
	// episode out then: the latest release since. It is set ahead for
	// Coming, which comes back so once out.
	Next     *accounts.ID
	NextDate *time.Time
	Back     *time.Time
	// Rewatch is the episode a rewatch offers (see RewatchEpisode), and
	// RewatchDate when the episode played last was played.
	Rewatch     *accounts.ID
	RewatchDate *time.Time
	// Coming is the episode that comes next once out, when every one out
	// after the furthest played is played, and ComingAt when it is out by
	// its date.
	Coming   *accounts.ID
	ComingAt *time.Time
	// Released is when the latest of its regular episodes out came out,
	// by its date.
	Released *time.Time
	// Upcoming are its episodes aired from the day before the row was
	// worked out on, specials included, the soonest first.
	Upcoming []UpcomingEpisode
}

// UpcomingEpisode is a coming episode, and when it airs.
type UpcomingEpisode struct {
	ID accounts.ID
	At time.Time
}

// ReleasedSince reports whether one of the series' regular episodes came
// out after t, by its date: an episode without one, or not out yet, never
// did.
func (n NextUpSeries) ReleasedSince(t time.Time) bool {
	return n.Released != nil && n.Released.After(t)
}

// asOf is n as of now: the coming episode, once out by its date, is the
// next one, back as nextUpOf found it.
func (n NextUpSeries) asOf(now time.Time) NextUpSeries {
	if n.Coming == nil || n.ComingAt == nil || n.ComingAt.After(now) {
		return n
	}
	if n.Next == nil {
		n.Next = n.Coming
	}
	if n.Released == nil || n.ComingAt.After(*n.Released) {
		n.Released = n.ComingAt
	}
	n.Coming, n.ComingAt = nil, nil
	return n
}

// RegularEpisodes are the places of a series' episodes, in order, but
// those of the specials, which Next Up leaves out: those its order shows
// in season 0.
func RegularEpisodes(episodes []EpisodeOutline) []int {
	regular := make([]int, 0, len(episodes))
	for place, episode := range episodes {
		if episode.Place.Season != 0 {
			regular = append(regular, place)
		}
	}
	return regular
}

// NextEpisode picks the episode to watch next among a series' episodes,
// in order: the first released, unplayed episode after the furthest one
// played, or the first episode when none was played. Specials are left
// out. A next episode already started is only offered when resumable is
// set. It returns the episode's place among episodes; date is when the
// furthest played episode was played, nil when none was.
func NextEpisode(episodes []EpisodeOutline, data map[accounts.ID]userdata.Data, resumable bool) (int, *time.Time, bool) {
	place, date, ok := nextUnplayed(episodes, data)
	if !ok || data[episodes[place].ID].Position > 0 && !resumable {
		return 0, nil, false
	}
	return place, date, true
}

// nextUnplayed is NextEpisode, its resume point aside.
func nextUnplayed(episodes []EpisodeOutline, data map[accounts.ID]userdata.Data) (int, *time.Time, bool) {
	regular := RegularEpisodes(episodes)
	furthest := furthestPlayed(episodes, regular, data)
	var date *time.Time
	if furthest >= 0 {
		date = data[episodes[regular[furthest]].ID].LastPlayed
	}
	for _, place := range regular[furthest+1:] {
		if !episodes[place].Available {
			break
		}
		if !data[episodes[place].ID].Played {
			return place, date, true
		}
	}
	return 0, date, false
}

// furthestPlayed is the index among regular, the places of a series'
// regular episodes, of the furthest one played; -1 when none was.
func furthestPlayed(episodes []EpisodeOutline, regular []int, data map[accounts.ID]userdata.Data) int {
	furthest := -1
	for i, place := range regular {
		if data[episodes[place].ID].Played {
			furthest = i
		}
	}
	return furthest
}

// RewatchEpisode picks the next episode of a rewatch among a series'
// episodes, in order, as Jellyfin 12.4 does with rewatching on: the first
// released, played episode after the played one the user played last
// (NextUpService.GetNextUpEpisodesBatch, lastWatchedByDateInfo and
// seriesNextPlayedIdMap). Specials are left out. When that episode has a
// resume point, there is none: Jellyfin asks for it without resumable
// episodes (TVSeriesManager.DetermineNextEpisodeForRewatching). It
// returns the episode's place among episodes; date is when the episode
// played last was played.
func RewatchEpisode(episodes []EpisodeOutline, data map[accounts.ID]userdata.Data) (int, *time.Time, bool) {
	place, date, ok := rewatchPlayed(episodes, data)
	if !ok || data[episodes[place].ID].Position > 0 {
		return 0, nil, false
	}
	return place, date, true
}

// rewatchPlayed is RewatchEpisode, its resume point aside.
func rewatchPlayed(episodes []EpisodeOutline, data map[accounts.ID]userdata.Data) (int, *time.Time, bool) {
	regular := RegularEpisodes(episodes)
	last := -1
	var date *time.Time
	for i, place := range regular {
		d := data[episodes[place].ID]
		if d.Played && d.LastPlayed != nil && (date == nil || d.LastPlayed.After(*date)) {
			last, date = i, d.LastPlayed
		}
	}
	if last < 0 {
		return 0, nil, false
	}
	for _, place := range regular[last+1:] {
		if episodes[place].Available && data[episodes[place].ID].Played {
			return place, date, true
		}
	}
	return 0, nil, false
}

// nextUpOf works out a row of a series whose episodes are listed, in
// order, from the user's data of its episodes, now. The next episode and
// the rewatch's are those of NextEpisode and RewatchEpisode, whatever
// their resume points, which change at each progress report: Next Up
// reads those as it answers. A change of these rules leaves the rows
// worked out before as they were: it comes with a migration marking every
// row stale (UPDATE next_up_series SET stale = true, changes = changes +
// 1, check_at = NULL).
func nextUpOf(series accounts.ID, episodes []EpisodeOutline, entries []userdata.Entry, now time.Time) NextUpSeries {
	n := NextUpSeries{Series: series}
	data := make(map[accounts.ID]userdata.Data, len(entries))
	for _, e := range entries {
		data[e.Item] = e.Data
		n.Played = n.Played || e.Played
		if e.LastPlayed != nil && (n.Watched == nil || e.LastPlayed.After(*n.Watched)) {
			n.Watched = e.LastPlayed
		}
	}
	regular := RegularEpisodes(episodes)
	furthest := furthestPlayed(episodes, regular, data)
	if place, date, ok := nextUnplayed(episodes, data); ok {
		n.Next, n.NextDate = &episodes[place].ID, date
	} else {
		n.NextDate = date
	}
	// An episode out after the furthest one played was played, and after
	// that one came out, comes back: the user had watched every episode
	// out then. Episodes released together by a date alone, which counts
	// as the end of its day, do not come back for a play on that day.
	var furthestOut *time.Time
	if furthest >= 0 {
		furthestOut = episodes[regular[furthest]].OutAt
	}
	back := func(out *time.Time) bool {
		return out != nil && n.NextDate != nil && out.After(*n.NextDate) && (furthestOut == nil || out.After(*furthestOut))
	}
	for _, place := range regular[furthest+1:] {
		e := episodes[place]
		if !e.Available {
			// The first not out yet comes next once out, unless one out
			// comes before it.
			if n.Next == nil && !data[e.ID].Played && e.OutAt != nil && e.OutAt.After(now) {
				n.Coming, n.ComingAt = &e.ID, e.OutAt
				if back(e.OutAt) {
					n.Back = e.OutAt
				}
			}
			break
		}
	}
	for _, place := range regular {
		if e := episodes[place]; e.Available && e.OutAt != nil && (n.Released == nil || e.OutAt.After(*n.Released)) {
			n.Released = e.OutAt
		}
	}
	// A next episode that came back is dated with the latest release
	// since.
	if n.Next != nil && n.NextDate != nil {
		var next EpisodeOutline
		for _, e := range episodes {
			if e.ID == *n.Next {
				next = e
				break
			}
		}
		if back(next.OutAt) {
			for _, place := range regular[furthest+1:] {
				if e := episodes[place]; e.Available && e.OutAt != nil && (n.Back == nil || e.OutAt.After(*n.Back)) {
					n.Back = e.OutAt
				}
			}
		}
	}
	if place, date, ok := rewatchPlayed(episodes, data); ok {
		n.Rewatch, n.RewatchDate = &episodes[place].ID, date
	}
	from := upcomingFrom(now)
	for _, e := range episodes {
		if e.PremiereDate != nil && !e.PremiereDate.Before(from) {
			n.Upcoming = append(n.Upcoming, UpcomingEpisode{ID: e.ID, At: *e.PremiereDate})
		}
	}
	slices.SortStableFunc(n.Upcoming, func(a, b UpcomingEpisode) int { return a.At.Compare(b.At) })
	n.Upcoming = n.Upcoming[:min(len(n.Upcoming), nextUpUpcoming)]
	return n
}

// upcomingFrom is the first instant of the day before now, UTC: Upcoming
// lists the episodes aired from then on, as Jellyfin 12.4 does
// (TvShowsController.GetUpcomingEpisodes).
func upcomingFrom(now time.Time) time.Time {
	now = now.UTC()
	return time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, time.UTC)
}

// UpcomingFrom is when Upcoming starts now (see upcomingFrom).
func UpcomingFrom(now time.Time) time.Time { return upcomingFrom(now) }

// nextUpRow is a row of next_up_series, its user's, and how many times it
// was marked stale; tried tells whether the refresh tried to work it out
// since.
type nextUpRow struct {
	NextUpSeries
	user    accounts.ID
	changes int64
	stale   bool
	tried   bool
}

const nextUpColumns = `user_id, series_id, stale, check_at IS NOT NULL, changes, watched_at, played, next_id, next_date, back_at,
	rewatch_id, rewatch_date, coming_id, coming_at, released_at, upcoming_ids, upcoming_at, season_keys`

func scanNextUp(row pgx.CollectableRow) (nextUpRow, error) {
	var r nextUpRow
	var ids []accounts.ID
	var at []time.Time
	if err := row.Scan(&r.user, &r.Series, &r.stale, &r.tried, &r.changes, &r.Watched, &r.Played, &r.Next, &r.NextDate, &r.Back,
		&r.Rewatch, &r.RewatchDate, &r.Coming, &r.ComingAt, &r.Released, &ids, &at, &r.seasonKeys); err != nil {
		return nextUpRow{}, err
	}
	for _, t := range []**time.Time{&r.Watched, &r.NextDate, &r.Back, &r.RewatchDate, &r.ComingAt, &r.Released} {
		if *t != nil {
			*t = new((*t).UTC())
		}
	}
	for i := range min(len(ids), len(at)) {
		r.Upcoming = append(r.Upcoming, UpcomingEpisode{ID: ids[i], At: at[i].UTC()})
	}
	return r, nil
}

// nextUpRows reads user's rows, the latest watched first, those never
// watched last.
func (s *Service) nextUpRows(ctx context.Context, user accounts.ID) ([]nextUpRow, error) {
	rows, err := s.db.Query(ctx, "SELECT "+nextUpColumns+` FROM next_up_series WHERE user_id = $1
		ORDER BY watched_at DESC NULLS LAST, series_id`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanNextUp)
}

// NextUp lists the series user watches or marked favorite, as of now,
// the latest watched first, those never watched last: an indexed read of
// their rows. It first works out from what is kept the rows that are
// stale and that the refresh did not try yet, nextUpInline at most, the
// latest watched first; the others are read as they were, and the series
// not worked out yet name no episode.
func (s *Service) NextUp(ctx context.Context, user accounts.User) ([]NextUpSeries, error) {
	rows, err := s.nextUpRows(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	var stale []nextUpRow
	for _, r := range rows {
		if r.stale && !r.tried && len(stale) < nextUpInline {
			stale = append(stale, r)
		}
	}
	if len(stale) > 0 {
		if err := s.workOut(ctx, user, stale, false); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			s.logger.Debug("Next Up could not be worked out", "user", user.Name, "error", err)
		} else if rows, err = s.nextUpRows(ctx, user.ID); err != nil {
			return nil, err
		}
	}
	now := s.now()
	result := make([]NextUpSeries, len(rows))
	for i, r := range rows {
		result[i] = r.asOf(now)
	}
	return result, nil
}

// unlimited is v without the user's parental control and blocked
// genres: a row is worked out for every series the user watches, and Next
// Up and Upcoming leave out, as they describe its episodes, those the
// user cannot reach now (see NextUpEpisodes).
func unlimited(v view) view {
	v.parental, v.genres = accounts.ParentalControl{}, nil
	return v
}

// workOut works out the rows of user, from what is kept, and from the
// addons too when fetch is set, as the refresh does: a row not stale is
// then one due, whose series' episodes are read again from its addon (see
// nextUpFetch). A row the user no longer has data of, favorite aside, is
// deleted, and so is that of an item that is no series. A series whose
// episodes cannot be listed keeps its row stale for the refresh when
// fetch is not set; with it, the row is kept without episodes, the series
// left out of Next Up and Upcoming until a later refresh lists it again.
// A row marked stale meanwhile stays stale, without a check date, so that
// the next read or round works it out again. The rows are taken in the
// order of their series, as userdata.Store.ChangeEach marks them, so that
// both wait for each other rather than lock each other.
func (s *Service) workOut(ctx context.Context, user accounts.User, rows []nextUpRow, fetch bool) error {
	v, err := s.view(ctx, user)
	if err != nil {
		return err
	}
	v = unlimited(v)
	slices.SortFunc(rows, func(a, b nextUpRow) int { return bytes.Compare(a.Series[:], b.Series[:]) })
	series := make([]accounts.ID, len(rows))
	for i, r := range rows {
		series[i] = r.Series
	}
	ahead, err := s.withPreloaded(ctx, series)
	if err != nil {
		return err
	}
	var paused map[accounts.ID]bool
	if fetch {
		// The refresh needs the same series records as the listing,
		// but must still be able to open a series at its provider.
		paused = s.nextUpFetchAll(ahead, v, rows)
	}
	kept := describedOnly(ahead)
	found := s.listAll(kept, v, series)
	entries, err := s.userData.SeriesEpisodes(ctx, user.ID, series)
	if err != nil {
		return err
	}
	bySeries := make(map[accounts.ID][]userdata.Entry, len(series))
	for _, e := range entries {
		bySeries[e.Series] = append(bySeries[e.Series], e)
	}
	own, err := s.userData.Get(ctx, user.ID, series)
	if err != nil {
		return err
	}
	now := s.now()
	batch := &pgx.Batch{}
	worked := make([]NextUpSeries, len(rows))
	for i, r := range rows {
		id := r.Series
		l := found[i]
		if len(bySeries[id]) == 0 && (!own[id].Favorite || l == nil && !s.seriesRecord(kept, id)) {
			batch.Queue("DELETE FROM next_up_series WHERE user_id = $1 AND series_id = $2 AND changes = $3", user.ID, id, r.changes)
			found[i] = nil
			continue
		}
		if l == nil && (!fetch || paused[id]) {
			// Tried again later, by the refresh.
			if fetch {
				batch.Queue("UPDATE next_up_series SET check_at = $3 WHERE user_id = $1 AND series_id = $2 AND changes = $4",
					user.ID, id, now.Add(nextUpRetry), r.changes)
			}
			continue
		}
		var outlines []EpisodeOutline
		if l != nil {
			outlines = l.outlines
		}
		// A series whose episodes are not listed keeps the user's data of
		// it alone, for its place.
		n := nextUpOf(id, outlines, bySeries[id], now)
		worked[i] = n
		ids := make([]accounts.ID, len(n.Upcoming))
		at := make([]time.Time, len(n.Upcoming))
		for j, u := range n.Upcoming {
			ids[j], at[j] = u.ID, u.At
		}
		check := nextUpCheck(n, len(outlines) > 0, now)
		if paused[id] {
			check = now.Add(nextUpRetry)
		}
		batch.Queue(`UPDATE next_up_series SET stale = changes <> $3, watched_at = $4, played = $5, next_id = $6, next_date = $7,
				back_at = $8, rewatch_id = $9, rewatch_date = $10, coming_id = $11, coming_at = $12, released_at = $13,
				upcoming_ids = $14, upcoming_at = $15, listed = $16, worked_at = $17,
				check_at = CASE WHEN changes = $3 THEN $18::timestamptz END, season_keys = $19
			WHERE user_id = $1 AND series_id = $2`,
			user.ID, id, r.changes, n.Watched, n.Played, n.Next, n.NextDate, n.Back, n.Rewatch, n.RewatchDate, n.Coming,
			n.ComingAt, n.Released, ids, at, len(outlines) > 0, now, check, l.seasonKeys())
	}
	// The episodes the rows name are recorded, so that Next Up and
	// Upcoming describe them at once, and the others after the request,
	// as a listing of the series would; the refresh's at once.
	later := ctx
	if fetch {
		later = context.WithoutCancel(ctx)
	}
	if err := s.recordPicked(later, series, found, func(i int) []accounts.ID {
		n := worked[i]
		var ids []accounts.ID
		for _, id := range []*accounts.ID{n.Next, n.Rewatch, n.Coming} {
			if id != nil {
				ids = append(ids, *id)
			}
		}
		for _, u := range n.Upcoming {
			ids = append(ids, u.ID)
		}
		return ids
	}); err != nil {
		return err
	}
	if batch.Len() == 0 {
		return nil
	}
	return s.db.SendBatch(ctx, batch).Close()
}

// seriesRecord reports whether id is recorded as a series, or as a title
// shown as one, as ctx read it ahead.
func (s *Service) seriesRecord(ctx context.Context, id accounts.ID) bool {
	r, err := s.load(ctx, id)
	return err == nil && (r.Kind == KindSeries || r.shownTitle())
}

// NextUpListed tells that user listed the episodes of series, which may
// show it episodes its row does not know: the row is worked out again,
// unless it was within the last minute.
func (s *Service) NextUpListed(ctx context.Context, user, series accounts.ID) {
	if _, err := s.db.Exec(ctx, `UPDATE next_up_series SET stale = true, changes = changes + 1, check_at = NULL
		WHERE user_id = $1 AND series_id = $2 AND NOT stale AND worked_at < $3`, user, series, s.now().Add(-time.Minute)); err != nil &&
		ctx.Err() == nil {
		s.logger.Debug("Next Up could not be told of a listing of a series' episodes", "error", err)
	}
}

// nextUpChanged marks stale, for every user, the rows of the series of
// id, a series or one of its seasons or episodes: what administrators
// edited of it may change its episodes' order or dates.
func (s *Service) nextUpChanged(ctx context.Context, id accounts.ID) error {
	series := id
	if r, err := s.load(ctx, id); err == nil && (r.Kind == KindSeason || r.Kind == KindEpisode) {
		series = r.seriesItemID()
	}
	_, err := s.db.Exec(ctx, `UPDATE next_up_series SET stale = true, changes = changes + 1, check_at = NULL WHERE series_id = $1`, series)
	return err
}

// FillNextUp makes the rows missing, stale for a read or the refresh to
// work out, the latest watched first: one for each series a user played
// or started an episode of, dated with the latest play, and one for each
// title they marked favorite that is recorded as a series, or as a movie
// of the other types, which may be shown as a series (see shownTitle):
// those a change of the favorite would make a row for, and workOut keeps.
// Those are the rows of the histories recorded before Polyfin kept Next
// Up, after the upgrade to it or the restore of an older backup, whose
// migration 0307 leaves next_up_fill a row: Polyfin fills them in at its
// next start, before Next Up is read, and takes that row away in the same
// transaction, so that later starts read nothing more, and a stop midway
// leaves the fill to the next start. Since, every change of the users'
// data marks or makes its row (see userdata.Store.ChangeEach). It returns
// how many rows it made.
func (s *Service) FillNextUp(ctx context.Context) (int, error) {
	made := 0
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM next_up_fill WHERE pending`)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		for _, fill := range []string{
			`INSERT INTO next_up_series (user_id, series_id, watched_at, played)
			SELECT user_id, series_id, max(last_played_at), bool_or(played)
			FROM user_data d
			WHERE series_id IS NOT NULL AND (played OR position_ticks > 0 OR last_played_at IS NOT NULL)
				AND NOT EXISTS (SELECT 1 FROM next_up_series n WHERE n.user_id = d.user_id AND n.series_id = d.series_id)
			GROUP BY user_id, series_id
			ON CONFLICT (user_id, series_id) DO NOTHING`,
			`INSERT INTO next_up_series (user_id, series_id)
			SELECT d.user_id, d.item_id
			FROM user_data d JOIN items i ON i.id = d.item_id
			WHERE d.favorite AND d.series_id IS NULL
				AND (i.kind = 'series' OR i.kind = 'movie'
					AND i.data->'meta'->>'type' NOT IN ('', 'movie', 'anime.movie', 'series', 'anime.series', 'anime', 'collection', 'tv'))
				AND NOT EXISTS (SELECT 1 FROM next_up_series n WHERE n.user_id = d.user_id AND n.series_id = d.item_id)
			ON CONFLICT (user_id, series_id) DO NOTHING`,
		} {
			tag, err := tx.Exec(ctx, fill)
			if err != nil {
				return err
			}
			made += int(tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return made, nil
}

// Within reports which of titles lie under the folder parent, from their
// records alone, as Ancestors tells it of a title's item: parent lists the
// title, or a folder it lists does, six levels up at most. It describes
// none of them, nor asks any addon: Next Up and Upcoming in a library
// read it of every series the user watches.
func (s *Service) Within(ctx context.Context, titles []accounts.ID, parent accounts.ID) (map[accounts.ID]bool, error) {
	within := map[accounts.ID]bool{}
	// at is where each title not placed yet stands: its folder, then that
	// folder's.
	at := make(map[accounts.ID]accounts.ID, len(titles))
	next := titles
	for range 7 {
		if len(next) == 0 {
			break
		}
		records, err := s.loadAll(ctx, next)
		if err != nil {
			return nil, err
		}
		folders := make(map[accounts.ID]accounts.ID, len(records))
		for _, r := range records {
			if r.Parent != nil {
				folders[r.ID] = *r.Parent
			}
		}
		if len(at) == 0 {
			for _, title := range titles {
				if folder, ok := folders[title]; ok {
					at[title] = folder
				}
			}
		} else {
			for title, folder := range at {
				if up, ok := folders[folder]; ok {
					at[title] = up
				} else {
					delete(at, title)
				}
			}
		}
		seen := map[accounts.ID]bool{}
		next = next[:0:0]
		for title, folder := range at {
			if folder == parent {
				within[title] = true
				delete(at, title)
			} else if !seen[folder] {
				seen[folder] = true
				next = append(next, folder)
			}
		}
	}
	return within, nil
}
