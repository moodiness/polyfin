package localfiles

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// The Subsonic API lists the music folders' albums and songs a window at a
// time (see library.MusicWindow): a window's albums or songs are chosen
// from the index of their order, then described as the folders' pages
// describe them, those of each folder in one query.

// albumKey names an album of a music folder.
type albumKey struct {
	source accounts.ID
	album  string
}

// MusicArtistIndex lists a music folder's album artists, as MusicArtists
// does, each with how many albums they are an album artist of.
func (s *Service) MusicArtistIndex(ctx context.Context, source accounts.ID) ([]library.LocalArtist, error) {
	artists, err := s.MusicArtists(ctx, source)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT n.id, count(DISTINCT t.album_id) FROM local_tracks t CROSS JOIN LATERAL unnest(t.album_artist_ids) AS n(id)
		WHERE t.addon_id = $1 AND t.reason = '' GROUP BY n.id`, source)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	var id string
	var count int
	if _, err := pgx.ForEachRow(rows, []any{&id, &count}, func() error {
		counts[id] = count
		return nil
	}); err != nil {
		return nil, err
	}
	result := make([]library.LocalArtist, len(artists))
	for i, a := range artists {
		result[i] = library.LocalArtist{Artist: a, Albums: counts[a.ID]}
	}
	return result, nil
}

// musicFilter narrows the songs of w's folders, $1, to its genre and its
// years, with its arguments numbered from $4 on: an album is of a genre or
// a year when one of its songs is.
func musicFilter(w library.MusicWindow) (string, []any) {
	filter := "addon_id = ANY($1) AND reason = ''"
	var args []any
	if w.Genre != "" {
		filter += " AND genres @> ARRAY[$4::text]"
		args = append(args, w.Genre)
	}
	return filter, args
}

// yearRange is the years w narrows to, the earlier first; true when it
// narrows to some.
func yearRange(w library.MusicWindow) (int, int, bool) {
	if w.Order != library.KeptByYear && w.FromYear == 0 && w.ToYear == 0 {
		return 0, 0, false
	}
	low, high := min(w.FromYear, w.ToYear), max(w.FromYear, w.ToYear)
	if high == 0 {
		high = 9999
	}
	return low, high, true
}

// MusicAlbumWindow lists the window w asks for of the albums of its music
// folders: by name or by album artist and name, read from their indexes;
// by year, the latest added first or at random, of the albums grouped.
func (s *Service) MusicAlbumWindow(ctx context.Context, w library.MusicWindow) ([]library.LocalAlbum, error) {
	if len(w.Sources) == 0 || w.Count <= 0 {
		return nil, nil
	}
	filter, args := musicFilter(w)
	var query string
	switch w.Order {
	case library.KeptByName:
		query = `SELECT DISTINCT ON (lower(album), album_id, addon_id) addon_id, album_id FROM local_tracks WHERE ` + filter + `
			ORDER BY lower(album), album_id, addon_id LIMIT $2 OFFSET $3`
	case library.KeptByArtist:
		query = `SELECT DISTINCT ON (lower(album_artist), lower(album), album_id, addon_id) addon_id, album_id FROM local_tracks WHERE ` + filter + `
			ORDER BY lower(album_artist), lower(album), album_id, addon_id LIMIT $2 OFFSET $3`
	default:
		order := "random()"
		switch w.Order {
		case library.KeptNewest:
			order = "max(coalesce(added_at, 'epoch')) DESC, lower(min(album)), album_id, addon_id"
		case library.KeptByYear:
			order = "max(year), lower(min(album)), album_id, addon_id"
			if w.FromYear > w.ToYear {
				order = "max(year) DESC, lower(min(album)), album_id, addon_id"
			}
		}
		having := ""
		if low, high, ok := yearRange(w); ok {
			n := len(args) + 4
			having = " HAVING max(year) BETWEEN $" + strconv.Itoa(n) + " AND $" + strconv.Itoa(n+1)
			args = append(args, low, high)
		}
		query = `SELECT addon_id, album_id FROM local_tracks WHERE ` + filter + ` GROUP BY addon_id, album_id` + having + `
			ORDER BY ` + order + ` LIMIT $2 OFFSET $3`
	}
	rows, err := s.db.Query(ctx, query, append([]any{w.Sources, w.Count, max(w.Start, 0)}, args...)...)
	if err != nil {
		return nil, err
	}
	keys, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (albumKey, error) {
		var k albumKey
		return k, row.Scan(&k.source, &k.album)
	})
	if err != nil {
		return nil, err
	}
	bySource := map[accounts.ID][]string{}
	for _, k := range keys {
		bySource[k.source] = append(bySource[k.source], k.album)
	}
	found := make(map[albumKey]library.LocalAlbum, len(keys))
	for source, ids := range bySource {
		albums, err := s.albums(ctx, source, "AND album_id = ANY($2)", "", ids)
		if err != nil {
			return nil, err
		}
		lengths := map[string]time.Duration{}
		rows, err := s.db.Query(ctx, `SELECT album_id, sum(duration) FROM local_tracks WHERE addon_id = $1 AND reason = '' AND album_id = ANY($2)
			GROUP BY album_id`, source, ids)
		if err != nil {
			return nil, err
		}
		var id string
		var seconds float64
		if _, err := pgx.ForEachRow(rows, []any{&id, &seconds}, func() error {
			lengths[id] = time.Duration(seconds * float64(time.Second))
			return nil
		}); err != nil {
			return nil, err
		}
		for _, a := range albums {
			found[albumKey{source, a.ID}] = library.LocalAlbum{Source: source, Album: a, Duration: lengths[a.ID]}
		}
	}
	result := make([]library.LocalAlbum, 0, len(keys))
	for _, k := range keys {
		if a, ok := found[k]; ok {
			result = append(result, a)
		}
	}
	return result, nil
}

// MusicTrackWindow lists the window w asks for of the songs of its music
// folders: at random, else by album, disc, number and path.
func (s *Service) MusicTrackWindow(ctx context.Context, w library.MusicWindow) ([]library.LocalTrack, error) {
	if len(w.Sources) == 0 || w.Count <= 0 {
		return nil, nil
	}
	filter, args := musicFilter(w)
	if low, high, ok := yearRange(w); ok {
		n := len(args) + 4
		filter += " AND year BETWEEN $" + strconv.Itoa(n) + " AND $" + strconv.Itoa(n+1)
		args = append(args, low, high)
	}
	order := "lower(album), disc, track, path, id"
	if w.Order == library.KeptRandom {
		order = "random()"
	}
	rows, err := s.db.Query(ctx, `SELECT addon_id, id FROM local_tracks WHERE `+filter+` ORDER BY `+order+` LIMIT $2 OFFSET $3`,
		append([]any{w.Sources, w.Count, max(w.Start, 0)}, args...)...)
	if err != nil {
		return nil, err
	}
	type trackKey struct{ source, track accounts.ID }
	keys, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (trackKey, error) {
		var k trackKey
		return k, row.Scan(&k.source, &k.track)
	})
	if err != nil {
		return nil, err
	}
	bySource := map[accounts.ID][]accounts.ID{}
	for _, k := range keys {
		bySource[k.source] = append(bySource[k.source], k.track)
	}
	found := make(map[string]library.LocalTrack, len(keys))
	for source, ids := range bySource {
		tracks, err := s.tracks(ctx, source, "AND t.id = ANY($2)", ids)
		if err != nil {
			return nil, err
		}
		for _, t := range tracks {
			found[t.ID] = library.LocalTrack{Source: source, Track: t}
		}
	}
	result := make([]library.LocalTrack, 0, len(keys))
	for _, k := range keys {
		if t, ok := found[k.track.String()]; ok {
			result = append(result, t)
		}
	}
	return result, nil
}

// MusicGenres lists the genres of the songs of music folders, each by the
// name its first song writes, in any letter case, with how many songs and
// albums are of it.
func (s *Service) MusicGenres(ctx context.Context, sources []accounts.ID) ([]library.MusicGenre, error) {
	rows, err := s.db.Query(ctx, `SELECT (array_agg(g ORDER BY t.path))[1], count(*), count(DISTINCT t.addon_id::text || t.album_id)
		FROM local_tracks t CROSS JOIN LATERAL unnest(t.genres) AS g
		WHERE t.addon_id = ANY($1) AND t.reason = '' AND trim(g) <> '' GROUP BY lower(trim(g))`, sources)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (library.MusicGenre, error) {
		var g library.MusicGenre
		return g, row.Scan(&g.Name, &g.Songs, &g.Albums)
	})
}
