package jellyfin

import (
	"errors"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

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
