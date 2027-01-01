package library

import (
	"context"
	"strconv"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/tmdb"
)

// Read the same pairs as learntIMDb, in the other direction. These are
// TMDB's answers. A link from a private catalog stays in streamCopies and
// is never written to these tables.
func (s *Service) addMoviePairs(ctx context.Context, copies streamCopies, ids []string) {
	rows, err := s.db.Query(ctx, `SELECT imdb_id, tmdb_id FROM title_imdb_ids
        WHERE kind = 'movie' AND found AND imdb_id = ANY($1::text[])
        UNION ALL SELECT id, tmdb_id FROM title_credits
        WHERE kind = 'movie' AND provider = 'imdb' AND tmdb_id IS NOT NULL AND id = ANY($1::text[])
        UNION ALL SELECT id, tmdb_id FROM movie_collections
        WHERE provider = 'imdb' AND tmdb_id IS NOT NULL AND id = ANY($1::text[])`, ids)
	if err != nil {
		return
	}
	defer rows.Close()
	var pairs []titleIdentity
	for rows.Next() {
		var imdb string
		var id int
		if err := rows.Scan(&imdb, &id); err != nil {
			return
		}
		pairs = append(pairs, titleIdentity{kind: KindMovie, ids: [3]string{imdb, strconv.Itoa(id)}})
	}
	if rows.Err() != nil {
		return
	}
	for _, pair := range pairs {
		imdb := pair.ids[0]
		copies.byID[imdb] = append(copies.byID[imdb], pair)
	}
}

// Only a user opening a movie or a search with a possible Xtream copy
// can ask TMDB. Ordinary lists read the local pairs in one batch. Share
// the rate limit, cache and one short wait across the whole request.
func (s *Service) moviePairs(ctx context.Context, v view, ids []string) streamCopies {
	copies := s.streamCopies(ctx, v, ids)
	if !s.lookups.Enabled() {
		return copies
	}
	var work []tmdb.Lookup
	var keys, missing []string
	for _, id := range ids {
		if len(copies.byID[id]) != 0 {
			continue
		}
		key := "movie-copy|" + id
		work = append(work, tmdb.Lookup{Key: key, Run: func(ctx context.Context) error {
			found, err := s.tmdb.FoundByIMDb(ctx, id)
			if err != nil || found.Movie <= 0 || found.MultipleMovies {
				return err
			}
			// A conflicting known identifier must never be replaced.
			_, err = s.db.Exec(ctx, `INSERT INTO title_imdb_ids (kind, tmdb_id, imdb_id, found, asked_at)
                VALUES ('movie', $1, $2, true, $3) ON CONFLICT (kind, tmdb_id) DO UPDATE
                SET imdb_id = excluded.imdb_id, found = true, asked_at = excluded.asked_at
                WHERE title_imdb_ids.imdb_id IS NULL`, found.Movie, id, s.now())
			return err
		}})
		keys = append(keys, key)
		missing = append(missing, id)
		if len(work) == 4 {
			break
		}
	}
	if len(work) != 0 {
		s.lookups.Add(work, true)
		s.lookups.Wait(ctx, keys, 250*time.Millisecond)
		s.addMoviePairs(ctx, copies, missing)
	}
	return copies
}

// An Xtream result can stand behind an IMDb movie only when the exact
// same file is available on that movie. Keep the original item and its
// history. Do not lose other cuts, languages or excluded copies.
func (s *Service) joinMovieCopies(ctx context.Context, v view, items []Item, matches []match, listed []record) ([]Item, []match) {
	offered := map[accounts.ID]*record{}
	for i := range listed {
		r := &listed[i]
		if r.Kind != KindMovie || r.Addon == nil || r.Meta == nil {
			continue
		}
		if a, ok := v.addon(*r.Addon); ok && a.offersMovieCopies() {
			offered[r.ID] = r
		}
	}
	if len(offered) == 0 {
		return items, matches
	}
	byTMDB := map[string]int{}
	titles := map[string]bool{}
	for i := range items {
		item := &items[i]
		if offered[item.ID] == nil {
			continue
		}
		id := identify(item).ids[1]
		if id == "" {
			continue
		}
		if _, ok := byTMDB[id]; ok {
			byTMDB[id] = -1
			continue
		}
		byTMDB[id] = i
		titles[iptv.FoldName(item.Name)] = true
	}
	if len(byTMDB) == 0 {
		return items, matches
	}
	var movies []int
	var needed []string
	for i := range items {
		item := &items[i]
		if item.Kind != KindMovie {
			continue
		}
		imdb := item.ProviderIDs["Imdb"]
		if !validTitleIMDb(imdb) || item.ID != TitleItemID(KindMovie, imdb) {
			continue
		}
		if item.ProviderIDs["Tmdb"] == "" {
			// A name can narrow the lookup, never establish a match.
			if !titles[iptv.FoldName(item.Name)] || s.overridesNow().fields[item.ID].TmdbID != nil {
				continue
			}
			needed = append(needed, imdb)
		}
		movies = append(movies, i)
	}
	var copies streamCopies
	if len(needed) > 0 {
		copies = s.moviePairs(ctx, v, needed)
	}
	type pair struct {
		movie, file    int
		copyID, fileID string
	}
	bySource := map[accounts.ID][]pair{}
	for _, i := range movies {
		item := &items[i]
		title := identify(item)
		if title.ids[1] == "" {
			title = copies.resolve(title.ids[0], title)
		}
		at, ok := byTMDB[title.ids[1]]
		if !ok || at < 0 || !title.join(identify(&items[at])) {
			continue
		}
		r := offered[items[at].ID]
		wanted := iptv.Wanted{Type: "movie", IMDb: title.ids[0], TMDB: title.ids[1], Name: item.Name, Year: item.ProductionYear}
		bySource[*r.Addon] = append(bySource[*r.Addon], pair{i, at, iptv.CopyID(wanted), r.Meta.ID})
	}
	// Ask each source once for the streams of both sides. A group
	// containing another file must remain independently accessible.
	drop := map[int]bool{}
	for source, pairs := range bySource {
		ids := make([]string, 0, 2*len(pairs))
		for _, p := range pairs {
			ids = append(ids, p.copyID, p.fileID)
		}
		streams, err := s.iptv.StreamsAhead(ctx, source, ids)
		if err != nil {
			continue
		}
		for _, p := range pairs {
			files := streams[p.fileID]
			if len(files) != 1 || files[0].URL == "" {
				continue
			}
			for _, version := range streams[p.copyID] {
				if version.URL == files[0].URL {
					matches[p.movie] = min(matches[p.movie], matches[p.file])
					drop[p.file] = true
					break
				}
			}
		}
	}
	if len(drop) == 0 {
		return items, matches
	}
	n := 0
	for i := range items {
		if !drop[i] {
			items[n], matches[n] = items[i], matches[i]
			n++
		}
	}
	return items[:n], matches[:n]
}
