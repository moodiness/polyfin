package iptv

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/database"
)

// analyzeLineup refreshes the planner's statistics of the line-ups in the
// reconcile's transaction tx, before it commits, so that they come with
// the rows, once it added or deleted more of a source's channels and
// streams than 50 and a tenth of those it held (see
// database.AnalyzeChanged). Until then, the statistics of before tell how
// the rows were shared among the sources, and know nothing of a new
// source's: each of its reads is planned for a row or two, and the check
// that a channel has a stream to play then reads every stream and entry
// of the source for each channel. Beside a source of 2,360 channels, the
// list of a second one of the same size took 506 seconds instead of 12
// milliseconds, and every Live TV screen waited for it. A failure is
// logged, and kept to a savepoint: the line-up stays as reconciled.
func (s *Service) analyzeLineup(ctx context.Context, tx pgx.Tx, change lineupChange) {
	if err := pgx.BeginFunc(ctx, tx, func(savepoint pgx.Tx) error {
		return database.AnalyzeChanged(ctx, savepoint, change.changed, change.held,
			"iptv_entries", "iptv_lineup", "iptv_streams", "iptv_categories")
	}); err != nil && ctx.Err() == nil {
		s.logger.Debug("The IPTV line-ups' statistics could not be refreshed", "error", err)
	}
}
