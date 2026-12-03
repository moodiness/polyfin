package playlists

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/moodiness/polyfin/internal/accounts"
)

// MaxQueue bounds the songs of a play queue.
const MaxQueue = 1000

// Queue is the play queue a Subsonic app saved for its user: its Songs,
// the one playing, Current, and where it was, Position; when it was saved
// and by which app.
type Queue struct {
	Songs     []accounts.ID
	Current   *accounts.ID
	Position  time.Duration
	Changed   time.Time
	ChangedBy string
}

// SaveQueue keeps q as user's play queue, at most MaxQueue songs of it, in
// place of the one before; a queue of no song deletes it.
func (s *Store) SaveQueue(ctx context.Context, user accounts.ID, q Queue) error {
	if len(q.Songs) == 0 {
		_, err := s.db.Exec(ctx, "DELETE FROM subsonic_play_queues WHERE user_id = $1", user)
		return err
	}
	songs := q.Songs[:min(len(q.Songs), MaxQueue)]
	var current pgtype.UUID
	if q.Current != nil {
		current = pgtype.UUID{Bytes: *q.Current, Valid: true}
	}
	_, err := s.db.Exec(ctx, `INSERT INTO subsonic_play_queues (user_id, songs, current, position_ms, changed_at, changed_by)
		VALUES ($1, $2, $3, $4, now(), $5)
		ON CONFLICT (user_id) DO UPDATE SET songs = excluded.songs, current = excluded.current, position_ms = excluded.position_ms,
			changed_at = excluded.changed_at, changed_by = excluded.changed_by`,
		user, songs, current, max(q.Position.Milliseconds(), 0), truncate(q.ChangedBy, 100))
	return err
}

// QueueOf returns user's play queue, ErrNotFound when they have none.
func (s *Store) QueueOf(ctx context.Context, user accounts.ID) (Queue, error) {
	var q Queue
	var current pgtype.UUID
	var position int64
	err := s.db.QueryRow(ctx, "SELECT songs, current, position_ms, changed_at, changed_by FROM subsonic_play_queues WHERE user_id = $1", user).
		Scan(&q.Songs, &current, &position, &q.Changed, &q.ChangedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return Queue{}, ErrNotFound
	}
	if current.Valid {
		id := accounts.ID(current.Bytes)
		q.Current = &id
	}
	q.Position = time.Duration(position) * time.Millisecond
	return q, err
}
