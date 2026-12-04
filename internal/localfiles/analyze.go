package localfiles

import (
	"context"

	"github.com/moodiness/polyfin/internal/database"
)

// analyzeChanged refreshes the planner's statistics of tables once a scan
// stored or deleted changed of their rows, its files new, changed or gone,
// against held, the files the folder had before the scan (see
// database.AnalyzeChanged). Statistics of before count none of a new
// folder's files: in a shows folder of 20,000 episodes scanned beside a
// movies folder, the folder's first browse took 22 seconds instead of
// 0.4, and its Latest rows 4 seconds every time. A failure is logged, and
// leaves the scan as it is.
func (s *Service) analyzeChanged(ctx context.Context, changed, held int, tables ...string) {
	if err := database.AnalyzeChanged(ctx, s.db, changed, held, tables...); err != nil && ctx.Err() == nil {
		s.logger.Debug("The local files' statistics could not be refreshed", "tables", tables, "error", err)
	}
}
