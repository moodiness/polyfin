package accounts

import (
	"errors"
	"slices"
	"testing"
)

// The quality badges are some of PosterQualityBadges, each once, kept in
// their order, none being an empty list; their place and style are among
// their choices. A new server draws none, at the first place, in the
// first style.
func TestPosterQualityStaysValid(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	got := store.Settings()
	if got.PosterQuality == nil || len(got.PosterQuality) != 0 || got.PosterQualityPlace != "bottom-left" || got.PosterQualityStyle != "pills" {
		t.Errorf("by default: %#v %q %q", got.PosterQuality, got.PosterQualityPlace, got.PosterQualityStyle)
	}
	for _, tc := range []struct {
		name         string
		quality      []string
		place, style string
		err          error
	}{
		{"an unknown badge", []string{"4k", "8k"}, "bottom-left", "pills", ErrInvalidPosterQuality},
		{"a badge twice", []string{"atmos", "atmos"}, "bottom-left", "pills", ErrInvalidPosterQuality},
		{"an unknown place", []string{"4k"}, "top-left", "pills", ErrInvalidPosterQualityPlace},
		{"no place", []string{"4k"}, "", "pills", ErrInvalidPosterQualityPlace},
		{"an unknown style", []string{"4k"}, "bottom-right", "ribbon", ErrInvalidPosterQualityStyle},
	} {
		changed := store.Settings()
		changed.PosterQuality, changed.PosterQualityPlace, changed.PosterQualityStyle = tc.quality, tc.place, tc.style
		if _, err := store.UpdateSettings(ctx, changed); !errors.Is(err, tc.err) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.err)
		}
	}
	changed := store.Settings()
	changed.PosterQuality = []string{"dtsx", "4k", "dolbyvision"}
	changed.PosterQualityPlace, changed.PosterQualityStyle = "bottom-center", "band"
	saved, err := store.UpdateSettings(ctx, changed)
	if err != nil || !slices.Equal(saved.PosterQuality, []string{"4k", "dolbyvision", "dtsx"}) || saved.PosterQualityPlace != "bottom-center" ||
		saved.PosterQualityStyle != "band" {
		t.Errorf("saved: %v %q %q %v", saved.PosterQuality, saved.PosterQualityPlace, saved.PosterQualityStyle, err)
	}
	changed.PosterQuality = nil
	if saved, err := store.UpdateSettings(ctx, changed); err != nil || saved.PosterQuality == nil {
		t.Errorf("none: %#v %v", saved.PosterQuality, err)
	}
}
