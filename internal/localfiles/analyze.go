package localfiles

import (
	"context"
	"strings"
)

// The changes after which a scan analyzes the tables it wrote: more than
// 50 rows and a tenth of the folder's files before the scan.
const (
	analyzeRows  = 50
	analyzeShare = 0.1
)

// analyzeChanged refreshes the planner's statistics of tables once a scan
// stored or deleted changed of their rows, its files new, changed or gone,
// more than 50 and a tenth of the held files the folder had before the
// scan. Autovacuum analyzes a table only after changes of a tenth of the
// whole table, at its next visit, and the folder's listings are planned
// meanwhile with the statistics of before the scan, which count none of a
// new folder's files: in a shows folder of 20,000 episodes scanned beside
// a movies folder, the folder's first browse took 22 seconds instead of
// 0.4, and its Latest rows 4 seconds every time. Comparing with the
// folder's own files, a new folder is analyzed however small beside the
// others. ANALYZE reads a sample of 30,000 rows of each table. A failure
// is logged, and leaves the scan as it is.
func (s *Service) analyzeChanged(ctx context.Context, changed, held int, tables ...string) {
	if float64(changed) <= analyzeRows+analyzeShare*float64(held) {
		return
	}
	if _, err := s.db.Exec(ctx, "ANALYZE "+strings.Join(tables, ", ")); err != nil && ctx.Err() == nil {
		s.logger.Debug("The local files' statistics could not be refreshed", "tables", tables, "error", err)
	}
}
