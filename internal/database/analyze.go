package database

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// The changes after which a bulk write analyzes the tables it wrote: more
// than 50 rows and a tenth of the rows the part it rewrote held before.
const (
	analyzeRows  = 50
	analyzeShare = 0.1
)

// AnalyzeChanged refreshes the planner's statistics of tables once a
// write stored or deleted changed rows of one part of them, a local
// folder's files or an IPTV source's channels, more than 50 and a tenth
// of the rows the part held before. Autovacuum analyzes a table only after
// changes of a tenth of the whole table, at its next visit, a minute or
// more later, and the part's reads are planned meanwhile with the
// statistics of before, which count none of a new part's rows. Comparing
// with the part's own rows, a new part is analyzed however small beside
// the others. ANALYZE reads a sample of 30,000 rows of each table. Below
// that, it does nothing.
func AnalyzeChanged(ctx context.Context, db interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, changed, held int, tables ...string) error {
	if float64(changed) <= analyzeRows+analyzeShare*float64(held) {
		return nil
	}
	_, err := db.Exec(ctx, "ANALYZE "+strings.Join(tables, ", "))
	return err
}
