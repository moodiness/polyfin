package main

import (
	"context"
	"time"

	"github.com/moodiness/polyfin/internal/media"
)

// probeClip reads the length of a clip uploaded, with ffprobe: a file
// without a video track is none.
func probeClip(prober media.Prober) func(ctx context.Context, path string) (time.Duration, error) {
	return func(ctx context.Context, path string) (time.Duration, error) {
		analysis, err := prober.ProbeInput(ctx, media.Input{Path: path})
		if err != nil {
			return 0, err
		}
		return analysis.Duration, nil
	}
}
