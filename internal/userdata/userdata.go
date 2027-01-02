// Package userdata keeps what each user did with each item: whether it was
// played and how often, where playback stopped, and whether the user marked
// it as a favorite or rated it. It applies the rules a Jellyfin server
// applies to playback reports and to played marks.
package userdata

import (
	"bytes"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/database"
)

// tick is Jellyfin's unit of time.
const tick = 100 * time.Nanosecond

// Data is a user's state for one item. The zero value is an item the user
// never touched.
type Data struct {
	Played    bool
	PlayCount int
	// Position is the resume point, zero when there is none; Runtime is the
	// runtime it was measured against, zero when unknown.
	Position time.Duration
	Runtime  time.Duration
	Favorite bool
	// Rating is the user's rating from 0 to 10, nil when the item is not
	// rated.
	Rating     *float64
	LastPlayed *time.Time
	// ResumeRemoved is when the user last took the item off Continue
	// Watching (see RemoveResume), nil if never.
	ResumeRemoved *time.Time
}

// likedFrom is the lowest rating a user likes an item with, as Jellyfin's
// UserItemData reads a rating.
const likedFrom = 6.5

// Likes tells whether the user likes the item, as Jellyfin reads a
// rating: from likedFrom, nil when the item is not rated.
func (d Data) Likes() *bool {
	if d.Rating == nil {
		return nil
	}
	return new(*d.Rating >= likedFrom)
}

// Item names an item whose data changes. Episodes name their series and
// season, which count their played episodes; Song marks a song, so that
// the songs a user played are listed by the date and the count of their
// plays alone (see library.Service.PlayedSongs).
type Item struct {
	ID, Series, Season accounts.ID
	Song               bool
}

// Why a user's data was saved, by the names Jellyfin gives its save
// reasons: a playback that started, reported its position or finished, a
// played mark, a rating or a favorite, or data an app sent as it is.
const (
	SavedPlaybackStart    = "PlaybackStart"
	SavedPlaybackProgress = "PlaybackProgress"
	SavedPlaybackFinished = "PlaybackFinished"
	SavedTogglePlayed     = "TogglePlayed"
	SavedUpdateUserRating = "UpdateUserRating"
	SavedUpdateUserData   = "UpdateUserData"
)

// Entry is the data of one item, as lists return it; Series and Season are
// zero but for episodes.
type Entry struct {
	Item, Series, Season accounts.ID
	Data
}

// Counts are the episodes under a series or season the user played, and
// those with a resume point.
type Counts struct {
	Played, Resumable int
}

// Store keeps user data in PostgreSQL.
type Store struct {
	db db
}

// db is a pool, or a transaction: another package's (see InTx), or a
// test's that counts the rows a change writes.
type db interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// New returns a store backed by db.
func New(db *pgxpool.Pool) *Store {
	return &Store{db: db}
}

// InTx returns a store whose changes are part of tx, as those of another
// package that moves items in the same transaction (see Store.Follow).
func InTx(tx pgx.Tx) *Store {
	return &Store{db: tx}
}

const columns = `item_id, coalesce(series_id, '00000000-0000-0000-0000-000000000000'),
	coalesce(season_id, '00000000-0000-0000-0000-000000000000'),
	played, play_count, position_ticks, runtime_ticks, favorite, rating, last_played_at, resume_removed_at`

// storedEntry holds the database values without pointers into the
// caller's Data. A change can edit a rating or timestamp in place.
type storedEntry struct {
	item, series, season      accounts.ID
	played, favorite          bool
	count                     int
	position, runtime         int64
	rating                    pgtype.Float8
	lastPlayed, resumeRemoved pgtype.Timestamptz
}

func readEntries(rows pgx.Rows, add func(storedEntry)) error {
	var e storedEntry
	_, err := pgx.ForEachRow(rows, []any{&e.item, &e.series, &e.season, &e.played, &e.count, &e.position, &e.runtime,
		&e.favorite, &e.rating, &e.lastPlayed, &e.resumeRemoved}, func() error {
		add(e)
		return nil
	})
	return err
}

func (e storedEntry) data() Data {
	d := Data{Played: e.played, PlayCount: e.count, Position: time.Duration(e.position) * tick, Runtime: time.Duration(e.runtime) * tick,
		Favorite: e.favorite}
	if e.rating.Valid {
		d.Rating = new(e.rating.Float64)
	}
	if e.lastPlayed.Valid {
		d.LastPlayed = new(e.lastPlayed.Time.UTC())
	}
	if e.resumeRemoved.Valid {
		d.ResumeRemoved = new(e.resumeRemoved.Time.UTC())
	}
	return d
}

func (s *Store) entries(ctx context.Context, query string, args ...any) ([]Entry, error) {
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	entries := []Entry{}
	err = readEntries(rows, func(e storedEntry) {
		entries = append(entries, Entry{Item: e.item, Series: e.series, Season: e.season, Data: e.data()})
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

const (
	resumeFrom  = " FROM user_data WHERE user_id = $1 AND position_ticks > 0"
	resumeOrder = " ORDER BY last_played_at DESC NULLS LAST, item_id"
)

// The statements listings run on every request, prepared on each new
// connection (see database.Listing).
var (
	itemsData = database.Listing("SELECT " + columns + " FROM user_data WHERE user_id = $1 AND item_id = ANY($2)")
	counted   = database.Listing(`
		SELECT series_id, count(*) FILTER (WHERE played), count(*) FILTER (WHERE position_ticks > 0)
		FROM user_data WHERE user_id = $1 AND series_id = ANY($2) GROUP BY series_id
		UNION ALL
		SELECT season_id, count(*) FILTER (WHERE played), count(*) FILTER (WHERE position_ticks > 0)
		FROM user_data WHERE user_id = $1 AND season_id = ANY($2) GROUP BY season_id`)
	resumable     = database.Listing("SELECT " + columns + resumeFrom + resumeOrder)
	resumeIDs     = database.Listing("SELECT item_id" + resumeFrom + resumeOrder)
	resumeSingles = database.Listing("SELECT item_id" + resumeFrom + " AND series_id IS NULL" + resumeOrder)
	watchedSeries = database.Listing(`SELECT series_id, last_played_at FROM (
			SELECT DISTINCT ON (series_id) series_id, last_played_at, item_id FROM user_data
			WHERE user_id = $1 AND series_id IS NOT NULL AND last_played_at IS NOT NULL
			ORDER BY series_id, last_played_at DESC NULLS LAST, item_id) latest
		ORDER BY last_played_at DESC, item_id`)
	seriesEpisodes = database.Listing("SELECT " + columns + ` FROM user_data
		WHERE user_id = $1 AND series_id = ANY($2) AND (played OR position_ticks > 0 OR last_played_at IS NOT NULL)
		ORDER BY last_played_at DESC NULLS LAST, item_id`)
)

// Get returns the user's data for those of ids that have any.
func (s *Store) Get(ctx context.Context, user accounts.ID, ids []accounts.ID) (map[accounts.ID]Data, error) {
	result := make(map[accounts.ID]Data, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	rows, err := s.db.Query(ctx, itemsData, user, ids)
	if err != nil {
		return nil, err
	}
	if err := readEntries(rows, func(e storedEntry) { result[e.item] = e.data() }); err != nil {
		return nil, err
	}
	return result, nil
}

// EpisodeCounts counts, for each series or season in parents, the episodes
// under it the user played and those with a resume point.
func (s *Store) EpisodeCounts(ctx context.Context, user accounts.ID, parents []accounts.ID) (map[accounts.ID]Counts, error) {
	result := make(map[accounts.ID]Counts, len(parents))
	if len(parents) == 0 {
		return result, nil
	}
	rows, err := s.db.Query(ctx, counted, user, parents)
	if err != nil {
		return nil, err
	}
	var parent accounts.ID
	var counts Counts
	_, err = pgx.ForEachRow(rows, []any{&parent, &counts.Played, &counts.Resumable}, func() error {
		result[parent] = counts
		return nil
	})
	return result, err
}

// SeriesLastPlayed returns, for each series in series, when the user last
// played one of its episodes they played through, as Jellyfin's
// SeriesDatePlayed sort reads it; series without one are missing.
func (s *Store) SeriesLastPlayed(ctx context.Context, user accounts.ID, series []accounts.ID) (map[accounts.ID]time.Time, error) {
	result := make(map[accounts.ID]time.Time, len(series))
	if len(series) == 0 {
		return result, nil
	}
	rows, err := s.db.Query(ctx, `SELECT series_id, max(last_played_at) FROM user_data
		WHERE user_id = $1 AND series_id = ANY($2) AND played AND last_played_at IS NOT NULL GROUP BY series_id`, user, series)
	if err != nil {
		return nil, err
	}
	var id accounts.ID
	var at time.Time
	_, err = pgx.ForEachRow(rows, []any{&id, &at}, func() error {
		result[id] = at.UTC()
		return nil
	})
	return result, err
}

// Resumable lists the items with a resume point, most recently played
// first; those never started come last.
func (s *Store) Resumable(ctx context.Context, user accounts.ID) ([]Entry, error) {
	return s.entries(ctx, resumable, user)
}

// ResumeIDs lists only the IDs in Resumable order. A separate Continue
// Watching row reads the playback details of just the items it returns.
// Only episodes name a series. Older rows without one still need their
// kind checked when described.
func (s *Store) ResumeIDs(ctx context.Context, user accounts.ID, includeEpisodes bool) ([]accounts.ID, error) {
	query := resumeIDs
	if !includeEpisodes {
		query = resumeSingles
	}
	rows, err := s.db.Query(ctx, query, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[accounts.ID])
}

// Favorites lists the user's favorite items.
func (s *Store) Favorites(ctx context.Context, user accounts.ID) ([]Entry, error) {
	return s.entries(ctx, "SELECT "+columns+" FROM user_data WHERE user_id = $1 AND favorite ORDER BY item_id", user)
}

// Liked lists the items the user likes.
func (s *Store) Liked(ctx context.Context, user accounts.ID) ([]Entry, error) {
	return s.entries(ctx, "SELECT "+columns+" FROM user_data WHERE user_id = $1 AND rating >= $2 ORDER BY item_id", user, likedFrom)
}

// Rated lists the items the user rated, the best rated first.
func (s *Store) Rated(ctx context.Context, user accounts.ID) ([]Entry, error) {
	return s.entries(ctx, "SELECT "+columns+" FROM user_data WHERE user_id = $1 AND rating IS NOT NULL ORDER BY rating DESC, item_id", user)
}

// Played lists the items the user played, most recently played first.
func (s *Store) Played(ctx context.Context, user accounts.ID) ([]Entry, error) {
	return s.entries(ctx, "SELECT "+columns+` FROM user_data WHERE user_id = $1 AND played
		ORDER BY last_played_at DESC NULLS LAST, item_id`, user)
}

// Touched lists the data of every item the user played, started, rated
// or marked as a favorite, most recently played first: what taste
// profiles are built from (see package taste).
func (s *Store) Touched(ctx context.Context, user accounts.ID) ([]Entry, error) {
	return s.entries(ctx, "SELECT "+columns+` FROM user_data
		WHERE user_id = $1 AND (played OR favorite OR rating IS NOT NULL OR last_played_at IS NOT NULL OR position_ticks > 0)
		ORDER BY last_played_at DESC NULLS LAST, item_id`, user)
}

// Episodes lists the data of the episodes the user played, started or
// has a resume point in, of every series, most recently played first. An
// episode started and stopped before the resume threshold is only dated.
func (s *Store) Episodes(ctx context.Context, user accounts.ID) ([]Entry, error) {
	return s.entries(ctx, "SELECT "+columns+` FROM user_data
		WHERE user_id = $1 AND series_id IS NOT NULL AND (played OR position_ticks > 0 OR last_played_at IS NOT NULL)
		ORDER BY last_played_at DESC NULLS LAST, item_id`, user)
}

// Watched is a series whose episodes a user played or started, with the
// latest date they did.
type Watched struct {
	Series accounts.ID
	Latest time.Time
}

// WatchedSeries lists the series one of whose episodes has a date, the
// user having played or started it, the latest first: in the order their
// first episode with a date comes in Episodes, its date the series'
// latest. Only the series are read, not their episodes, in the order of
// the index user_data_series_latest: no episode has a null date here, so
// NULLS LAST changes nothing but lets the index give the order.
func (s *Store) WatchedSeries(ctx context.Context, user accounts.ID) ([]Watched, error) {
	rows, err := s.db.Query(ctx, watchedSeries, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Watched, error) {
		var w Watched
		err := row.Scan(&w.Series, &w.Latest)
		w.Latest = w.Latest.UTC()
		return w, err
	})
}

// SeriesEpisodes is Episodes for the episodes of series only.
func (s *Store) SeriesEpisodes(ctx context.Context, user accounts.ID, series []accounts.ID) ([]Entry, error) {
	if len(series) == 0 {
		return nil, nil
	}
	return s.entries(ctx, seriesEpisodes, user, series)
}

// Change applies change to the data of each item, in one transaction, and
// returns the data of the items afterwards, in order. An item listed twice
// is changed once.
func (s *Store) Change(ctx context.Context, user accounts.ID, items []Item, change func(*Data)) ([]Data, error) {
	return s.ChangeEach(ctx, user, items, func(_ Item, d *Data) { change(d) })
}

// ChangeEach is Change with change told which item it changes.
func (s *Store) ChangeEach(ctx context.Context, user accounts.ID, items []Item, change func(Item, *Data)) ([]Data, error) {
	if len(items) == 0 {
		return nil, nil
	}
	index := make(map[accounts.ID]int, len(items))
	unique := make([]Item, 0, len(items))
	for _, item := range items {
		if _, found := index[item.ID]; !found {
			index[item.ID] = len(unique)
			unique = append(unique, item)
		}
	}
	items = unique
	var result []Data
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		before := make([]storedEntry, len(items))
		if err := lockEntries(ctx, tx, user, items, index, before); err != nil {
			return err
		}
		result = make([]Data, len(items))
		var changed []int
		for i, item := range items {
			result[i] = before[i].data()
			change(item, &result[i])
			if !before[i].same(result[i]) {
				changed = append(changed, i)
			}
		}
		if len(changed) == 0 {
			return nil
		}
		if err := writeChanges(ctx, tx, user, items, result, changed); err != nil {
			return err
		}
		return markNextUp(ctx, tx, user, items, before, result)
	})
	return result, err
}

// lockEntries fills before in the caller's order, creating missing rows
// and keeping any new series, season or song information.
func lockEntries(ctx context.Context, tx pgx.Tx, user accounts.ID, items []Item, index map[accounts.ID]int, before []storedEntry) error {
	// Most progress reports need one existing row. Lock it directly when
	// there is no metadata to add, skipping the upsert and its round trip.
	if len(items) == 1 {
		item := items[0]
		rows, err := tx.Query(ctx, "SELECT "+columns+` FROM user_data WHERE user_id = $1 AND item_id = $2
			AND ($3::uuid IS NULL OR series_id = $3) AND ($4::uuid IS NULL OR season_id = $4) AND (NOT $5::bool OR song)
			FOR UPDATE`, user, item.ID, optionalID(item.Series), optionalID(item.Season), item.Song)
		if err != nil {
			return err
		}
		found := false
		err = readEntries(rows, func(e storedEntry) { before[0], found = e, true })
		if err != nil || found {
			return err
		}
	}

	ids := make([]accounts.ID, len(items))
	series := make([]pgtype.UUID, len(items))
	seasons := make([]pgtype.UUID, len(items))
	songs := make([]bool, len(items))
	for i, item := range items {
		ids[i], series[i], seasons[i], songs[i] = item.ID, optionalID(item.Series), optionalID(item.Season), item.Song
	}
	// The upsert locks even unchanged rows. Take those locks in ID
	// order so overlapping histories sent in opposite orders cannot
	// deadlock. The callback and results keep the caller's order.
	batch := &pgx.Batch{}
	batch.Queue(`INSERT INTO user_data (user_id, item_id, series_id, season_id, song)
			SELECT $1, * FROM unnest($2::uuid[], $3::uuid[], $4::uuid[], $5::bool[]) AS batch(item_id, series_id, season_id, song)
			ORDER BY batch.item_id
			ON CONFLICT (user_id, item_id) DO UPDATE
			SET series_id = coalesce(excluded.series_id, user_data.series_id), season_id = coalesce(excluded.season_id, user_data.season_id),
				song = user_data.song OR excluded.song
			WHERE excluded.series_id IS NOT NULL AND excluded.series_id IS DISTINCT FROM user_data.series_id
				OR excluded.season_id IS NOT NULL AND excluded.season_id IS DISTINCT FROM user_data.season_id
				OR excluded.song AND NOT user_data.song`,
		user, ids, series, seasons, songs)
	batch.Queue("SELECT "+columns+" FROM user_data WHERE user_id = $1 AND item_id = ANY($2) FOR UPDATE", user, ids).
		Query(func(rows pgx.Rows) error {
			return readEntries(rows, func(e storedEntry) { before[index[e.item]] = e })
		})
	return tx.SendBatch(ctx, batch).Close()
}

// same avoids sending unchanged history back to PostgreSQL. Values
// changed by rounding or clamping are still checked by the UPDATE.
func (e storedEntry) same(d Data) bool {
	return e.played == d.Played && e.favorite == d.Favorite && e.count == d.PlayCount &&
		time.Duration(e.position)*tick == d.Position && time.Duration(e.runtime)*tick == d.Runtime &&
		e.rating.Valid == (d.Rating != nil) && (d.Rating == nil || e.rating.Float64 == *d.Rating) &&
		e.lastPlayed.Valid == (d.LastPlayed != nil) && (d.LastPlayed == nil || e.lastPlayed.Time.Equal(*d.LastPlayed)) &&
		e.resumeRemoved.Valid == (d.ResumeRemoved != nil) && (d.ResumeRemoved == nil || e.resumeRemoved.Time.Equal(*d.ResumeRemoved))
}

// changeValues converts both progress reports and history imports to
// the units and bounds of user_data before sending them to PostgreSQL.
func changeValues(d Data) storedEntry {
	e := storedEntry{played: d.Played, count: max(d.PlayCount, 0), favorite: d.Favorite,
		position: int64(max(d.Position, 0) / tick), runtime: int64(max(d.Runtime, 0) / tick)}
	if d.Rating != nil {
		e.rating = pgtype.Float8{Float64: min(max(*d.Rating, 0), 10), Valid: true}
	}
	if d.LastPlayed != nil {
		e.lastPlayed = pgtype.Timestamptz{Time: *d.LastPlayed, Valid: true}
	}
	if d.ResumeRemoved != nil {
		e.resumeRemoved = pgtype.Timestamptz{Time: *d.ResumeRemoved, Valid: true}
	}
	return e
}

func writeChanges(ctx context.Context, tx pgx.Tx, user accounts.ID, items []Item, result []Data, changed []int) error {
	const update = `UPDATE user_data SET played = c.played, play_count = c.play_count, position_ticks = c.position_ticks,
				runtime_ticks = c.runtime_ticks, favorite = c.favorite, rating = c.rating, last_played_at = c.last_played_at,
				resume_removed_at = c.resume_removed_at FROM `
	const match = ` AS c (item_id, played, play_count, position_ticks, runtime_ticks, favorite, rating, last_played_at, resume_removed_at)
			WHERE user_data.user_id = $1 AND user_data.item_id = c.item_id
				AND (user_data.played, user_data.play_count, user_data.position_ticks, user_data.runtime_ticks, user_data.favorite,
					user_data.rating, user_data.last_played_at, user_data.resume_removed_at)
				IS DISTINCT FROM (c.played, c.play_count, c.position_ticks, c.runtime_ticks, c.favorite,
					c.rating, c.last_played_at, c.resume_removed_at)`
	// Progress reports normally change just one row. Give the planner its
	// primary key directly, without allocating or unnesting nine arrays.
	if len(changed) == 1 {
		j := changed[0]
		e := changeValues(result[j])
		_, err := tx.Exec(ctx, update+`(VALUES ($2::uuid, $3::bool, $4::int, $5::bigint, $6::bigint, $7::bool, $8::float8, $9::timestamptz, $10::timestamptz))`+match,
			user, items[j].ID, e.played, int32(e.count), e.position, e.runtime, e.favorite, e.rating, e.lastPlayed, e.resumeRemoved)
		return err
	}
	ids := make([]accounts.ID, len(changed))
	played := make([]bool, len(changed))
	counts := make([]int32, len(changed))
	positions := make([]int64, len(changed))
	runtimes := make([]int64, len(changed))
	favorites := make([]bool, len(changed))
	ratings := make([]pgtype.Float8, len(changed))
	lastPlayed := make([]pgtype.Timestamptz, len(changed))
	resumeRemoved := make([]pgtype.Timestamptz, len(changed))
	for i, j := range changed {
		ids[i] = items[j].ID
		e := changeValues(result[j])
		played[i], counts[i], favorites[i] = e.played, int32(e.count), e.favorite
		positions[i], runtimes[i] = e.position, e.runtime
		ratings[i], lastPlayed[i], resumeRemoved[i] = e.rating, e.lastPlayed, e.resumeRemoved
	}
	_, err := tx.Exec(ctx, update+`unnest($2::uuid[], $3::bool[], $4::int[], $5::bigint[], $6::bigint[], $7::bool[], $8::float8[], $9::timestamptz[], $10::timestamptz[])`+match,
		user, ids, played, counts, positions, runtimes, favorites, ratings, lastPlayed, resumeRemoved)
	return err
}

// markNextUp marks stale, in tx, the Next Up rows of the series whose
// episodes' played marks or dates a change of items changed, and of the
// items whose favorite mark it changed that name no series, made for
// those without one: they are worked out again (see package library,
// nextup.go). before and after hold the data in the order of items.
// A resume point, which changes at each progress report, counts
// for nothing: Next Up reads those as it answers. Nor does a play date
// moved forward within the hour, the played mark unchanged, as the
// reports of a play past its resume threshold move it: the row's date
// alone moves, without working the row out again, so that Next Up still
// places the series by its latest play, and brings it back after a
// removal (see jellyfin's removalLifted).
func markNextUp(ctx context.Context, tx pgx.Tx, user accounts.ID, items []Item, before []storedEntry, after []Data) error {
	latest := map[accounts.ID]*time.Time{}
	marked := map[accounts.ID]bool{}
	for i, item := range items {
		was, now := before[i], after[i]
		series := item.Series
		if series == (accounts.ID{}) {
			series = was.series
		}
		var lastPlayed *time.Time
		if was.lastPlayed.Valid {
			lastPlayed = &was.lastPlayed.Time
		}
		moved := !sameTime(lastPlayed, now.LastPlayed)
		played := was.played != now.Played || moved && !movedOn(lastPlayed, now.LastPlayed)
		if series == (accounts.ID{}) {
			series, played, moved = item.ID, was.favorite != now.Favorite, false
		}
		if !played && !moved {
			continue
		}
		at, seen := latest[series]
		if !seen || now.LastPlayed != nil && (at == nil || now.LastPlayed.After(*at)) {
			latest[series] = now.LastPlayed
		}
		marked[series] = marked[series] || played
	}
	if len(latest) == 0 {
		return nil
	}
	// In one order, so that changes of the same series wait for each
	// other rather than lock each other.
	series := slices.SortedFunc(maps.Keys(latest), func(a, b accounts.ID) int { return bytes.Compare(a[:], b[:]) })
	watched := make([]pgtype.Timestamptz, len(series))
	marks := make([]int64, len(series))
	for i, id := range series {
		if at := latest[id]; at != nil {
			watched[i] = pgtype.Timestamptz{Time: *at, Valid: true}
		}
		if marked[id] {
			marks[i] = 1
		}
	}
	// changes carries the marks of the rows made or changed.
	_, err := tx.Exec(ctx, `INSERT INTO next_up_series (user_id, series_id, watched_at, changes)
		SELECT $1, * FROM unnest($2::uuid[], $3::timestamptz[], $4::bigint[])
		ON CONFLICT (user_id, series_id) DO UPDATE SET stale = next_up_series.stale OR excluded.changes > 0,
			changes = next_up_series.changes + excluded.changes,
			check_at = CASE WHEN excluded.changes > 0 THEN NULL ELSE next_up_series.check_at END,
			watched_at = greatest(next_up_series.watched_at, excluded.watched_at)`, user, series, watched, marks)
	return err
}

// sameTime reports whether a and b are the same instant, or both nil.
func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// movedOn reports whether the play date b moved a forward within the
// hour, as the progress reports of a play do.
func movedOn(a, b *time.Time) bool {
	return a != nil && b != nil && b.After(*a) && b.Sub(*a) < time.Hour
}

func optionalID(id accounts.ID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: id != accounts.ID{}}
}

// Move names items whose data follows other items: what users did with
// From goes to To (see Store.Follow).
type Move struct {
	From []accounts.ID
	To   []Item
}

// Follow gives what each user did with the items each move comes from to
// the items it goes to, under thresholds (see Data.Follow). A resume point
// moves: the item it comes from loses it once an item it goes to records
// as recent a play.
func (s *Store) Follow(ctx context.Context, moves []Move, thresholds Thresholds) error {
	from := movedFrom(moves)
	if len(from) == 0 {
		return nil
	}
	rows, err := s.db.Query(ctx, "SELECT DISTINCT user_id FROM user_data WHERE item_id = ANY($1)", from)
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[accounts.ID])
	if err != nil {
		return err
	}
	return s.follow(ctx, users, moves, thresholds)
}

// FollowOf is Follow for what user did alone: the moves of a user's own
// library, which leave every other user's data where it is.
func (s *Store) FollowOf(ctx context.Context, user accounts.ID, moves []Move, thresholds Thresholds) error {
	return s.follow(ctx, []accounts.ID{user}, moves, thresholds)
}

// movedFrom are the items the moves come from.
func movedFrom(moves []Move) []accounts.ID {
	var from []accounts.ID
	for _, move := range moves {
		from = append(from, move.From...)
	}
	return from
}

// follow is Follow for the data of users.
func (s *Store) follow(ctx context.Context, users []accounts.ID, moves []Move, thresholds Thresholds) error {
	from := movedFrom(moves)
	for _, user := range users {
		kept, err := s.Get(ctx, user, from)
		if err != nil {
			return err
		}
		gains := map[accounts.ID][]Data{}
		var items []Item
		// The items whose resume point is given, in order, with the items
		// it goes to.
		var resumed []accounts.ID
		resumes := map[accounts.ID][]accounts.ID{}
		for _, move := range moves {
			for _, id := range move.From {
				data, ok := kept[id]
				if !ok || !data.follows() {
					continue
				}
				for _, to := range move.To {
					if to.ID == id {
						continue
					}
					if gains[to.ID] == nil {
						items = append(items, to)
					}
					gains[to.ID] = append(gains[to.ID], data)
					if data.givesResume() {
						if resumes[id] == nil {
							resumed = append(resumed, id)
						}
						resumes[id] = append(resumes[id], to.ID)
					}
				}
			}
		}
		changed, err := s.ChangeEach(ctx, user, items, func(item Item, d *Data) {
			for _, gain := range gains[item.ID] {
				d.Follow(gain, thresholds)
			}
		})
		if err != nil {
			return err
		}
		after := make(map[accounts.ID]Data, len(items))
		for i, item := range items {
			after[item.ID] = changed[i]
		}
		// The moves come from folders whose files changed kind: a resume
		// point was recorded through the file, which its former title no
		// longer plays, so it moves with the file, and Continue Watching
		// lists the file once. The former title loses it once one of its
		// new titles records the file as recently: by that resume point or
		// a newer one, or by a later played mark. A new title played before
		// it, which an import's rules give no resume point, leaves it where
		// it is rather than lost. Played marks, favorites and ratings are
		// only given.
		var losing []Item
		for _, id := range resumed {
			at := *kept[id].LastPlayed
			if slices.ContainsFunc(resumes[id], func(to accounts.ID) bool {
				d := after[to]
				return d.LastPlayed != nil && !d.LastPlayed.Before(at)
			}) {
				losing = append(losing, Item{ID: id})
			}
		}
		if _, err := s.ChangeEach(ctx, user, losing, func(item Item, d *Data) {
			// Unless it was played since it was read.
			if d.LastPlayed != nil && d.LastPlayed.Equal(*kept[item.ID].LastPlayed) {
				d.Position = 0
			}
		}); err != nil {
			return err
		}
	}
	return nil
}
