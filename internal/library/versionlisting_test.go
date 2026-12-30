package library

import (
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// Renewed links can have identical labels and a new user, headers or
// service state. Even the slices that describe the labels belong to the
// current answer.
func TestReopeningReadsTheCurrentStreamAndOwner(t *testing.T) {
	t.Parallel()
	s := New(nil, nil, nil, slog.Default(), accounts.DefaultSettings)
	title := target{item: accounts.ID{1}, name: "Example", kind: KindMovie, year: 2008}
	source := streamSource{installed: installed{addon: addons.Addon{ID: accounts.ID{2}}}}
	stream := stremio.Stream{
		Name: "1080p", Description: "VFF · ENG · 👤 25\nSubtitles: German",
		URL: "https://files.example/old", BehaviorHints: stremio.StreamBehavior{Filename: "Example.2008.HDCAM.DDP5.1.HEVC.mkv", VideoSize: 455},
	}
	list := func() Version {
		t.Helper()
		got := s.buildVersions(title, []streamSource{source}, [][]stremio.Stream{{stream}}, false, choiceSet{}, false, nil)
		if len(got) != 1 {
			t.Fatalf("got %d versions, want one", len(got))
		}
		return got[0]
	}
	original, second := list(), list()
	if original.Seeders != 25 || original.Height != 1080 {
		t.Fatalf("seeders %d, height %d", original.Seeders, original.Height)
	}
	slicesOf := func(l Labels) [][]string {
		return [][]string{l.Languages, l.SubtitleLanguages, l.Regions, l.Releases, l.AudioCodecs}
	}
	for _, field := range slicesOf(second.Labels) {
		if len(field) == 0 {
			t.Fatalf("incomplete test labels: %+v", second.Labels)
		}
		field[0] = "changed"
	}
	ready := true
	source.owner = accounts.ID{3}
	stream.URL = "https://files.example/new"
	stream.BehaviorHints.ProxyHeaders = &stremio.ProxyHeaders{Request: map[string]string{"Origin": "https://new.example"}}
	stream.Data.Torrent.Seeders, stream.Data.Service.Cached = 34, &ready
	got := list()
	if got.owner != source.owner || got.ID == original.ID || got.URL != stream.URL || got.Headers["Origin"] != "https://new.example" ||
		got.Seeders != 34 || got.Cached == nil || !*got.Cached {
		t.Fatalf("wrong owner, link or availability on reopening: %s %s %d", got.owner, got.URL, got.Seeders)
	}
	if !reflect.DeepEqual(got.Labels, original.Labels) || s.parsedLabels.Len() != 1 {
		t.Fatalf("label reuse crossed answers: %+v", got.Labels)
	}
	for _, field := range slicesOf(got.Labels) {
		if slices.Contains(field, "changed") {
			t.Fatalf("a previous caller changed the labels: %+v", got.Labels)
		}
	}
	// A new label for that same file changes what it says.
	stream.Name = "2160p"
	if next := list(); next.ID != got.ID || next.Height != 2160 {
		t.Fatalf("renamed version %s, height %d", next.ID, next.Height)
	}
}

func TestReopeningReadsLabelsForThisEpisode(t *testing.T) {
	t.Parallel()
	s := New(nil, nil, nil, slog.Default(), accounts.DefaultSettings)
	title := target{name: "Some Show", season: 1, episode: 2, videoName: "The Cam"}
	addon := addons.Addon{ID: accounts.ID{1}}
	stream := stremio.Stream{Title: "Some.Show.S01E02.The.Cam.1080p.mkv"}
	if got := s.streamLabels(title, addon, stream).labels; got.Elsewhere != "" || len(got.Releases) != 0 {
		t.Fatalf("episode's own name: %+v", got)
	}
	title.episode = 3
	if got := s.streamLabels(title, addon, stream).labels; got.Elsewhere != "S01E02" {
		t.Fatalf("other episode: %+v", got)
	}
	addon.Kind = addons.KindLocal
	if got := s.streamLabels(title, addon, stream).labels; got.Elsewhere != "" {
		t.Fatalf("local numbering: %+v", got)
	}
	title.videoName = "Pilot"
	if got := s.streamLabels(title, addon, stream).labels; !slices.Equal(got.Releases, []string{"cam"}) {
		t.Fatalf("changed episode name: %+v", got)
	}
}

func TestRememberedLabelsCountTheirTextAndExpire(t *testing.T) {
	t.Parallel()
	s := New(nil, nil, nil, slog.Default(), accounts.DefaultSettings)
	now := time.Now()
	s.SetClock(func() time.Time { return now })
	text := strings.Repeat("x", 4096)
	value := s.streamLabels(target{}, addons.Addon{}, stremio.Stream{Title: text})
	if n := s.parsedLabels.Bytes(); n < len(text) || n > 4<<20 {
		t.Fatalf("%d bytes kept for %d bytes of text", n, len(text))
	}
	// Each key holds the same amount of text. The byte limit must
	// evict entries before reaching the limit on their number.
	for i := 1; i <= 1024; i++ {
		s.parsedLabels.Put(labelInput{episode: i, text: [4]string{"", text}}, value)
	}
	if n, size := s.parsedLabels.Len(), s.parsedLabels.Bytes(); n == 0 || n >= 1024 || size > 4<<20 {
		t.Fatalf("%d entries in %d bytes, want fewer than 1024 in 4 MiB", n, size)
	}
	now = now.Add(5*time.Minute + time.Second)
	s.parsedLabels.DropExpired()
	if s.parsedLabels.Len() != 0 || s.parsedLabels.Bytes() != 0 {
		t.Fatal("expired labels still kept")
	}
}

// An app reopens a title or asks for playback with the same addon lists.
// Include both the labels and the work to remember links for playback.
func BenchmarkReopenVersions(b *testing.B) {
	for _, count := range []int{1, 58, 200} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			s := New(nil, nil, nil, slog.Default(), accounts.DefaultSettings)
			title := target{item: accounts.ID{1}, name: "Example", kind: KindMovie, year: 2008}
			sources := []streamSource{{installed: installed{addon: addons.Addon{ID: accounts.ID{2}}}, contentType: "movie", id: "tt1234"}}
			streams := make([]stremio.Stream, count)
			for i := range streams {
				file := fmt.Sprintf("Example.2008.1080p.WEB-DL.DDP5.1.HEVC.%d.mkv", i)
				streams[i] = stremio.Stream{
					Name: "1080p", Description: "WEB-DL · HEVC · DDP 5.1 · ENG ITA · 👤 25",
					URL: "https://files.example/" + file, BehaviorHints: stremio.StreamBehavior{Filename: file, VideoSize: 1_500_000_000},
				}
			}
			lists := [][]stremio.Stream{streams}
			s.buildVersions(title, sources, lists, false, choiceSet{}, false, nil)
			b.ReportAllocs()
			for b.Loop() {
				if got := s.buildVersions(title, sources, lists, false, choiceSet{}, false, nil); len(got) != count {
					b.Fatalf("listed %d of %d files", len(got), count)
				}
			}
		})
	}
}
