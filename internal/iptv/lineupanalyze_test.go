package iptv

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
)

// playlistOf is an M3U playlist of n channels in 10 groups, named after
// name.
func playlistOf(name string, n int) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := range n {
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-id=\"%s%d.zz\" group-title=\"%s %d\",%s %d\nhttps://live.example/%s/%d.ts\n", name, i, name, i%10, name, i, name, i)
	}
	return b.String()
}

// lineupEstimates tells, for each line-up table, how many of a source's
// rows the planner expects and how many are stored.
func (e env) lineupEstimates(source accounts.ID) map[string][2]float64 {
	e.t.Helper()
	result := map[string][2]float64{}
	for _, table := range []string{"iptv_entries", "iptv_lineup", "iptv_streams"} {
		var plan []byte
		if err := e.service.db.QueryRow(e.t.Context(), "EXPLAIN (FORMAT JSON) SELECT * FROM "+table+" WHERE addon_id = '"+source.String()+"'").Scan(&plan); err != nil {
			e.t.Fatal(err)
		}
		var explained []struct {
			Plan struct {
				Rows float64 `json:"Plan Rows"`
			}
		}
		if err := json.Unmarshal(plan, &explained); err != nil || len(explained) != 1 {
			e.t.Fatal(string(plan), err)
		}
		var stored float64
		if err := e.service.db.QueryRow(e.t.Context(), "SELECT count(*) FROM "+table+" WHERE addon_id = $1", source).Scan(&stored); err != nil {
			e.t.Fatal(err)
		}
		result[table] = [2]float64{explained[0].Plan.Rows, stored}
	}
	return result
}

// analyzeWitness counts, from a connection of its own, the line-up's
// channels the other connections see as each analysis of the line-ups
// starts.
type analyzeWitness struct {
	mu      sync.Mutex
	conn    *pgxpool.Conn
	visible []int
}

func (w *analyzeWitness) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(data.SQL, "ANALYZE iptv_entries") {
		w.mu.Lock()
		defer w.mu.Unlock()
		n := -1
		_ = w.conn.QueryRow(ctx, "SELECT count(*) FROM iptv_lineup").Scan(&n)
		w.visible = append(w.visible, n)
	}
	return ctx
}

func (*analyzeWitness) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Once an import changed many of a source's channels, the planner counts
// them: statistics taken before would plan a new source's reads for a row
// or two, and the check that each channel has a stream to play would read
// all the source's streams for each of them. So after the first source's
// add, a second source's beside it, and a refresh that doubles it. The
// statistics are taken before the import commits, so that they come with
// its rows: as each analysis starts, the other connections see none of
// the import's channels yet.
func TestLineupImportsRefreshThePlannersStatistics(t *testing.T) {
	t.Parallel()
	witness := &analyzeWitness{}
	e := tracedEnv(t, witness)
	ctx, shared := t.Context(), addons.Shared()
	conn, err := e.service.db.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	witness.conn = conn
	check := func(when string, source accounts.ID, channels float64) {
		t.Helper()
		for table, rows := range e.lineupEstimates(source) {
			if rows[1] != channels || rows[0] != rows[1] {
				t.Errorf("%s, the planner expects %v rows of %s, %v stored, want %v", when, rows[0], table, rows[1], channels)
			}
		}
	}
	first := newPlaylistServer(t, playlistOf("Alpha", 300))
	alpha := must(e.service.Add(ctx, shared, NewSource{Name: "Alpha", Account: Account{Kind: addons.KindM3U, URL: first.url}}, false)).ID
	check("after the first source's add", alpha, 300)
	second := newPlaylistServer(t, playlistOf("Beta", 300))
	beta := must(e.service.Add(ctx, shared, NewSource{Name: "Beta", Account: Account{Kind: addons.KindM3U, URL: second.url}}, false)).ID
	check("after the second source's add", beta, 300)
	check("after the second source's add", alpha, 300)
	second.set(playlistOf("Beta", 600), 0)
	if err := e.service.Refresh(ctx, shared, beta, false); err != nil {
		t.Fatal(err)
	}
	check("after the second source's refresh", beta, 600)
	witness.mu.Lock()
	defer witness.mu.Unlock()
	if want := []int{0, 300, 600}; !slices.Equal(witness.visible, want) {
		t.Errorf("as the analyses started, other connections saw %v channels, want %v", witness.visible, want)
	}
}
