package iptv

import (
	"context"
	"maps"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
)

// Rows keep their positions while their order holds; the others take
// positions between their neighbours', and a list whose neighbours are
// too close is numbered again.
func TestKeptOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		former, want []float64
	}{
		{"unchanged", []float64{1, 2, 3}, []float64{1, 2, 3}},
		{"added between", []float64{1, 0, 0, 4}, []float64{1, 2, 3, 4}},
		{"added between neighbours", []float64{1, 0, 2}, []float64{1, 1.5, 2}},
		{"added first", []float64{0, 1, 2}, []float64{0.5, 1, 2}},
		{"added last", []float64{1, 2, 0, 0}, []float64{1, 2, 3, 4}},
		{"dropped", []float64{1, 3}, []float64{1, 3}},
		{"moved", []float64{2, 3, 1}, []float64{2, 3, 4}},
		{"moved first", []float64{3, 1, 2}, []float64{0.5, 1, 2}},
		{"too close", []float64{1, 0, math.Nextafter(1, 2)}, []float64{1, 2, 3}},
		{"new list", []float64{0, 0}, []float64{1, 2}},
	} {
		if got := keptOrder(tc.former); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// rowVersions are the versions of a source's rows of each table a
// download writes, by table and key: version is xmin, which tells a row
// written, or with xmax a row locked too.
func (e env) rowVersions(source accounts.ID, version string) map[string]map[string]string {
	e.t.Helper()
	versions := map[string]map[string]string{}
	for table, key := range map[string]string{"iptv_entries": "key", "iptv_categories": "key", "iptv_lineup": "id", "iptv_streams": "key",
		"iptv_titles": "type || '/' || key", "iptv_episodes": "series_key || '/' || key"} {
		rows := must(e.service.db.Query(e.t.Context(), "SELECT "+key+", "+version+" FROM "+table+" WHERE addon_id = $1", source))
		versions[table] = map[string]string{}
		var k, value string
		for rows.Next() {
			if err := rows.Scan(&k, &value); err != nil {
				e.t.Fatal(err)
			}
			versions[table][k] = value
		}
		if rows.Err() != nil {
			e.t.Fatal(rows.Err())
		}
	}
	return versions
}

// directImports counts lists copied straight to their destination.
type directImports struct {
	statementCounter
	lists atomic.Int32
}

func (c *directImports) TraceCopyFromStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceCopyFromStartData) context.Context {
	switch data.TableName[0] {
	case "iptv_entries", "iptv_titles", "iptv_episodes":
		c.lists.Add(1)
	}
	return ctx
}

// A download of the same list writes, or locks, none of the source's
// entries, line-up, titles or episodes; one that adds an entry between two
// others and a movie before the others writes their rows alone, in their
// places.
func TestDownloadsWriteOnlyWhatChanged(t *testing.T) {
	t.Parallel()
	imports := &directImports{}
	e := tracedEnv(t, imports)
	ctx, shared := t.Context(), addons.Shared()
	list := newPlaylistServer(t, vodPlaylist)
	on := true
	source := must(e.service.Add(ctx, shared, NewSource{Name: "TV", Account: Account{Kind: addons.KindM3U, URL: list.url},
		Options: &OptionsPatch{Movies: &on, Series: &on}}, false)).ID
	// Entries, movies, series and episodes are all new to this source.
	if n := imports.lists.Swap(0); n != 4 {
		t.Errorf("first import copied %d lists directly, want 4", n)
	}
	touched := "xmin::text || ' ' || xmax::text"
	before := e.rowVersions(source, touched)
	manifest := func() (version string) {
		if err := e.service.db.QueryRow(ctx, "SELECT xmin::text FROM addons WHERE id = $1", source).Scan(&version); err != nil {
			t.Fatal(err)
		}
		return version
	}
	manifestBefore := manifest()
	if len(before["iptv_lineup"]) != 3 || len(before["iptv_titles"]) != 6 || len(before["iptv_episodes"]) != 6 {
		t.Fatalf("stored: %v", before)
	}
	if err := e.service.Refresh(ctx, shared, source, false); err != nil {
		t.Fatal(err)
	}
	after := e.rowVersions(source, touched)
	if version := manifest(); version != manifestBefore {
		t.Errorf("the source's manifest written by a download of the same list: %s, then %s", manifestBefore, version)
	}
	for table := range before {
		if !maps.Equal(before[table], after[table]) {
			t.Errorf("%s written or locked by a download of the same list:\n%v\n%v", table, before[table], after[table])
		}
	}
	stored := e.rowVersions(source, "xmin::text")
	changed := strings.Replace(vodPlaylist, "#EXTINF:-1 group-title=\"News\",Orbe Info",
		"#EXTINF:-1 group-title=\"News\",Lumo Info\nhttps://tv.example/live/user/pass/4.ts\n#EXTINF:-1 group-title=\"News\",Orbe Info", 1)
	changed = strings.Replace(changed, "#EXTINF:-1 tvg-logo",
		"#EXTINF:-1 group-title=\"VOD | Action\",Pim Movie (2021)\nhttps://tv.example/movie/user/pass/7000.mkv\n#EXTINF:-1 tvg-logo", 1)
	list.set(changed, 0)
	if err := e.service.Refresh(ctx, shared, source, false); err != nil {
		t.Fatal(err)
	}
	written := e.rowVersions(source, "xmin::text")
	if n := imports.lists.Load(); n != 0 {
		t.Errorf("refresh copied %d existing lists directly", n)
	}
	for table, want := range map[string]int{"iptv_entries": 2, "iptv_categories": 0, "iptv_lineup": 1, "iptv_streams": 1, "iptv_titles": 1,
		"iptv_episodes": 0} {
		var rows []string
		for key, version := range written[table] {
			if stored[table][key] != version {
				rows = append(rows, key)
			}
		}
		if len(rows) != want || len(written[table]) != len(stored[table])+want {
			t.Errorf("%s: written %q of %d rows, want %d new", table, rows, len(written[table]), want)
		}
	}
	if got := e.describe(source); !slices.Equal(got, []string{"News: Zeb One #-", "News: Lumo Info #-", "News: Orbe Info #-", "News: Plain Channel #-"}) {
		t.Errorf("line-up: %q", got)
	}
	rows := must(e.service.db.Query(ctx, "SELECT name FROM iptv_titles WHERE addon_id = $1 AND type = 'movie' ORDER BY position", source))
	names := must(pgx.CollectRows(rows, pgx.RowTo[string]))
	if !slices.Equal(names, []string{"Pim Movie", "Lumo Movie", "Quill Story", "Tac Cartoon"}) {
		t.Errorf("movies in order: %q", names)
	}
}

// Two providers can use the same channel, movie and episode keys. Updating
// stream addresses for one must leave the other's rows untouched.
func TestStreamAddressChangesStayWithTheirSource(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, shared := t.Context(), addons.Shared()
	add := func(name string, list *playlistServer) accounts.ID {
		on := true
		return must(e.service.Add(ctx, shared, NewSource{Name: name, Account: Account{Kind: addons.KindM3U, URL: list.url},
			Options: &OptionsPatch{Movies: &on, Series: &on}}, false)).ID
	}
	list := newPlaylistServer(t, vodPlaylist)
	source := add("TV", list)
	other := add("Other", newPlaylistServer(t, vodPlaylist))
	const version = "xmin::text || ' ' || xmax::text"
	before := e.rowVersions(other, version)
	list.set(strings.ReplaceAll(vodPlaylist, "https://tv.example/", "https://edge.example/"), 0)
	if err := e.service.Refresh(ctx, shared, source, false); err != nil {
		t.Fatal(err)
	}
	after := e.rowVersions(other, version)
	for table, path := range map[string]string{
		"iptv_entries":  "live/user/pass/1.ts",
		"iptv_titles":   "movie/user/pass/7001.mkv",
		"iptv_episodes": "series/user/pass/9001.mkv",
	} {
		var updated bool
		if err := e.service.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM "+table+" WHERE addon_id=$1 AND url=$2)", source, "https://edge.example/"+path).Scan(&updated); err != nil {
			t.Fatal(err)
		}
		if !updated {
			t.Errorf("%s: missing new address for %s", table, path)
		}
		if len(before[table]) == 0 || !maps.Equal(before[table], after[table]) {
			t.Errorf("%s: changed or locked the other source", table)
		}
	}
}
