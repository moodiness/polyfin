package ocr

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/moodiness/polyfin/internal/testsubtitles"
)

func TestCancelledPicturePreparationDoesNotWriteFiles(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dir := t.TempDir()
	if _, err := writePictures(ctx, dir, []Picture{{}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preparation: %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("files after cancellation: %v, %v", files, err)
	}
}

func BenchmarkPreparePictures(b *testing.B) {
	pair, err := pgsPictures(testsubtitles.Captions{CanvasWidth: 1920, CanvasHeight: 1080, Size: 56, Shown: captions}.PGS())
	if err != nil || len(pair) != 2 {
		b.Fatal(len(pair), err)
	}
	pictures := make([]Picture, 60)
	for i := range pictures {
		pictures[i] = pair[i%2]
	}
	dir := b.TempDir()
	for b.Loop() {
		if _, err := writePictures(b.Context(), dir, pictures); err != nil {
			b.Fatal(err)
		}
	}
}
