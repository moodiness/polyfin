package recordings

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// Leaving reads, in tx, the deletion of user, the recordings scheduled
// that go with them, locked, and tells them cancelled to Changed once the
// deletion is stored: their series timers, and the timers yet to record or
// recording that are theirs or their series timers', but their own of
// their own series timers, which their series timer's cancellation tells
// of. It is an accounts.Leaver (see accounts.Store.OnDelete).
func (s *Service) Leaving(ctx context.Context, tx pgx.Tx, user accounts.ID) (func(), error) {
	if s.changed == nil {
		return nil, nil
	}
	// The timers, then the series timers, each in the order of their
	// identifiers, as the cleanup of a channel's timers locks them (see
	// library's deleteTimers). Another user's timer of one of their series
	// timers goes with the deletion too, as does their timer of another
	// user's series timer.
	rows, err := tx.Query(ctx, "SELECT "+timerColumns+` FROM live_timers
		WHERE status IN ('New', 'InProgress') AND (user_id = $1) <> (series_timer_id IS NOT NULL
			AND series_timer_id IN (SELECT id FROM live_series_timers WHERE user_id = $1))
		ORDER BY id FOR UPDATE`, user)
	if err != nil {
		return nil, err
	}
	timers, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Timer, error) { return scanTimer(row) })
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, "SELECT "+seriesColumns+" FROM live_series_timers WHERE user_id = $1 ORDER BY id FOR UPDATE", user)
	if err != nil {
		return nil, err
	}
	series, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (SeriesTimer, error) { return scanSeries(row) })
	if err != nil {
		return nil, err
	}
	var changes []Change
	for i := range series {
		changes = append(changes, Change{Series: &series[i], Cancelled: true, Reason: ReasonUserDeleted})
	}
	for i := range timers {
		changes = append(changes, Change{Timer: &timers[i], Cancelled: true, Reason: ReasonUserDeleted})
	}
	if len(changes) == 0 {
		return nil, nil
	}
	return func() { s.changed(context.WithoutCancel(ctx), changes) }, nil
}

// ChannelsRemoved tells Changed of the timers and series timers a cleanup
// deleted with their channel, cancelled: the series timers, and the
// timers but their owner's own of a series timer deleted with them, which
// its cancellation tells of. It is the library's OnTimersRemoved.
func (s *Service) ChannelsRemoved(ctx context.Context, removed []library.RemovedTimer) {
	if s.changed == nil {
		return
	}
	// The owners of the series timers removed.
	series := map[accounts.ID]accounts.ID{}
	for _, r := range removed {
		if r.Series {
			series[r.ID] = r.User
		}
	}
	var changes []Change
	for _, r := range removed {
		p := Programme{Channel: r.Channel, Program: r.Program, Name: r.Name, Start: r.Start, End: r.End}
		switch {
		case r.Series:
			changes = append(changes, Change{Series: &SeriesTimer{ID: r.ID, User: r.User, Programme: p}, Cancelled: true,
				Reason: ReasonChannelRemoved})
		case r.SeriesTimer == nil || series[*r.SeriesTimer] != r.User:
			changes = append(changes, Change{Timer: &Timer{ID: r.ID, User: r.User, SeriesTimer: r.SeriesTimer, Programme: p, Status: StatusNew,
				Manual: r.Manual}, Cancelled: true, Reason: ReasonChannelRemoved})
		}
	}
	if len(changes) > 0 {
		s.changed(ctx, changes)
	}
}
