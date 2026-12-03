package plays

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/sync/errgroup"

	"github.com/moodiness/polyfin/internal/accounts"
)

// The music history keeps each listen (see Listen) in music_listens, and
// sums them as they are kept, in music_listen_hours by user and hour, and
// in music_listen_months by user, month, and song, album or artist. A
// period is read from the sums of the hours or months it holds whole, and
// from the listens of its edges only, less than an hour or a month each:
// no figure reads every listen of a long period.

// The kinds of music_listen_months.
const (
	rankSong   = "song"
	rankAlbum  = "album"
	rankArtist = "artist"
)

// RecordListen keeps a listen, when the settings keep a history, with its
// sums. A failure is logged, never returned: the history is a record, not
// part of the playback.
func (h *History) RecordListen(ctx context.Context, l Listen) {
	if !h.settings().PlaybackHistory {
		return
	}
	ctx = context.WithoutCancel(ctx)
	var album pgtype.UUID
	if l.AlbumID != (accounts.ID{}) {
		album = pgtype.UUID{Bytes: l.AlbumID, Valid: true}
	}
	ids, names := make([]accounts.ID, 0, len(l.Artists)), make([]string, 0, len(l.Artists))
	for _, a := range l.Artists {
		// An artist named twice counts once.
		if a.ID != (accounts.ID{}) && slices.Contains(ids, a.ID) || strings.TrimSpace(a.Name) == "" {
			continue
		}
		ids, names = append(ids, a.ID), append(names, clip(strings.TrimSpace(a.Name)))
	}
	started, ended := l.Started.UTC(), l.Ended.UTC()
	if ended.Before(started) {
		ended = started
	}
	played := int(max(l.Played, 0) / time.Second)
	// The sums of the month and of all the history: the song, its album
	// and each of its artists known by their item.
	ranks := []ranked{{rankSong, l.Song, clip(l.Name), clip(strings.Join(names, ", "))}}
	if album.Valid {
		first := ""
		if len(names) > 0 {
			first = names[0]
		}
		ranks = append(ranks, ranked{rankAlbum, l.AlbumID, clip(l.Album), first})
	}
	for i, id := range ids {
		if id != (accounts.ID{}) {
			ranks = append(ranks, ranked{rankArtist, id, names[i], ""})
		}
	}
	// Rows are written in the order of their keys, the totals first, as
	// sweepListens locks them: writers running at once, and the sweep,
	// never deadlock.
	slices.SortFunc(ranks, func(a, b ranked) int { return cmp.Or(strings.Compare(a.kind, b.kind), bytes.Compare(a.id[:], b.id[:])) })
	kinds, rankIDs, rankNames, details := make([]string, len(ranks)), make([]accounts.ID, len(ranks)), make([]string, len(ranks)), make([]string, len(ranks))
	for i, r := range ranks {
		kinds[i], rankIDs[i], rankNames[i], details[i] = r.kind, r.id, r.name, r.detail
	}
	err := retried(func() error {
		return pgx.BeginFunc(ctx, h.db, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `INSERT INTO music_listen_totals AS s (user_id, kind, id, name, detail, listens, played_seconds, last_at)
				SELECT $1, r.kind, r.id, r.name, r.detail, 1, $2, $3
				FROM unnest($4::text[], $5::uuid[], $6::text[], $7::text[]) AS r (kind, id, name, detail)
				ON CONFLICT (user_id, kind, id) DO UPDATE SET listens = s.listens + 1,
					played_seconds = s.played_seconds + excluded.played_seconds,
					name = CASE WHEN excluded.last_at >= s.last_at THEN excluded.name ELSE s.name END,
					detail = CASE WHEN excluded.last_at >= s.last_at THEN excluded.detail ELSE s.detail END,
					last_at = greatest(s.last_at, excluded.last_at)`,
				l.User, played, started, kinds, rankIDs, rankNames, details); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO music_listen_months AS s (user_id, month, kind, id, name, detail, listens, played_seconds, last_at)
				SELECT $1, $2::date, r.kind, r.id, r.name, r.detail, 1, $3, $4
				FROM unnest($5::text[], $6::uuid[], $7::text[], $8::text[]) AS r (kind, id, name, detail)
				ON CONFLICT (user_id, month, kind, id) DO UPDATE SET listens = s.listens + 1,
					played_seconds = s.played_seconds + excluded.played_seconds,
					name = CASE WHEN excluded.last_at >= s.last_at THEN excluded.name ELSE s.name END,
					detail = CASE WHEN excluded.last_at >= s.last_at THEN excluded.detail ELSE s.detail END,
					last_at = greatest(s.last_at, excluded.last_at)`,
				l.User, monthOf(started), played, started, kinds, rankIDs, rankNames, details); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO music_listen_hours AS s (user_id, hour, listens, played_seconds) VALUES ($1, $2, 1, $3)
				ON CONFLICT (user_id, hour) DO UPDATE SET listens = s.listens + 1, played_seconds = s.played_seconds + excluded.played_seconds`,
				l.User, started.Truncate(time.Hour), played); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO music_listens (user_id, song_id, name, album_id, album, artist_ids, artists, app, device,
					started_at, ended_at, played_seconds)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
				l.User, l.Song, clip(l.Name), album, clip(l.Album), ids, names, clip(l.App), clip(l.Device), started, ended, played)
			return err
		})
	})
	if err != nil {
		h.logger.Warn("A listen could not be kept in the history", "error", err)
	}
}

// ranked is a song, an album or an artist a listen adds to, by its kind
// and item, with its name and detail (see music_listen_months).
type ranked struct {
	kind         string
	id           accounts.ID
	name, detail string
}

// retried runs a transaction, and again, up to 3 times in all, while it
// fails on a deadlock or a serialization failure, which another attempt
// may not meet.
func retried(run func() error) error {
	for attempt := 1; ; attempt++ {
		err := run()
		pgErr, ok := errors.AsType[*pgconn.PgError](err)
		if !ok || pgErr.Code != "40001" && pgErr.Code != "40P01" || attempt == 3 {
			return err
		}
	}
}

// monthOf is the first instant of the month of t, in UTC.
func monthOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func nextMonth(t time.Time) time.Time { return t.AddDate(0, 1, 0) }

func hourOf(t time.Time) time.Time { return t.UTC().Truncate(time.Hour) }

func nextHour(t time.Time) time.Time { return t.Add(time.Hour) }

// sweepListens deletes the listens that started before oldest, takes them
// away from the totals and from the sums of the hour and the month oldest
// falls in, and deletes the sums of the hours and months before those.
// Taking away, rather than summing again, leaves the listens kept at
// once, of the same hour or month, counted.
func (h *History) sweepListens(ctx context.Context, oldest time.Time) error {
	all := rawRanked(rankSong) + " UNION ALL " + rawRanked(rankAlbum) + " UNION ALL " + rawRanked(rankArtist)
	// The listens gone since from, as each sum counts them.
	gone := func(from string) string {
		return `SELECT user_id, kind, id, count(*) AS listens, sum(played_seconds) AS played FROM (` + all + `) r
			WHERE started_at >= ` + from + ` AND started_at < $1 GROUP BY user_id, kind, id`
	}
	return retried(func() error {
		return pgx.BeginFunc(ctx, h.db, func(tx pgx.Tx) error {
			// The totals rows that change are locked in the order of their
			// keys first, as RecordListen writes them; the sums of the
			// month changed below are those of the same songs, albums and
			// artists.
			if _, err := tx.Exec(ctx, `SELECT 1 FROM music_listen_totals s
				JOIN (SELECT DISTINCT user_id, kind, id FROM (`+all+`) r WHERE started_at < $1) g USING (user_id, kind, id)
				ORDER BY s.user_id, s.kind, s.id FOR UPDATE OF s`, oldest); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `WITH gone AS (`+gone("'-infinity'")+`)
				UPDATE music_listen_totals s SET listens = greatest(s.listens - g.listens, 0), played_seconds = greatest(s.played_seconds - g.played, 0)
				FROM gone g WHERE s.user_id = g.user_id AND s.kind = g.kind AND s.id = g.id`, oldest); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "DELETE FROM music_listen_totals WHERE listens = 0"); err != nil {
				return err
			}
			// The month of oldest, a date in UTC, as RecordListen names it.
			if _, err := tx.Exec(ctx, `WITH gone AS (`+gone("$2")+`),
				emptied AS (
					DELETE FROM music_listen_months s USING gone g WHERE s.user_id = g.user_id AND s.month = ($2::timestamptz AT TIME ZONE 'UTC')::date
						AND s.kind = g.kind AND s.id = g.id AND s.listens <= g.listens
				)
				UPDATE music_listen_months s SET listens = s.listens - g.listens, played_seconds = greatest(s.played_seconds - g.played, 0)
				FROM gone g WHERE s.user_id = g.user_id AND s.month = ($2::timestamptz AT TIME ZONE 'UTC')::date AND s.kind = g.kind AND s.id = g.id
					AND s.listens > g.listens`, oldest, monthOf(oldest)); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "DELETE FROM music_listen_months WHERE month < ($1::timestamptz AT TIME ZONE 'UTC')::date", monthOf(oldest)); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `WITH gone AS (
					SELECT user_id, count(*) AS listens, sum(played_seconds) AS played FROM music_listens
					WHERE started_at >= $2 AND started_at < $1 GROUP BY user_id
				), emptied AS (
					DELETE FROM music_listen_hours s USING gone g WHERE s.user_id = g.user_id AND s.hour = $2 AND s.listens <= g.listens
				)
				UPDATE music_listen_hours s SET listens = s.listens - g.listens, played_seconds = greatest(s.played_seconds - g.played, 0)
				FROM gone g WHERE s.user_id = g.user_id AND s.hour = $2 AND s.listens > g.listens`, oldest, hourOf(oldest)); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "DELETE FROM music_listen_hours WHERE hour < $1", hourOf(oldest)); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "DELETE FROM music_listens WHERE started_at < $1", oldest)
			return err
		})
	})
}

// rawRanked selects, from music_listens l, the listens of a kind of
// music_listen_months as it sums them: user_id, kind, id, name, detail,
// listens, played_seconds and started_at, for a WHERE on l.
func rawRanked(kind string) string {
	switch kind {
	case rankAlbum:
		return `SELECT l.user_id, 'album' AS kind, l.album_id AS id, l.album AS name, coalesce(l.artists[1], '') AS detail, 1 AS listens,
			l.played_seconds::bigint AS played_seconds, l.started_at FROM music_listens l WHERE l.album_id IS NOT NULL`
	case rankArtist:
		return `SELECT l.user_id, 'artist' AS kind, a.id, a.name, '' AS detail, 1 AS listens, l.played_seconds::bigint AS played_seconds, l.started_at
			FROM music_listens l CROSS JOIN LATERAL unnest(l.artist_ids, l.artists) AS a (id, name)
			WHERE a.id <> '00000000-0000-0000-0000-000000000000'`
	}
	return `SELECT l.user_id, 'song' AS kind, l.song_id AS id, l.name, array_to_string(l.artists, ', ') AS detail, 1 AS listens,
		l.played_seconds::bigint AS played_seconds, l.started_at
		FROM music_listens l WHERE true`
}

// span is a part of a period, from From until before To, each unbounded
// when zero.
type span struct{ from, to time.Time }

// split splits the period of f into the whole units it holds, which floor
// starts and next ends, read from their sums, and its edges, read from the
// listens. ok is false when it holds no whole unit: edges are then the
// whole period.
func (f Filter) split(floor, next func(time.Time) time.Time) (whole span, edges []span, ok bool) {
	if !f.Since.IsZero() {
		if whole.from = floor(f.Since); whole.from.Before(f.Since) {
			whole.from = next(whole.from)
		}
	}
	if !f.Until.IsZero() {
		whole.to = floor(f.Until)
	}
	if !whole.from.IsZero() && !whole.to.IsZero() && !whole.from.Before(whole.to) {
		return span{}, []span{{f.Since, f.Until}}, false
	}
	if !f.Since.IsZero() && f.Since.Before(whole.from) {
		edges = append(edges, span{f.Since, whole.from})
	}
	if !f.Until.IsZero() && whole.to.Before(f.Until) {
		edges = append(edges, span{whole.to, f.Until})
	}
	return whole, edges, true
}

// query builds a statement and its arguments.
type query struct {
	args []any
}

// arg adds an argument and names it.
func (q *query) arg(value any) string {
	q.args = append(q.args, value)
	return "$" + strconv.Itoa(len(q.args))
}

// user is the condition on column that selects the user of f, true for
// everyone.
func (q *query) user(f Filter, column string) string {
	if f.User == nil {
		return "true"
	}
	return column + " = " + q.arg(*f.User)
}

// within is the condition on column that keeps it in s; cast is the type
// of the column.
func (q *query) within(column, cast string, s span) string {
	conditions := []string{"true"}
	if !s.from.IsZero() {
		conditions = append(conditions, column+" >= "+q.arg(s.from)+"::"+cast)
	}
	if !s.to.IsZero() {
		conditions = append(conditions, column+" < "+q.arg(s.to)+"::"+cast)
	}
	return strings.Join(conditions, " AND ")
}

// edges is the condition on column that keeps it in one of edges.
func (q *query) edges(column string, edges []span) string {
	conditions := make([]string, len(edges))
	for i, e := range edges {
		conditions[i] = "(" + q.within(column, "timestamptz", e) + ")"
	}
	return "(" + strings.Join(conditions, " OR ") + ")"
}

// hourParts selects the listens f selects as user_id, at, listens and
// played_seconds: those of the whole hours of the period from their sums,
// at the start of their hour, the others one by one.
func (q *query) hourParts(f Filter) string {
	whole, edges, ok := f.split(hourOf, nextHour)
	var parts []string
	if ok {
		parts = append(parts, "SELECT s.user_id, s.hour AS at, s.listens, s.played_seconds FROM music_listen_hours s WHERE "+
			q.user(f, "s.user_id")+" AND "+q.within("s.hour", "timestamptz", whole))
	}
	if len(edges) > 0 {
		parts = append(parts, "SELECT l.user_id, l.started_at AS at, 1 AS listens, l.played_seconds::bigint AS played_seconds FROM music_listens l WHERE "+
			q.user(f, "l.user_id")+" AND "+q.edges("l.started_at", edges))
	}
	return strings.Join(parts, " UNION ALL ")
}

// fromTotals reports whether the ranks of the period of f are read from
// the totals of all the history less the listens before the period: for
// all the history, and for a period until now that is longer than half
// the days the history keeps, as more months fall in it than before it.
func (h *History) fromTotals(f Filter) bool {
	if !f.Until.IsZero() {
		return false
	}
	kept := time.Duration(h.settings().PlaybackHistoryDays) * 24 * time.Hour
	return f.Since.IsZero() || h.now().Sub(f.Since) > kept/2
}

// totalParts selects the listens of kind f selects, a period until now,
// as rankParts does, from the totals of all the history, and the listens
// before the period with sign -1.
func (q *query) totalParts(f Filter, kind string) string {
	parts := "SELECT s.user_id, s.id, s.name, s.detail, s.listens, s.played_seconds, s.last_at, 1 AS sign FROM music_listen_totals s WHERE s.kind = " +
		q.arg(kind) + " AND " + q.user(f, "s.user_id")
	if f.Since.IsZero() {
		return parts
	}
	return parts + " UNION ALL SELECT b.user_id, b.id, b.name, b.detail, b.listens, b.played_seconds, b.last_at, -1 FROM (" +
		q.rankParts(Filter{User: f.User, Until: f.Since}, kind) + ") b"
}

// rankParts selects the listens of kind f selects as user_id, id, name,
// detail, listens, played_seconds, last_at and sign, 1: those of the whole
// months of the period from their sums, the others one by one.
func (q *query) rankParts(f Filter, kind string) string {
	whole, edges, ok := f.split(monthOf, nextMonth)
	var parts []string
	if ok {
		parts = append(parts, "SELECT s.user_id, s.id, s.name, s.detail, s.listens, s.played_seconds, s.last_at, 1 AS sign FROM music_listen_months s WHERE s.kind = "+
			q.arg(kind)+" AND "+q.user(f, "s.user_id")+" AND "+q.within("s.month", "date", whole))
	}
	if len(edges) > 0 {
		parts = append(parts, "SELECT r.user_id, r.id, r.name, r.detail, r.listens, r.played_seconds, r.started_at AS last_at, 1 AS sign FROM ("+rawRanked(kind)+
			" AND "+q.user(f, "l.user_id")+" AND "+q.edges("l.started_at", edges)+") r")
	}
	return strings.Join(parts, " UNION ALL ")
}

// MusicStatistics sum the listens a filter selects. Times are played
// times, pauses and skips left out.
type MusicStatistics struct {
	Listens int
	Played  time.Duration
	// Users are the users who listened, the one who listened longest
	// first; their Plays are their listens.
	Users []UserFigures
	// Buckets are the days, or months, with listens, in order, by the time
	// zone of the query: when they started.
	Buckets []Bucket
	// Songs, Albums and Artists rank the most listened to.
	Songs, Albums, Artists []RankedMusic
	// Hours sum the listens by the hour of the week they started in, by
	// the time zone of the query: Hours[0] is Monday from 0:00 to 1:00.
	Hours [7 * 24]time.Duration
}

// RankedMusic is a song, an album or an artist, by its latest name, with a
// detail (a song's artists, an album's artist), how many times it was
// listened to, by how many users, and how long.
type RankedMusic struct {
	ID      accounts.ID
	Name    string
	Detail  string
	Listens int
	Users   int
	Played  time.Duration
}

// MusicStatistics sums the listens f selects; unit is Day or Month, and
// zone the time zone days, months and hours are counted in, by its IANA
// name. A listen counts at the start of the hour it started in.
func (h *History) MusicStatistics(ctx context.Context, f Filter, unit string, zone *time.Location) (MusicStatistics, error) {
	var st MusicStatistics
	if unit != Month {
		unit = Day
	}
	// The songs, albums and artists are ranked at once, beside the sums
	// below: each reads sums of its own.
	var ranks errgroup.Group
	var songs, albums, artists []RankedMusic
	for _, r := range []struct {
		into *[]RankedMusic
		kind string
	}{{&songs, rankSong}, {&albums, rankAlbum}, {&artists, rankArtist}} {
		ranks.Go(func() (err error) {
			*r.into, err = h.rankMusic(ctx, f, r.kind, topCount)
			return err
		})
	}
	q := &query{}
	parts := q.hourParts(f)
	z := q.arg(zone.String())
	rows, err := h.db.Query(ctx, `WITH p AS (
			SELECT user_id, at AT TIME ZONE `+z+` AS local, listens, played_seconds FROM (`+parts+`) parts
		), g AS (
			SELECT GROUPING(user_id, bucket, slot) AS grouped, user_id, bucket, slot, sum(listens)::bigint AS listens,
				sum(played_seconds)::bigint AS played
			FROM (SELECT user_id, to_char(date_trunc('`+unit+`', local), 'YYYY-MM-DD') AS bucket,
					(extract(isodow FROM local)::int - 1) * 24 + extract(hour FROM local)::int AS slot, listens, played_seconds FROM p) q
			GROUP BY GROUPING SETS ((user_id), (bucket, user_id), (slot))
		)
		SELECT g.grouped, coalesce(g.user_id, '00000000-0000-0000-0000-000000000000'), coalesce(u.name, ''), coalesce(g.bucket, ''),
			coalesce(g.slot, 0), g.listens, g.played
		FROM g LEFT JOIN users u ON u.id = g.user_id
		ORDER BY g.grouped, g.played DESC, u.name, g.bucket`, q.args...)
	if err != nil {
		_ = ranks.Wait()
		return st, err
	}
	var grouped, slot, listens int
	var user accounts.ID
	var name, bucket string
	var played int64
	buckets := map[string]int{}
	if _, err := pgx.ForEachRow(rows, []any{&grouped, &user, &name, &bucket, &slot, &listens, &played}, func() error {
		switch {
		case grouped == 3:
			// (user_id): GROUPING is 3, bucket and slot left out.
			st.Users = append(st.Users, UserFigures{User: user, Name: name, Plays: listens, Played: seconds(played)})
			st.Listens += listens
			st.Played += seconds(played)
		case grouped == 6:
			// (slot): user_id and bucket left out.
			if slot >= 0 && slot < len(st.Hours) {
				st.Hours[slot] += seconds(played)
			}
		case grouped == 1:
			i, ok := buckets[bucket]
			if !ok {
				i = len(st.Buckets)
				buckets[bucket] = i
				st.Buckets = append(st.Buckets, Bucket{Start: bucket, Users: map[accounts.ID]time.Duration{}})
			}
			st.Buckets[i].Played += seconds(played)
			st.Buckets[i].Users[user] += seconds(played)
		}
		return nil
	}); err != nil {
		_ = ranks.Wait()
		return st, err
	}
	slices.SortFunc(st.Buckets, func(a, b Bucket) int { return strings.Compare(a.Start, b.Start) })
	if err := ranks.Wait(); err != nil {
		return st, err
	}
	st.Songs, st.Albums, st.Artists = songs, albums, artists
	return st, nil
}

// rankMusic ranks the songs, albums or artists, as kind tells, of the
// listens f selects: the most listened to first, then the longest, limit
// of them.
func (h *History) rankMusic(ctx context.Context, f Filter, kind string, limit int) ([]RankedMusic, error) {
	q := &query{}
	var parts string
	if h.fromTotals(f) {
		parts = q.totalParts(f, kind)
	} else {
		parts = q.rankParts(f, kind)
	}
	// Each user's listens of each, those before the period taken away,
	// then the most listened: the name of each is its latest.
	rows, err := h.db.Query(ctx, `WITH p AS MATERIALIZED (`+parts+`),
		mine AS (
			SELECT id, user_id, sum(sign * listens)::bigint AS listens, sum(sign * played_seconds)::bigint AS played FROM p
			GROUP BY id, user_id HAVING sum(sign * listens) > 0
		), top AS (
			SELECT id, sum(listens)::bigint AS listens, sum(played)::bigint AS played, count(*) AS users FROM mine
			GROUP BY id ORDER BY listens DESC, played DESC, id LIMIT `+q.arg(limit)+`
		)
		SELECT t.id, (array_agg(p.name ORDER BY p.last_at DESC))[1], (array_agg(p.detail ORDER BY p.last_at DESC))[1], t.listens,
			t.users, t.played
		FROM top t JOIN p ON p.id = t.id AND p.sign > 0 GROUP BY t.id, t.listens, t.users, t.played
		ORDER BY t.listens DESC, t.played DESC, t.id`, q.args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (RankedMusic, error) {
		var r RankedMusic
		var played int64
		err := row.Scan(&r.ID, &r.Name, &r.Detail, &r.Listens, &r.Users, &played)
		r.Played = seconds(played)
		return r, err
	})
}

// MusicSummary is what a weekly summary, or a month or year in review,
// tells of the listens a filter selects: how many, how long, and the
// artists and songs most listened to.
type MusicSummary struct {
	Listens        int
	Played         time.Duration
	Artists, Songs []RankedMusic
}

// MusicSummary sums the listens f selects, and ranks top artists and
// songs.
func (h *History) MusicSummary(ctx context.Context, f Filter, top int) (MusicSummary, error) {
	var sum MusicSummary
	var err error
	if sum.Listens, sum.Played, err = h.listenTotal(ctx, f); err != nil || sum.Listens == 0 {
		return sum, err
	}
	if sum.Artists, err = h.rankMusic(ctx, f, rankArtist, top); err != nil {
		return sum, err
	}
	sum.Songs, err = h.rankMusic(ctx, f, rankSong, top)
	return sum, err
}

// listenTotal counts the listens f selects, and how long they played.
func (h *History) listenTotal(ctx context.Context, f Filter) (int, time.Duration, error) {
	q := &query{}
	var listens int
	var played int64
	err := h.db.QueryRow(ctx, "SELECT coalesce(sum(listens), 0)::bigint, coalesce(sum(played_seconds), 0)::bigint FROM ("+q.hourParts(f)+") p", q.args...).
		Scan(&listens, &played)
	return listens, seconds(played), err
}

// ListenEntry is a listen kept in the history, with its user's name.
type ListenEntry struct {
	ID       int64
	User     accounts.ID
	UserName string
	Listen
}

// Listens lists the listens f selects, the latest started first: limit of
// them from offset, and how many f selects in all.
func (h *History) Listens(ctx context.Context, f Filter, offset, limit int) ([]ListenEntry, int, error) {
	total, _, err := h.listenTotal(ctx, f)
	if err != nil || total == 0 {
		return []ListenEntry{}, total, err
	}
	rows, err := h.db.Query(ctx, `SELECT l.id, l.user_id, u.name, l.song_id, l.name, coalesce(l.album_id, '00000000-0000-0000-0000-000000000000'),
			l.album, l.artist_ids, l.artists, l.app, l.device, l.started_at, l.ended_at, l.played_seconds
		FROM music_listens l JOIN users u ON u.id = l.user_id
		WHERE ($1::timestamptz IS NULL OR l.started_at >= $1) AND ($2::uuid IS NULL OR l.user_id = $2) AND ($3::timestamptz IS NULL OR l.started_at < $3)
		ORDER BY l.started_at DESC, l.id DESC OFFSET $4 LIMIT $5`, append(f.args(), offset, limit)...)
	if err != nil {
		return nil, 0, err
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ListenEntry, error) {
		var e ListenEntry
		var ids []accounts.ID
		var names []string
		var played int
		err := row.Scan(&e.ID, &e.User, &e.UserName, &e.Song, &e.Name, &e.AlbumID, &e.Album, &ids, &names, &e.App, &e.Device, &e.Started,
			&e.Ended, &played)
		e.Listen.User, e.Played = e.User, time.Duration(played)*time.Second
		for i := range min(len(ids), len(names)) {
			e.Artists = append(e.Artists, Artist{ID: ids[i], Name: names[i]})
		}
		return e, err
	})
	return entries, total, err
}

// The kinds Listened ranks.
const (
	RankedSongs   = rankSong
	RankedAlbums  = rankAlbum
	RankedArtists = rankArtist
)

// Listened lists the songs, albums or artists (kind, RankedSongs and the
// others) user listened to, the most listened first, or the latest
// listened first when recent, over all their history: limit of them from
// offset. The totals are read, never the listens.
func (h *History) Listened(ctx context.Context, user accounts.ID, kind string, recent bool, offset, limit int) ([]accounts.ID, error) {
	order := "listens DESC, last_at DESC, id"
	if recent {
		order = "last_at DESC, id"
	}
	rows, err := h.db.Query(ctx, "SELECT id FROM music_listen_totals WHERE user_id = $1 AND kind = $2 ORDER BY "+order+" OFFSET $3 LIMIT $4",
		user, kind, max(offset, 0), max(limit, 0))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[accounts.ID])
}
