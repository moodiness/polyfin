package database

import (
	"testing"
)

// A server upgraded with badges on keeps them as they were, and draws no
// quality badge until one is chosen: the badges' tags, which apps keep,
// stay the same.
func TestPosterQualityMigrationDrawsNoneUntilChosen(t *testing.T) {
	t.Parallel()
	pool, migrations := migratedUpTo(t, "poster_quality_badges")
	ctx := t.Context()
	if _, err := pool.Exec(ctx, "UPDATE settings SET poster_badges = true, poster_badge_size = 'small'"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	var (
		badges       bool
		size         string
		quality      []string
		place, style string
	)
	if err := pool.QueryRow(ctx, "SELECT poster_badges, poster_badge_size, poster_quality, poster_quality_place, poster_quality_style FROM settings").
		Scan(&badges, &size, &quality, &place, &style); err != nil {
		t.Fatal(err)
	}
	if !badges || size != "small" || quality == nil || len(quality) != 0 || place != "bottom-left" || style != "pills" {
		t.Errorf("after the upgrade: %v %q %#v %q %q", badges, size, quality, place, style)
	}
}
