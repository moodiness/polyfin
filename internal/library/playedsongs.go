package library

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/database/txretry"
)

// PlayedSongs lists the songs user played, as Jellyfin's listings of songs
// sorted by DatePlayed or PlayCount and kept to the played ones list them:
// the latest played first, or with byCount the most played first, then the
// latest; limit of them from start. They are those of the addon or music
// folder of the music library parent, else of every music library of the
// user. The user's data alone is read, in the order of its indexes, never
// the libraries: a song the user may no longer reach is left out. ok is
// false when parent is no music library of the user's, and while the
// songs of the user's data kept before this version are not all marked
// (see MarkSongs): the library lists them then, as it did before.
func (s *Service) PlayedSongs(ctx context.Context, user accounts.User, parent accounts.ID, byCount bool, start, limit int) ([]Item, bool, error) {
	var unmarked bool
	if err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM user_data_songs_unmarked WHERE user_id = $1)", user.ID).Scan(&unmarked); err != nil || unmarked {
		return nil, false, err
	}
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, false, err
	}
	var addons []string
	var folder *accounts.ID
	if parent != (accounts.ID{}) {
		l, ok := v.library(parent)
		if !ok || !l.addon.addon.HasMusic() {
			return nil, false, nil
		}
		addons, folder = []string{l.addon.addon.ID.String()}, &l.item.ID
	} else {
		for _, l := range v.libraries {
			if l.addon.addon.HasMusic() {
				addons = append(addons, l.addon.addon.ID.String())
			}
		}
	}
	if len(addons) == 0 || limit <= 0 {
		return []Item{}, true, nil
	}
	order := "d.last_played_at DESC NULLS LAST, d.item_id"
	if byCount {
		order = "d.play_count DESC, " + order
	}
	// An item's key names its addon: kind|addon|identifier (see
	// musicEntry.key).
	rows, err := s.db.Query(ctx, `SELECT i.id, i.key, i.data FROM user_data d JOIN items i ON i.id = d.item_id
		WHERE d.user_id = $1 AND d.song AND d.played AND i.kind = $2 AND split_part(i.key, '|', 2) = ANY($3) AND i.data ? 'music'
		ORDER BY `+order+` OFFSET $4 LIMIT $5`, user.ID, string(KindTrack), addons, max(start, 0), limit)
	if err != nil {
		return nil, true, err
	}
	defer rows.Close()
	var records []record
	for rows.Next() {
		var r record
		var data []byte
		if err := rows.Scan(&r.ID, &r.Key, &data); err != nil {
			return nil, true, err
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, true, err
		}
		if r.Addon == nil {
			continue
		}
		entry, _ := v.addon(*r.Addon)
		r.Confined = entry.confined
		if folder != nil {
			r.Parent = folder
		}
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		return nil, true, err
	}
	items, err := s.musicItems(ctx, v, records, nil)
	return s.overridden(items), true, err
}

// songBatch is how many rows of a user's data MarkSongs reads at a time.
const songBatch = 2000

// MarkSongs marks the songs of the user data kept before this version
// (see migration 0306_music_listens), so that PlayedSongs lists them: the
// rows of each user listed in user_data_songs_unmarked, songBatch at a
// time in the order of their items, each batch its own transaction. Where
// a user is is kept as it goes, so that a stop resumes there at the next
// start; a row marked twice is left as it is. A failure is tried again
// after a minute, then after twice as long each time, up to an hour, and
// logged once until the marking goes on. It logs once, as it marks the
// last user.
func (s *Service) MarkSongs(ctx context.Context) {
	s.markSongsUntilDone(ctx, songBatch, time.Minute, time.Hour)
}

// markSongsUntilDone is MarkSongs, batch rows at a time, trying again
// after a failure first, then twice as long each time up to longest. A
// failure is logged when it follows marking, or as the first.
func (s *Service) markSongsUntilDone(ctx context.Context, batch int, first, longest time.Duration) {
	var users, songs int
	failing, wait := false, first
	for {
		finished, marked, err := s.markSongs(ctx, batch)
		users, songs = users+finished, songs+marked
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return
		}
		if finished > 0 || marked > 0 {
			failing, wait = false, first
		}
		if !failing {
			s.logger.Warn("The songs of the user data kept before could not be marked: they are tried again", "error", err, "in", wait)
			failing = true
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		wait = min(2*wait, longest)
	}
	if users > 0 {
		s.logger.Info("The songs of the user data kept before are marked", "users", users, "songs", songs)
	}
}

// markSongs marks the songs of the users left to mark, batch rows at a
// time, and reports how many users it finished and how many songs it
// marked.
func (s *Service) markSongs(ctx context.Context, batch int) (users, songs int, err error) {
	rows, err := s.db.Query(ctx, "SELECT user_id, after FROM user_data_songs_unmarked ORDER BY user_id")
	if err != nil {
		return 0, 0, err
	}
	type left struct{ user, after accounts.ID }
	pending, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (left, error) {
		var l left
		err := row.Scan(&l.user, &l.after)
		return l, err
	})
	if err != nil {
		return 0, 0, err
	}
	for _, l := range pending {
		for attempt := 0; ; {
			read, marked, next, err := s.markSongBatch(ctx, l.user, l.after, batch)
			if err != nil {
				// A batch meets the writes of the user's apps: it is tried
				// again when they made it wait in a deadlock.
				if attempt++; txretry.Conflicted(err) && attempt < 3 {
					continue
				}
				return users, songs, err
			}
			attempt, songs, l.after = 0, songs+marked, next
			if read < batch {
				users++
				break
			}
		}
	}
	return users, songs, nil
}

// markSongBatch marks the songs of the next batch rows of user's data
// after the item after, then keeps where it is, or, at the end of the
// rows, drops user from those left to mark. It reports how many rows it
// read and marked, and the last item read.
func (s *Service) markSongBatch(ctx context.Context, user, after accounts.ID, batch int) (read, marked int, last accounts.ID, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `WITH batch AS (
				SELECT item_id FROM user_data WHERE user_id = $1 AND item_id > $2 ORDER BY item_id LIMIT $3
			), marked AS (
				UPDATE user_data d SET song = true FROM batch b JOIN items i ON i.id = b.item_id
				WHERE d.user_id = $1 AND d.item_id = b.item_id AND i.kind = $4 AND NOT d.song
				RETURNING 1
			)
			SELECT (SELECT count(*) FROM batch), (SELECT count(*) FROM marked),
				coalesce((SELECT item_id FROM batch ORDER BY item_id DESC LIMIT 1), $2)`,
			user, after, batch, string(KindTrack)).Scan(&read, &marked, &last); err != nil {
			return err
		}
		if read < batch {
			_, err := tx.Exec(ctx, "DELETE FROM user_data_songs_unmarked WHERE user_id = $1", user)
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE user_data_songs_unmarked SET after = $2 WHERE user_id = $1", user, last)
		return err
	})
	return read, marked, last, err
}
