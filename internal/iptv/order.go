package iptv

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// keptOrder places the rows of a new list, given each one's former
// position (0 for a row new to the list), so that the most rows keep
// theirs: the longest run of rows still in their former order keeps its
// positions, and the others take positions between their neighbours',
// or after the last. A download that adds, drops or moves a few rows of
// a list then rewrites those rows only. Positions are greater than 0;
// when two neighbours are too close to fit another between them, every
// row is numbered again from 1.
func keptOrder(former []float64) []float64 {
	// tails[k] is the index of the smallest last row of the runs of
	// length k+1 found so far, previous the row before each in its run.
	var tails []int
	previous := make([]int, len(former))
	for i, p := range former {
		if p <= 0 {
			continue
		}
		low, high := 0, len(tails)
		for low < high {
			middle := (low + high) / 2
			if former[tails[middle]] < p {
				low = middle + 1
			} else {
				high = middle
			}
		}
		previous[i] = -1
		if low > 0 {
			previous[i] = tails[low-1]
		}
		if low == len(tails) {
			tails = append(tails, i)
		} else {
			tails[low] = i
		}
	}
	kept := make([]bool, len(former))
	if len(tails) > 0 {
		for i := tails[len(tails)-1]; i >= 0; i = previous[i] {
			kept[i] = true
		}
	}
	positions := make([]float64, len(former))
	last := 0.0
	for i := 0; i < len(former); {
		if kept[i] {
			positions[i], last = former[i], former[i]
			i++
			continue
		}
		end := i
		for end < len(former) && !kept[end] {
			end++
		}
		for k := i; k < end; k++ {
			p := last + 1
			if end < len(former) {
				p = last + (former[end]-last)/float64(end-k+1)
			}
			if p <= last || end < len(former) && p >= former[end] {
				// Every row is new to a list numbered from 1.
				return keptOrder(make([]float64, len(former)))
			}
			positions[k], last = p, p
		}
		i = end
	}
	return positions
}

// formerPositions reads the positions of the rows a query selects, as
// key and position, by key.
func formerPositions(ctx context.Context, tx pgx.Tx, query string, args ...any) (map[string]float64, error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	positions := map[string]float64{}
	var key string
	var position float64
	_, err = pgx.ForEachRow(rows, []any{&key, &position}, func() error { positions[key] = position; return nil })
	return positions, err
}

// writeChanged makes the rows of a source's list in table those given,
// whose values follow columns, the first keys of them the table's key:
// rows inserted, rows updated where a value changed, and the rows of the
// list scope selects, of the table as t ($1 and on the arguments), that
// are no longer given deleted. MERGE checks the values before taking
// an update lock. ON CONFLICT DO UPDATE with a condition would still lock
// each unchanged row, logging a WAL record and dirtying a page. The
// caller holds the source lock and knows from formerPositions whether
// there are any existing rows in this scope. A first import needs no
// temporary table or comparison.
func writeChanged(ctx context.Context, tx pgx.Tx, table string, keys int, columns []string, rows [][]any, existing int, scope string, args ...any) error {
	if len(rows) == 0 {
		_, err := tx.Exec(ctx, "DELETE FROM "+table+" t WHERE "+scope, args...)
		return err
	}
	if existing == 0 {
		_, err := tx.CopyFrom(ctx, pgx.Identifier{table}, columns, pgx.CopyFromRows(rows))
		return err
	}
	staged := "staged_" + table
	if _, err := tx.Exec(ctx, "CREATE TEMP TABLE "+staged+" (LIKE "+table+") ON COMMIT DROP"); err != nil {
		return err
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{staged}, columns, pgx.CopyFromRows(rows)); err != nil {
		return err
	}
	key, values := columns[:keys], columns[keys:]
	matched := make([]string, len(key))
	for i, c := range key {
		matched[i] = "s." + c + " = t." + c
	}
	same := strings.Join(matched, " AND ")
	if _, err := tx.Exec(ctx, "DELETE FROM "+table+" t WHERE "+scope+" AND NOT EXISTS (SELECT 1 FROM "+staged+" s WHERE "+same+")", args...); err != nil {
		return err
	}
	// Scope the join to this list and compare values only once the keys
	// match, so a hash join can store just keys and row locations.
	incoming := "s." + strings.Join(values, ", s.")
	if _, err := tx.Exec(ctx, "MERGE INTO "+table+" t USING "+staged+" s ON "+scope+" AND "+same+
		" WHEN MATCHED AND (t."+strings.Join(values, ", t.")+") IS DISTINCT FROM ("+incoming+")"+
		" THEN UPDATE SET ("+strings.Join(values, ", ")+") = ("+incoming+")"+
		" WHEN NOT MATCHED BY TARGET THEN INSERT ("+strings.Join(columns, ", ")+") VALUES (s."+strings.Join(columns, ", s.")+")", args...); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "DROP TABLE "+staged)
	return err
}
