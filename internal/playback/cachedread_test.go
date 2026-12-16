package playback

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/source"
)

// What FFmpeg reads of a version through ReadCached is what the source
// cache holds, the opening a play read here, and nothing more: a request
// past it is cut short and said to be, and the host is never asked. A
// version the cache never held is not read at all.
func TestReadCachedReadsOnlyWhatTheCacheHolds(t *testing.T) {
	t.Parallel()
	data := make([]byte, 8<<20)
	for i := range data {
		data[i] = byte(i * 7)
	}
	host := &fileSource{data: data}
	s := newService(t, host, "ffprobe", nil)
	version := library.Version{ID: accounts.ID{31}, URL: "https://93.184.216.34/episode.mkv"}
	src := s.OpenSource(version)
	if _, err := src.ReadAt(t.Context(), make([]byte, 3<<20), 0); err != nil {
		t.Fatal(err)
	}
	src.Release()
	asked := host.count.Load()

	get := func(ctx context.Context, input, ranges string) []byte {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, input, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Range", ranges)
		response, err := http.DefaultClient.Do(credentialed(request))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		// A body cut short ends in an error after its bytes.
		body, _ := io.ReadAll(response.Body)
		return body
	}
	var opening, within []byte
	cut, err := s.ReadCached(t.Context(), version, func(ctx context.Context, input string, _ []string) error {
		within = get(ctx, input, "bytes=1000-1999")
		opening = get(ctx, input, "bytes=0-")
		return nil
	})
	if err != nil || !cut {
		t.Fatalf("cut %v, %v", cut, err)
	}
	if !bytes.Equal(within, data[1000:2000]) || !bytes.Equal(opening, data[:3<<20]) {
		t.Errorf("read %d bytes within the opening, %d from the start", len(within), len(opening))
	}
	if after := host.count.Load(); after != asked {
		t.Errorf("%d requests to the host", after-asked)
	}

	// An opening read ahead is cached up to where it was asked to stop,
	// and no further.
	ahead := library.Version{ID: accounts.ID{33}, URL: "https://93.184.216.34/next.mkv"}
	if _, err := s.ReadOpening(t.Context(), ahead, 5<<20, source.Preloading{}); err != nil {
		t.Fatal(err)
	}
	cached, ok := s.CachedSource(ahead)
	if !ok {
		t.Fatal("the opening read is not cached")
	}
	if got, err := cached.Fetch(t.Context(), 0, 5<<20); err != nil || !bytes.Equal(got, data[:5<<20]) {
		t.Errorf("the opening: %d bytes, %v", len(got), err)
	}
	if _, err := cached.Fetch(t.Context(), 6<<20, 10); !errors.Is(err, source.ErrNotCached) {
		t.Errorf("past the opening: %v", err)
	}

	never := library.Version{ID: accounts.ID{32}, URL: "https://93.184.216.34/other.mkv"}
	read := false
	cut, err = s.ReadCached(t.Context(), never, func(context.Context, string, []string) error {
		read = true
		return nil
	})
	if !cut || !errors.Is(err, source.ErrNotCached) || read {
		t.Errorf("a version never cached: cut %v, %v, read %v", cut, err, read)
	}
}
