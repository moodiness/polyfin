package localfiles

import (
	"fmt"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// ExtraCounts counts for each listed title the trailers and special
// features Extras lists of it, an extra shared by two movies and a
// season's included, theme media left out. It reads them in a moment
// however many extras the folders hold: 506 titles among 5,000 movies
// with 10,000 extras, where pairing each title with every extra took
// seconds.
func TestExtraCountsFollowTheListedTitles(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	movies, _ := e.folder(KindMovies, nil)
	shows, _ := e.folder(KindShows, nil)
	const count = 5000
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Each movie's file, with a trailer and a featurette beside it.
	exec(`INSERT INTO local_files (addon_id, path, size, modified, unit, title, stremio_id, imdb_id, name, matched_by)
		SELECT $1, 'm' || i || '/m.mkv', 1, now(), 'm' || i || '/m.mkv', 'm', 'tt' || (1000000 + i), 'tt' || (1000000 + i), 'm', 'name'
		FROM generate_series(1, $2) i`, movies.ID, count)
	exec(`INSERT INTO local_extras (id, addon_id, path, size, modified, extra_type, name, units)
		SELECT gen_random_uuid(), $1, 'm' || i || '/' || x || '.mkv', 1, now(), x, x, ARRAY['m' || i || '/m.mkv']
		FROM generate_series(1, $2) i, unnest(ARRAY['Trailer', 'Featurette']) x`, movies.ID, count)
	// A trailer of the first two movies, and a theme video of the third.
	exec(`INSERT INTO local_extras (id, addon_id, path, size, modified, extra_type, name, units) VALUES
		(gen_random_uuid(), $1, 'shared-trailer.mkv', 1, now(), 'Trailer', 'shared', ARRAY['m1/m.mkv', 'm2/m.mkv']),
		(gen_random_uuid(), $1, 'm3/backdrops/intro.mkv', 1, now(), 'ThemeVideo', 'intro', ARRAY['m3/m.mkv'])`, movies.ID)
	// A show with a trailer of its own, and its first season's trailer and
	// deleted scene.
	exec(`INSERT INTO local_files (addon_id, path, size, modified, unit, title, season, episode, stremio_id, imdb_id, name, matched_by)
		VALUES ($1, 'Show/Season 01/Show S01E01.mkv', 1, now(), 'Show', 'Show', 1, 1, 'tt9000001', 'tt9000001', 'Show', 'name')`, shows.ID)
	exec(`INSERT INTO local_extras (id, addon_id, path, size, modified, extra_type, name, units, season) VALUES
		(gen_random_uuid(), $1, 'Show/trailer.mkv', 1, now(), 'Trailer', 'trailer', ARRAY['Show'], NULL),
		(gen_random_uuid(), $1, 'Show/Season 01/trailer.mkv', 1, now(), 'Trailer', 'trailer', ARRAY['Show'], 1),
		(gen_random_uuid(), $1, 'Show/Season 01/Deleted Scenes/cut.mkv', 1, now(), 'DeletedScene', 'cut', ARRAY['Show'], 1)`, shows.ID)

	var owners []library.ExtraOwner
	for i := 1; i <= count; i += 10 {
		owners = append(owners, library.ExtraOwner{Kind: library.KindMovie, StremioID: fmt.Sprintf("tt%d", 1000000+i)})
	}
	owners = append(owners,
		library.ExtraOwner{Kind: library.KindMovie, StremioID: "tt1000002"},
		library.ExtraOwner{Kind: library.KindMovie, StremioID: "tt1000003"},
		library.ExtraOwner{Kind: library.KindSeries, StremioID: "tt9000001"},
		library.ExtraOwner{Kind: library.KindSeries, StremioID: "tt9000001", Season: new(1)},
		library.ExtraOwner{Kind: library.KindSeries, StremioID: "tt9000001", Season: new(2)},
		library.ExtraOwner{Kind: library.KindMovie, StremioID: "tt8888888"})
	folders := []accounts.ID{movies.ID, shows.ID}
	started := time.Now()
	counts, err := e.service.ExtraCounts(t.Context(), folders, owners)
	took := time.Since(started)
	if err != nil || len(counts) != len(owners) {
		t.Fatalf("%d counts for %d titles: %v", len(counts), len(owners), err)
	}
	t.Logf("%d titles among %d movies counted in %v", len(owners), count, took)
	if took > 2*time.Second {
		t.Errorf("%d titles counted in %v", len(owners), took)
	}
	for i, owner := range owners {
		if i%50 != 0 && i < len(owners)-6 {
			continue
		}
		extras, err := e.service.Extras(t.Context(), folders, owner)
		if err != nil {
			t.Fatal(err)
		}
		var want library.ExtraCount
		for _, extra := range extras {
			switch {
			case extra.Type == library.ExtraTrailer:
				want.Trailers++
			case library.SpecialFeature(library.Item{ExtraType: extra.Type}):
				want.Features++
			}
		}
		if counts[i] != want {
			t.Errorf("%s season %v: %+v, Extras gives %+v", owner.StremioID, owner.Season, counts[i], want)
		}
	}
	for i, want := range map[int]library.ExtraCount{
		0: {Trailers: 2, Features: 1}, len(owners) - 6: {Trailers: 2, Features: 1}, len(owners) - 5: {Trailers: 1, Features: 1},
		len(owners) - 4: {Trailers: 1}, len(owners) - 3: {Trailers: 1, Features: 1}, len(owners) - 2: {}, len(owners) - 1: {},
	} {
		if counts[i] != want {
			t.Errorf("%s season %v: %+v, want %+v", owners[i].StremioID, owners[i].Season, counts[i], want)
		}
	}
}
