package audiosegments

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/mediasegments"
)

// testSeason is the season of the streamed episodes of the tests.
var testSeason = accounts.ID{0x5e}

func TestListenQueuesEachVersionOnlyOnce(t *testing.T) {
	t.Parallel()
	s := &Service{
		Options: Options{Settings: func() accounts.Settings { return accounts.Settings{SkipButtons: true, StreamIntros: true} }},
		streams: make(chan []Stream, 1), listening: map[accounts.ID]bool{},
	}
	first := Stream{Version: accounts.ID{1}, Duration: time.Hour, Size: 100}
	second := Stream{Version: accounts.ID{2}, Duration: time.Hour, Size: 200}
	s.Listen(first, first)
	s.Listen(second) // No room. It must still be possible to queue it later.
	if len(s.streams) != 1 || s.listening[second.Version] {
		t.Fatal("a full queue lost track of which versions are waiting")
	}
	if batch := <-s.streams; len(batch) != 1 || batch[0].Version != first.Version {
		t.Fatalf("queued %d entries for the same version", len(batch))
	}
	s.Listen(first, second, second)
	select {
	case batch := <-s.streams:
		if len(batch) != 1 || batch[0].Version != second.Version {
			t.Fatalf("queued %d entries, want the second version alone", len(batch))
		}
	default:
		t.Fatal("the second version could not be queued")
	}
}

// The streamed episodes of the tests last streamLength, in 8 kHz PCM, the
// rate of the fingerprints, so that they are quick to make and to hear:
// their first and last quarters, 40 seconds, hold their tune, an intro or
// credits, which lasts tuneLength. Lossy audio is the local episodes'
// tests' and the Jellyfin API's.
const (
	streamLength = 160 * time.Second
	tuneLength   = 25 * time.Second
)

// makeTune writes, in dir, a tune lasting tuneLength named name: two
// melodies over a soft noise, the intro's or, with credits, others.
func makeTune(t *testing.T, ffmpeg, dir, name string, credits bool) string {
	t.Helper()
	melodies := "0.3*sin(2*PI*t*(330+110*floor(mod(t*2,5))))+0.2*sin(2*PI*t*(523+130*floor(mod(t*3,4))))"
	if credits {
		melodies = "0.35*sin(2*PI*t*(220+55*floor(mod(t*1.5,6))))+0.15*sin(2*PI*t*(660+90*floor(mod(t*2.5,3))))"
	}
	file := filepath.Join(dir, name)
	run(t, ffmpeg, "-f", "lavfi", "-i", fmt.Sprintf("aevalsrc='%s':s=8000:d=%s", melodies, seconds(tuneLength)),
		"-f", "lavfi", "-i", fmt.Sprintf("anoisesrc=color=pink:seed=7:a=0.1:d=%s:r=8000", seconds(tuneLength)),
		"-filter_complex", "[0][1]amix=inputs=2:normalize=0", file)
	return file
}

// placed is a file of audio lasting length placed at a time of an
// episode.
type placed struct {
	file       string
	at, length time.Duration
}

// streamEpisode writes, in dir, an episode named name lasting length: noise
// made from seed, but for parts, in their order.
func streamEpisode(t *testing.T, ffmpeg, dir, name string, length time.Duration, seed int, parts ...placed) string {
	t.Helper()
	var args []string
	inputs := 0
	noise := func(d time.Duration) {
		if d > 0 {
			args = append(args, "-f", "lavfi", "-i", fmt.Sprintf("anoisesrc=color=pink:seed=%d:a=0.2:d=%s:r=8000", seed*10+inputs, seconds(d)))
			inputs++
		}
	}
	at := time.Duration(0)
	for _, part := range parts {
		noise(part.at - at)
		args = append(args, "-i", part.file)
		inputs++
		at = part.at + part.length
	}
	noise(length - at)
	var labels strings.Builder
	for i := range inputs {
		fmt.Fprintf(&labels, "[%d]", i)
	}
	file := filepath.Join(dir, name)
	run(t, ffmpeg, append(args, "-filter_complex", fmt.Sprintf("%sconcat=n=%d:v=0:a=1", labels.String(), inputs), "-c:a", "pcm_s16le", file)...)
	return file
}

// streamOf is the stream of the version n of the file at path, of episode
// number, read whole from the disk as if the source cache held all of it.
// Its size tells it apart from the other versions', as the sizes of real
// episodes' files do, which those of these short files may not, and is
// over 4 GiB, as many episodes' files are. It is not analyzed, so that
// only its start is listened to.
func streamOf(t *testing.T, s *Service, path string, n, number int) Stream {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	length, err := duration(t.Context(), s.FFprobe, path)
	if err != nil {
		t.Fatal(err)
	}
	return Stream{Version: accounts.ID{0x51, byte(n)}, Size: 5<<30 + info.Size() + int64(n)<<24, Episode: accounts.ID{0xe0, byte(number)},
		Season: testSeason, Number: number, Duration: length, Again: true,
		Read: func(ctx context.Context, read func(context.Context, string, []string) error) (bool, error) {
			return false, read(ctx, path, media.Opens(path, media.File))
		}}
}

// introStreams writes the episodes of a season sharing an intro from the
// times given, and returns their streams, the versions 1, 2…
func introStreams(t *testing.T, s *Service, starts ...time.Duration) []Stream {
	t.Helper()
	dir := t.TempDir()
	intro := makeTune(t, s.FFmpeg, dir, "intro.wav", false)
	var streams []Stream
	for i, at := range starts {
		path := streamEpisode(t, s.FFmpeg, dir, fmt.Sprintf("S01E0%d.mka", i+1), streamLength, i+1, placed{intro, at, tuneLength})
		streams = append(streams, streamOf(t, s, path, i+1, i+1))
	}
	return streams
}

// cutAt makes a stream's cache hold its file up to a share of it only: it
// reads a copy cut there, and says it met bytes the cache does not hold.
func cutAt(t *testing.T, stream Stream, path string, share float64) Stream {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cut := filepath.Join(t.TempDir(), "cut-"+filepath.Base(path))
	if err := os.WriteFile(cut, data[:int(float64(len(data))*share)], 0o600); err != nil {
		t.Fatal(err)
	}
	stream.Read = func(ctx context.Context, read func(context.Context, string, []string) error) (bool, error) {
		_ = read(ctx, cut, media.Opens(cut, media.File))
		return true, nil
	}
	return stream
}

// listenAll listens to streams in turn, as the background does.
func listenAll(t *testing.T, s *Service, streams ...Stream) {
	t.Helper()
	for _, stream := range streams {
		if err := s.listenTo(t.Context(), stream); err != nil {
			t.Fatal(err)
		}
	}
}

// checkStream checks the segment of type kind found in a stream runs from
// at for length, to the second; none for at below 0.
func checkStream(t *testing.T, s *Service, name string, stream Stream, kind mediasegments.Type, at, length time.Duration) {
	t.Helper()
	found := slices.DeleteFunc(s.StreamSegments(t.Context(), stream.Version, stream.Size), func(segment mediasegments.Segment) bool {
		return segment.Type != kind
	})
	switch {
	case at < 0 && len(found) > 0:
		t.Errorf("%s: %s %v", name, kind, found)
	case at < 0:
	case len(found) != 1:
		t.Errorf("%s: %v, want one %s at %v", name, found, kind, at)
	case (found[0].Start-at).Abs() > time.Second/2 || (found[0].End-at-length).Abs() > time.Second/2:
		t.Errorf("%s: %s %v to %v, want %v to %v", name, kind, found[0].Start, found[0].End, at, at+length)
	}
}

// A streamed episode is given the intro it shares with two other episodes
// of its season at least, to the second, wherever it is in each: after
// two episodes, none has one; after the third, all three do, and so does
// a fourth. An episode sharing nothing gets none.
func TestStreamedEpisodesAgreeOnTheirIntro(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, &season{})
	starts := []time.Duration{2 * time.Second, 6500 * time.Millisecond, 11750 * time.Millisecond, 4 * time.Second}
	streams := introStreams(t, s, starts...)
	unrelated := streamOf(t, s, streamEpisode(t, s.FFmpeg, t.TempDir(), "S01E05.mka", streamLength, 5), 5, 5)

	listenAll(t, s, streams[0], streams[1])
	for i := range 2 {
		checkStream(t, s, fmt.Sprintf("episode %d of 2", i+1), streams[i], mediasegments.Intro, -1, 0)
	}
	listenAll(t, s, streams[2], unrelated, streams[3])
	for i, at := range starts {
		checkStream(t, s, fmt.Sprintf("episode %d", i+1), streams[i], mediasegments.Intro, at, tuneLength)
	}
	checkStream(t, s, "the unrelated episode", unrelated, mediasegments.Intro, -1, 0)
}

// A recap two streamed episodes share, longer than their intro, is not
// taken for their intro: the other episodes agree on the intro, which
// each of the two is given.
func TestARecapTwoStreamedEpisodesShareIsNoIntro(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, &season{})
	dir := t.TempDir()
	intro := makeTune(t, s.FFmpeg, dir, "intro.wav", false)
	const recapLength = 28 * time.Second
	recap := filepath.Join(dir, "recap.wav")
	run(t, s.FFmpeg, "-f", "lavfi", "-i", fmt.Sprintf("anoisesrc=color=brown:seed=42:a=0.3:d=%s:r=8000", seconds(recapLength)), recap)
	// Episodes of 4 minutes hold the recap and the intro in their first
	// quarter.
	const length = 240 * time.Second
	plan := []struct {
		recaps bool
		at     time.Duration
	}{{false, 8 * time.Second}, {true, 31 * time.Second}, {true, 33 * time.Second}, {false, 12 * time.Second}}
	var streams []Stream
	for i, p := range plan {
		parts := []placed{{intro, p.at, tuneLength}}
		if p.recaps {
			parts = append([]placed{{recap, 0, recapLength}}, parts...)
		}
		path := streamEpisode(t, s.FFmpeg, dir, fmt.Sprintf("S01E0%d.mka", i+1), length, i+1, parts...)
		streams = append(streams, streamOf(t, s, path, i+1, i+1))
	}

	listenAll(t, s, streams...)
	for i, p := range plan {
		checkStream(t, s, fmt.Sprintf("episode %d", i+1), streams[i], mediasegments.Intro, p.at, tuneLength)
	}
}

// Streamed episodes ending with the same credits are given them, to the
// second, ending where the credits end, once analyzed: the end of one not
// analyzed yet, whose length is only as listed, is not listened to.
func TestStreamedEpisodesAgreeOnTheirCredits(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, &season{})
	dir := t.TempDir()
	credits := makeTune(t, s.FFmpeg, dir, "credits.wav", true)
	scenes := []time.Duration{0, 10 * time.Second, 5 * time.Second, 8 * time.Second}
	var streams []Stream
	for i, scene := range scenes {
		path := streamEpisode(t, s.FFmpeg, dir, fmt.Sprintf("S01E0%d.mka", i+1), streamLength, i+1,
			placed{credits, streamLength - tuneLength - scene, tuneLength})
		streams = append(streams, streamOf(t, s, path, i+1, i+1))
		streams[i].Analyzed = i < 3
	}

	listenAll(t, s, streams...)
	for i, scene := range scenes[:3] {
		checkStream(t, s, fmt.Sprintf("episode %d", i+1), streams[i], mediasegments.Outro, streamLength-tuneLength-scene, tuneLength)
	}
	checkStream(t, s, "the episode not analyzed", streams[3], mediasegments.Outro, -1, 0)
}

// A part the cache holds only some of is heard as far as it goes: an
// intro within it is found, and the part is read again whole once a play
// brought the rest into the cache. Too little of it is not kept.
func TestStreamedPartsCutShortAreHeardAsFarAsTheyGo(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, &season{})
	starts := []time.Duration{2 * time.Second, 6500 * time.Millisecond, 4500 * time.Millisecond}
	dir := t.TempDir()
	intro := makeTune(t, s.FFmpeg, dir, "intro.wav", false)
	var paths []string
	var streams []Stream
	for i, at := range starts {
		paths = append(paths, streamEpisode(t, s.FFmpeg, dir, fmt.Sprintf("S01E0%d.mka", i+1), streamLength, i+1, placed{intro, at, tuneLength}))
		streams = append(streams, streamOf(t, s, paths[i], i+1, i+1))
	}
	kept := func(stream Stream) (heard time.Duration, whole, found bool) {
		t.Helper()
		heard, whole, found, err := s.heardOf(t.Context(), stream.Version, intros.part)
		if err != nil {
			t.Fatal(err)
		}
		return heard, whole, found
	}

	// 5% of the file is 8 seconds: too little to keep.
	listenAll(t, s, streams[0], streams[1], cutAt(t, streams[2], paths[2], 0.05))
	if _, _, found := kept(streams[2]); found {
		t.Fatal("8 seconds of an opening were kept")
	}
	// 24% of it is about 38 seconds, past the intro but short of the
	// first quarter's 40.
	listenAll(t, s, cutAt(t, streams[2], paths[2], 0.24))
	if heard, whole, found := kept(streams[2]); !found || whole || heard >= 40*time.Second {
		t.Fatalf("the opening cut short: kept %v, whole %v, %v heard", found, whole, heard)
	}
	for i, at := range starts {
		checkStream(t, s, fmt.Sprintf("episode %d", i+1), streams[i], mediasegments.Intro, at, tuneLength)
	}
	listenAll(t, s, streams[2])
	if _, whole, _ := kept(streams[2]); !whole {
		t.Error("the opening read again whole is kept cut short")
	}
	checkStream(t, s, "episode 3 read again", streams[2], mediasegments.Intro, starts[2], tuneLength)
}

// Two versions of different episodes of the same size, as the same file
// listed for two episodes, are not compared with each other, as they
// share all their audio, and count once for a third episode sharing their
// intro: with a single other file to agree with, none is given one.
func TestStreamsOfTheSameSizeAreNotCompared(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, &season{})
	streams := introStreams(t, s, 2*time.Second, 11750*time.Millisecond)
	same := streams[0]
	same.Version, same.Episode, same.Number = accounts.ID{0x51, 9}, accounts.ID{0xe0, 9}, 9

	listenAll(t, s, streams[0], same, streams[1])
	for i, stream := range []Stream{streams[0], same, streams[1]} {
		checkStream(t, s, fmt.Sprintf("version %d", i+1), stream, mediasegments.Intro, -1, 0)
	}
}

// The intros found in streamed episodes are given only while the skip
// buttons and the search in streamed episodes' audio are both on, and
// nothing is listened to while either is off.
func TestSettingsTurnStreamIntrosOff(t *testing.T) {
	t.Parallel()
	s, current := newService(t, &season{})
	streams := introStreams(t, s, 2*time.Second, 6500*time.Millisecond, 11750*time.Millisecond)
	listenAll(t, s, streams...)

	current.set(func(s *accounts.Settings) { s.StreamIntros = false })
	checkStream(t, s, "searched off", streams[0], mediasegments.Intro, -1, 0)
	s.Listen(streams[0])
	if len(s.streams) != 0 {
		t.Error("a stream was queued with the search off")
	}
	current.set(func(s *accounts.Settings) { s.StreamIntros, s.SkipButtons = true, false })
	checkStream(t, s, "skip buttons off", streams[0], mediasegments.Intro, -1, 0)
	current.set(func(s *accounts.Settings) { s.SkipButtons = true })
	checkStream(t, s, "both on", streams[0], mediasegments.Intro, 2*time.Second, tuneLength)
}

// The opening of an episode is read ahead to where the intros found in its
// season end, a minute more, within its first quarter; before any is
// found, its first 5 minutes while fewer than 5 of the season's episodes
// were heard, then none. An episode whose opening was heard whole reads
// nothing ahead.
func TestOpeningsAreReadAheadToTheSeasonsIntros(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, &season{})
	ctx := t.Context()
	stream := Stream{Version: accounts.ID{0x61}, Size: 1 << 30, Episode: accounts.ID{0xe1}, Season: testSeason, Number: 9,
		Duration: 44 * time.Minute, Analyzed: true}
	ahead := func(want time.Duration) {
		t.Helper()
		got, ok, err := s.ahead(ctx, stream)
		switch {
		case err != nil:
			t.Fatal(err)
		case want < 0 && ok:
			t.Errorf("read ahead to %v, want nothing", got)
		case want >= 0 && (!ok || got != want):
			t.Errorf("read ahead to %v (%v), want %v", got, ok, want)
		}
	}
	print := func(version byte, episode byte, complete bool) {
		t.Helper()
		if _, err := s.DB.Exec(ctx, `INSERT INTO stream_fingerprints (version, part, size, season, episode, number, start_ms, complete, frames)
			VALUES ($1, 'start', 1000, $2, $3, 1, 0, $4, '\x00000000')`, accounts.ID{version}, testSeason, accounts.ID{episode}, complete); err != nil {
			t.Fatal(err)
		}
	}

	ahead(maxAhead)
	for episode := range byte(learning) {
		print(0x70+episode, 0x80+episode, false)
	}
	ahead(-1)
	for i, end := range []int64{95_000, 130_000} {
		if _, err := s.DB.Exec(ctx, `INSERT INTO stream_segments (version, type, size, season, start_ms, end_ms) VALUES ($1, 'Intro', 1000, $2, 1000, $3)`,
			accounts.ID{0x70 + byte(i)}, testSeason, end); err != nil {
			t.Fatal(err)
		}
	}
	ahead(130*time.Second + aheadMargin)
	stream.Duration = 12 * time.Minute
	ahead(3 * time.Minute)
	print(stream.Version[0], stream.Episode[0], true)
	ahead(-1)
}

// A stretch is agreed on when two other episodes at least share it at
// the same place: from the later of their middle starts to the earlier of
// their middle ends, what a single episode shares beside it left out.
func TestAgreedStretches(t *testing.T) {
	t.Parallel()
	s := func(start, end float64) span {
		return span{time.Duration(start * float64(time.Second)), time.Duration(end * float64(time.Second))}
	}
	for _, c := range []struct {
		name      string
		stretches []span
		want      span
		ok        bool
	}{
		{"none", nil, span{}, false},
		{"one episode", []span{s(10, 50)}, span{}, false},
		{"two apart", []span{s(10, 50), s(100, 140)}, span{}, false},
		{"two agreeing", []span{s(10, 50), s(10.5, 50.5)}, s(10.5, 50), true},
		{"a recap beside them", []span{s(0, 55), s(60, 100), s(60.2, 100.1)}, s(60.2, 100), true},
		{"a longer stretch around them", []span{s(30, 100), s(60, 100), s(60.4, 100), s(60.2, 99.8)}, s(60.2, 100), true},
		{"half overlapping", []span{s(10, 50), s(30, 70)}, s(30, 50), true},
		{"less than half overlapping", []span{s(10, 50), s(36, 76)}, span{}, false},
		{"agreeing on too little", []span{s(10, 38), s(24, 52)}, span{}, false},
	} {
		got, ok := agreed(slices.Clone(c.stretches), shortestIntro)
		if ok != c.ok || got != c.want {
			t.Errorf("%s: %v %v, want %v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}
