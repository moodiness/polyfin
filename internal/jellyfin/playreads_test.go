package jellyfin

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// Ordering, naming, tracks, downloads and chapters share the details
// request's read. A missing analysis can appear before the next request.
func TestItemDetailsReadAnalysesOncePerOpening(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, 58} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			db, c := countedPool(t, migrated.New(t))
			s := newServerFromPool(t, db, 10, "ffprobe-not-installed", "ffmpeg-not-installed", nil, nil)
			p := manyOn(t, s, manyVersionsAddon(t, n, nil))
			p.setting(t, func(settings *accounts.Settings) {
				settings.PrepareAhead = false
				settings.VersionNames = "short"
				settings.VersionOrder = []string{"size-small"}
			})
			details := func() MediaSourceInfo {
				t.Helper()
				c.reset()
				var dto BaseItemDto
				if code := p.get(t, "/Items/"+p.movie, p.token, &dto); code != http.StatusOK || dto.MediaSources == nil || len(*dto.MediaSources) != n {
					t.Fatalf("details: %d, sources %v", code, dto.MediaSources)
				}
				if reads := sentWith(c, "FROM media_analyses WHERE"); reads != 1 {
					t.Errorf("%d reads of media analyses, want one\n%s", reads, c.mostSent(12))
				}
				if reads := sentWith(c, "key, data FROM items WHERE id"); reads != 1 {
					t.Errorf("%d title reads on one opening, want one\n%s", reads, c.mostSent(12))
				}
				return (*dto.MediaSources)[0]
			}
			if first := details(); first.Id != p.movie || len(first.MediaStreams) != 0 {
				t.Fatalf("before analysis: %+v", first)
			}
			p.analyzed(t, p.versions[0], "h264-aac-mp4")
			if first := details(); first.Id != p.movie || len(first.MediaStreams) < 2 || first.MediaStreams[0].Codec != "h264" {
				t.Fatalf("after analysis: %s, tracks %+v", first.Id, first.MediaStreams)
			}
		})
	}
}

// A title and its hinted subtitle search share the reads of one request.
// A second playback, even on the same device, must read its own files.
func TestPlaybackReadsTheTitleAndLocalSubtitlesOnce(t *testing.T) {
	t.Parallel()
	p := playing(t)
	s, c := restartCounting(t, p.testServer, nil)
	body := map[string]any{"DeviceProfile": p.profile(t, "jellyfin-web-chrome"), "MediaSourceId": p.versions[1].ID.String(), "StartTimeTicks": ticks(time.Minute)}
	for range 2 {
		c.reset()
		answer := s.playbackInfo(t, "tv", p.token, p.movie, body)
		if len(answer.MediaSources) == 0 || answer.ErrorCode != "" {
			t.Fatalf("play: %+v", answer)
		}
		if titles, files := sentWith(c, "key, data FROM items WHERE id"), sentWith(c, "FROM uploaded_subtitles WHERE item_id"); titles != 1 || files != 1 {
			t.Fatalf("%d title reads, %d subtitle reads\n%s", titles, files, c.mostSent(12))
		}
	}
}

func TestPlayListsCheckEachViewAndItsSubtitleAddons(t *testing.T) {
	t.Parallel()
	p := playing(t)
	id, _ := accounts.ParseID(p.movie)
	lists, err := p.library.ListsToPlay(t.Context(), p.user, id)
	if err != nil || !lists.WantsHints {
		t.Fatalf("subtitle addon: %v, %v", lists.WantsHints, err)
	}
	kid := p.user
	kid.BlockedGenres = []string{"drama"}
	if _, err := p.library.ListsToPlay(t.Context(), kid, id); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("after blocking the genre: %v", err)
	}
	noSubs := manyOn(t, newTestServer(t, 10), manyVersionsAddon(t, 1, nil))
	id, _ = accounts.ParseID(noSubs.movie)
	if lists, err := noSubs.library.ListsToPlay(t.Context(), noSubs.user, id); err != nil || lists.WantsHints {
		t.Fatalf("without a subtitle addon: %v, %v", lists.WantsHints, err)
	}
}
