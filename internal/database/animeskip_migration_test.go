package database

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/testdb"
)

// AniSkip and Anime Skip join the segment databases first in an existing
// server's order, turned on, but on a server that turned every other
// database off; the order and the databases turned off then take them, and
// only them. The Anime Skip client ID starts empty.
func TestAnimeSkipMigrationAddsTheAnimeDatabasesFirst(t *testing.T) {
	t.Parallel()
	files, err := fs.Sub(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "anime_skip_segments" })
	if at < 0 {
		t.Fatal("no anime_skip_segments migration")
	}
	for name, tc := range map[string]struct {
		order, off, wantOrder, wantOff string
	}{
		"defaults": {"{theintrodb,introdb,publicmetadb,skipdb}", "{}", "{aniskip,animeskip,theintrodb,introdb,publicmetadb,skipdb}", "{}"},
		"own order": {"{skipdb,publicmetadb,theintrodb,introdb}", "{introdb,skipdb}",
			"{aniskip,animeskip,skipdb,publicmetadb,theintrodb,introdb}", "{introdb,skipdb}"},
		"every one off": {"{introdb,theintrodb,publicmetadb,skipdb}", "{theintrodb,introdb,publicmetadb,skipdb}",
			"{aniskip,animeskip,introdb,theintrodb,publicmetadb,skipdb}", "{aniskip,animeskip,theintrodb,introdb,publicmetadb,skipdb}"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := testdb.Empty(t)
			ctx := t.Context()
			if err := migrate(ctx, pool, migrations[:at]); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, "UPDATE settings SET segment_order = $1, segment_sources_off = $2", tc.order, tc.off); err != nil {
				t.Fatal(err)
			}
			if err := migrate(ctx, pool, migrations[:at+1]); err != nil {
				t.Fatal(err)
			}
			var order, off, clientID string
			if err := pool.QueryRow(ctx, "SELECT segment_order::text, segment_sources_off::text, animeskip_client_id FROM settings").
				Scan(&order, &off, &clientID); err != nil {
				t.Fatal(err)
			}
			if order != tc.wantOrder || off != tc.wantOff || clientID != "" {
				t.Errorf("order %s, off %s, client ID %q; want %s, %s", order, off, clientID, tc.wantOrder, tc.wantOff)
			}
			for _, change := range []string{"segment_order = '{theintrodb,introdb,publicmetadb,skipdb}'",
				"segment_order = '{aniskip,animeskip,theintrodb,introdb,publicmetadb,other}'", "segment_sources_off = '{aniskip,aniskip}'",
				"animeskip_client_id = E'id\\n'"} {
				if _, err := pool.Exec(ctx, "UPDATE settings SET "+change); err == nil {
					t.Errorf("the database took %s", change)
				}
			}
			if _, err := pool.Exec(ctx, "UPDATE settings SET segment_order = '{skipdb,introdb,publicmetadb,theintrodb,animeskip,aniskip}', "+
				"segment_sources_off = '{animeskip}'"); err != nil {
				t.Errorf("Anime Skip last and off: %v", err)
			}
		})
	}
}
