package localfiles

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/media"
)

// The videos of one folder that name the parts of one movie, as Jellyfin
// stacks them, are one file of all their sizes, modified when the last of
// them was; videos that only look like parts stay as they are.
func TestPartsOfAMovieAreOneFile(t *testing.T) {
	t.Parallel()
	at := func(minute int) time.Time { return time.Date(2026, 1, 1, 0, minute, 0, 0, time.UTC) }
	files := map[string]found{
		"Green Card (1990)/Green Card (1990) part1.avi": {size: 700, modified: at(3)},
		"Green Card (1990)/Green Card (1990) part2.avi": {size: 600, modified: at(5)},
		"Movies/Night-cd1.mkv":                          {size: 10, modified: at(1)},
		"Movies/night-CD2.MKV":                          {size: 20, modified: at(1)},
		"Movies/Night-cd3.mkv":                          {size: 30, modified: at(2)},
		"Lettered (2001)/Lettered (2001) [Part A].mp4":  {size: 1, modified: at(1)},
		"Lettered (2001)/Lettered (2001) [Part B].mp4":  {size: 2, modified: at(1)},
		"Glued (2002)/Glued (2002)cd1.avi":              {size: 1, modified: at(1)},
		"Glued (2002)/Glued (2002)cd2.avi":              {size: 1, modified: at(1)},
		"Old Rip (1999)/CD1.avi":                        {size: 5, modified: at(1)},
		"Old Rip (1999)/CD2.avi":                        {size: 5, modified: at(1)},
		// Each a movie of its own, or parts not all there.
		"Dune Part 1 (2021).mkv":                 {size: 1, modified: at(1)},
		"Dune Part 2 (2024).mkv":                 {size: 1, modified: at(1)},
		"Rampart1.mkv":                           {size: 1, modified: at(1)},
		"Rampart2.mkv":                           {size: 1, modified: at(1)},
		"Gap (2003)/Gap (2003) cd1.avi":          {size: 1, modified: at(1)},
		"Gap (2003)/Gap (2003) cd3.avi":          {size: 1, modified: at(1)},
		"Mixed (2004)/Mixed (2004) cd1.avi":      {size: 1, modified: at(1)},
		"Mixed (2004)/Mixed (2004) part2.avi":    {size: 1, modified: at(1)},
		"Formats (2005)/Formats (2005) cd1.avi":  {size: 1, modified: at(1)},
		"Formats (2005)/Formats (2005) cd2.mkv":  {size: 1, modified: at(1)},
		"Twice (2006)/Twice (2006) cd1.avi":      {size: 1, modified: at(1)},
		"Twice (2006)/Twice (2006) CD1.avi":      {size: 1, modified: at(1)},
		"Twice (2006)/Twice (2006) cd2.avi":      {size: 1, modified: at(1)},
		"Sequel (2007)/Sequel (2007) Part 2.mkv": {size: 1, modified: at(1)},
		"Linked (2008) cd1.strm":                 {size: 1, modified: at(1)},
		"Linked (2008) cd2.strm":                 {size: 1, modified: at(1)},
	}
	want := maps.Clone(files)
	for _, parts := range [][]string{
		{"Green Card (1990)/Green Card (1990) part1.avi", "Green Card (1990)/Green Card (1990) part2.avi"},
		{"Movies/Night-cd1.mkv", "Movies/night-CD2.MKV", "Movies/Night-cd3.mkv"},
		{"Lettered (2001)/Lettered (2001) [Part A].mp4", "Lettered (2001)/Lettered (2001) [Part B].mp4"},
		{"Glued (2002)/Glued (2002)cd1.avi", "Glued (2002)/Glued (2002)cd2.avi"},
		{"Old Rip (1999)/CD1.avi", "Old Rip (1999)/CD2.avi"},
	} {
		whole := found{parts: parts}
		for _, rel := range parts {
			whole.size += files[rel].size
			if files[rel].modified.After(whole.modified) {
				whole.modified = files[rel].modified
			}
			delete(want, rel)
		}
		want[parts[0]] = whole
	}
	stackParts(files)
	for rel, f := range files {
		if !sameFound(f, want[rel]) {
			t.Errorf("%s: %+v, want %+v", rel, f, want[rel])
		}
	}
	for rel := range want {
		if _, ok := files[rel]; !ok {
			t.Errorf("%s is missing", rel)
		}
	}
	// A movie in parts is named and matched without its marker.
	for rel, name := range map[string]string{
		"Green Card (1990)/Green Card (1990) part1.avi": "Green Card (1990)",
		"Lettered (2001)/Lettered (2001) [Part A].mp4":  "Lettered (2001)",
		"Old Rip (1999)/CD1.avi":                        "Old Rip (1999)",
	} {
		if got := partsStem(rel, "Shelf"); got != name {
			t.Errorf("the name of %s: %q", rel, got)
		}
		if got := readEntry(KindMovies, "Shelf", rel, files[rel]).title; got.title == "" || got.year == 0 {
			t.Errorf("what %s tells: %+v", rel, got)
		}
	}
}

// A movie in parts takes the NFO file and the images named after it,
// without its part marker, else those named after its first part, as
// Jellyfin names them, before its folder's own.
func TestTheSideFilesOfAMovieInParts(t *testing.T) {
	t.Parallel()
	night := []string{"Shared/Night-cd1.mkv", "Shared/Night-cd2.mkv"}
	dusk := []string{"Shared/Dusk-cd1.mkv", "Shared/Dusk-cd2.mkv"}
	entries := map[string]entry{
		night[0]:                {path: night[0], unit: night[0], title: name{title: "Night"}, file: found{parts: night}},
		dusk[0]:                 {path: dusk[0], unit: dusk[0], title: name{title: "Dusk"}, file: found{parts: dusk}},
		"Shared/Day (2001).mkv": {path: "Shared/Day (2001).mkv", unit: "Shared/Day (2001).mkv", title: name{title: "Day", year: 2001}},
	}
	sides := map[string]found{"Shared/Night.nfo": {size: 1}, "Shared/Night-cd1.nfo": {size: 1}, "Shared/Dusk-cd1.nfo": {size: 1}}
	if got := unitNFOs(KindMovies, entries, sides); !maps.Equal(got, map[string]string{night[0]: "Shared/Night.nfo",
		dusk[0]: "Shared/Dusk-cd1.nfo", "Shared/Day (2001).mkv": ""}) {
		t.Errorf("NFO files: %v", got)
	}

	own := "Own (2003)/Own (2003) part1.avi"
	files := []imagedFile{
		{path: night[0], unit: night[0], title: "tt1", parts: true},
		{path: "Shared/Day (2001).mkv", unit: "Shared/Day (2001).mkv", title: "tt2"},
		{path: own, unit: own, title: "tt3", parts: true},
	}
	images := sideImagesOf("Shared/Night-poster.jpg", "Shared/Night-cd1-poster.jpg", "Shared/Night-cd1-fanart.jpg", "Shared/poster.jpg",
		"Own (2003)/poster.jpg", "Own (2003)/fanart.jpg", "Own (2003)/Own (2003) part1-fanart.jpg")
	want := map[artworkKey]string{
		{night[0], -1, imagePrimary, ""}:  "Shared/Night-poster.jpg",
		{night[0], -1, imageBackdrop, ""}: "Shared/Night-cd1-fanart.jpg",
		{own, -1, imagePrimary, ""}:       "Own (2003)/poster.jpg",
		{own, -1, imageBackdrop, ""}:      "Own (2003)/Own (2003) part1-fanart.jpg",
	}
	if got := chooseArtwork(KindMovies, "Movies", files, images); !maps.Equal(got, want) {
		t.Errorf("artwork: %v", got)
	}
}

// A part that is a symbolic link to a file of the folder whose name holds
// a line break, which would end its line in FFmpeg's list of the parts and
// have what follows read as more of the list, such as another file of the
// server to open, makes the movie's input fail rather than play.
func TestAPartLinkedToANameWithALineBreakIsRefused(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows names hold no line break")
	}
	ffmpeg, ffprobe := partsTools(t)
	e := newEnv(t)
	e.service.UseTools(ffprobe, ffmpeg)
	dir := t.TempDir()
	folder := filepath.Join(dir, "Nosferatu (1922)")
	movie(t, ffmpeg, filepath.Join(folder, "Nosferatu (1922) part1.mkv"), 3)
	// A video under no video's extension, which the scan does not list.
	named := filepath.Join(folder, "a\nfile 'file:other.mkv'\n#")
	movie(t, ffmpeg, filepath.Join(folder, "made.mkv"), 3)
	if err := os.Rename(filepath.Join(folder, "made.mkv"), named); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(named, filepath.Join(folder, "Nosferatu (1922) part2.mkv")); err != nil {
		t.Fatal(err)
	}
	addon, err := e.service.Add(t.Context(), NewFolder{Name: "Shelf", Path: dir, Kind: KindMovies})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(addon.ID)
	streams, err := e.service.Streams(t.Context(), addon.ID, "tt0013442")
	if err != nil || len(streams) != 1 || !strings.HasPrefix(streams[0].URL, "http://inputs.example/") {
		t.Fatalf("streams: %+v %v", streams, err)
	}
	if in, err := e.service.Input(t.Context(), strings.TrimPrefix(streams[0].URL, "http://inputs.example/")); !errors.Is(err, media.ErrLineBreak) {
		t.Errorf("input: %+v %v", in, err)
	}
}

// partsTools returns FFmpeg and the ffprobe beside it, named by
// POLYFIN_TEST_FFMPEG, with its extension on Windows, or skips the test.
func partsTools(t *testing.T) (ffmpeg, ffprobe string) {
	t.Helper()
	ffmpeg = os.Getenv("POLYFIN_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("POLYFIN_TEST_FFMPEG is not set")
	}
	return ffmpeg, filepath.Join(filepath.Dir(ffmpeg), "ffprobe"+filepath.Ext(ffmpeg))
}

// A movie in parts is one version, named after the movie and sized as its
// parts, with the subtitle files named after the movie: FFmpeg plays its
// parts one after the other from its input, as long as they all last, and
// seeks across them. Its keyframes are its parts' own, but an AVI file's,
// which has no index. A part added makes it longer; a part missing makes
// each part left a video of its own again.
func TestMoviesInPartsPlayAsOne(t *testing.T) {
	t.Parallel()
	ffmpeg, ffprobe := partsTools(t)
	e := newEnv(t)
	e.service.UseTools(ffprobe, ffmpeg)
	dir := t.TempDir()
	// An apostrophe, which FFmpeg's list of the parts quotes.
	folder := filepath.Join(dir, "Murnau's films")
	movie(t, ffmpeg, filepath.Join(folder, "Nosferatu (1922) part1.mkv"), 3)
	movie(t, ffmpeg, filepath.Join(folder, "Nosferatu (1922) part2.mkv"), 3)
	subtitle := []byte("1\n00:00:01,000 --> 00:00:02,000\nBonjour\n")
	for _, name := range []string{"Nosferatu (1922).fr.srt", "Nosferatu (1922) part1.en.srt"} {
		if err := os.WriteFile(filepath.Join(folder, name), subtitle, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	movie(t, ffmpeg, filepath.Join(dir, "The General (1926)", "The General (1926) cd1.avi"), 3)
	movie(t, ffmpeg, filepath.Join(dir, "The General (1926)", "The General (1926) cd2.avi"), 3)
	addon, err := e.service.Add(t.Context(), NewFolder{Name: "Shelf", Path: dir, Kind: KindMovies})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(addon.ID)
	nosferatu, general := "Murnau's films/Nosferatu (1922) part1.mkv", "The General (1926)/The General (1926) cd1.avi"
	if got := e.files(addon.ID); !maps.Equal(got, map[string]string{nosferatu: "tt0013442", general: "tt0017925"}) {
		t.Fatalf("files: %v", got)
	}
	size := func(names ...string) (total int64) {
		for _, name := range names {
			info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name)))
			if err != nil {
				t.Fatal(err)
			}
			total += info.Size()
		}
		return total
	}
	streams, err := e.service.Streams(t.Context(), addon.ID, "tt0013442")
	if err != nil || len(streams) != 1 || !strings.HasPrefix(streams[0].URL, "http://inputs.example/") ||
		streams[0].BehaviorHints.Filename != "Nosferatu (1922).mkv" ||
		int64(streams[0].BehaviorHints.VideoSize) != size(nosferatu, "Murnau's films/Nosferatu (1922) part2.mkv") {
		t.Fatalf("streams: %+v %v", streams, err)
	}
	if subtitles := streams[0].Subtitles; len(subtitles) != 1 || !strings.HasPrefix(subtitles[0].Lang, "fr") {
		t.Errorf("subtitles: %+v", subtitles)
	}
	key := strings.TrimPrefix(streams[0].URL, "http://inputs.example/")
	in, err := e.service.Input(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	probe := func(in []string, path string) float64 {
		t.Helper()
		out, err := exec.Command(ffprobe, append(append([]string{"-v", "error", "-show_entries", "format=duration", "-of", "default=nw=1:nk=1"},
			in...), "-i", path)...).CombinedOutput()
		seconds, parsed := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
		if err != nil || parsed != nil {
			t.Fatalf("ffprobe: %v: %s", err, out)
		}
		return seconds
	}
	if seconds := probe(in.Args(), in.Path); !about(time.Duration(seconds*float64(time.Second)), 6) {
		t.Errorf("the input plays %.3f s", seconds)
	}
	if out, err := exec.Command(ffmpeg, append(append([]string{"-v", "error", "-ss", "4.5"}, in.Args()...), "-i", in.Path,
		"-frames:v", "1", "-f", "null", "-")...).CombinedOutput(); err != nil {
		t.Errorf("a seek into the second part: %v: %s", err, out)
	}
	times, err := e.service.Keyframes(t.Context(), key)
	second := slices.IndexFunc(times, func(at time.Duration) bool { return at > 2900*time.Millisecond && at < 3100*time.Millisecond })
	if err != nil || len(times) < 4 || second < 0 || !slices.IsSorted(times) || times[len(times)-1] >= 6*time.Second {
		t.Errorf("keyframes: %v %v", times, err)
	}
	length := func(id string) time.Duration {
		t.Helper()
		durations, err := e.service.TitleDurations(t.Context(), []string{id})
		if err != nil {
			t.Fatal(err)
		}
		return durations[id]
	}
	if got := length("tt0013442"); !about(got, 6) {
		t.Errorf("the movie lasts %v", got)
	}

	// AVI files have no index: their keyframes are not read, and their
	// video is converted, but they play one after the other all the same.
	streams, err = e.service.Streams(t.Context(), addon.ID, "tt0017925")
	if err != nil || len(streams) != 1 || streams[0].BehaviorHints.Filename != "The General (1926).avi" {
		t.Fatalf("the AVI movie: %+v %v", streams, err)
	}
	general1 := strings.TrimPrefix(streams[0].URL, "http://inputs.example/")
	if _, err := e.service.Keyframes(t.Context(), general1); !errors.Is(err, errPartsUnindexed) {
		t.Errorf("the AVI parts' keyframes: %v", err)
	}
	if in, err := e.service.Input(t.Context(), general1); err != nil || !about(time.Duration(probe(in.Args(), in.Path)*float64(time.Second)), 6) {
		t.Errorf("the AVI input: %+v %v", in, err)
	}

	// A third part makes the movie longer; without its second part, the
	// other movie is two videos again.
	movie(t, ffmpeg, filepath.Join(folder, "Nosferatu (1922) part3.mkv"), 2)
	if err := os.Remove(filepath.Join(dir, "The General (1926)", "The General (1926) cd2.avi")); err != nil {
		t.Fatal(err)
	}
	if err := e.service.Scan(t.Context(), addon.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.files(addon.ID); !maps.Equal(got, map[string]string{nosferatu: "tt0013442", general: "tt0017925"}) {
		t.Fatalf("files after the changes: %v", got)
	}
	if got := length("tt0013442"); !about(got, 8) {
		t.Errorf("with a third part, the movie lasts %v", got)
	}
	streams, err = e.service.Streams(t.Context(), addon.ID, "tt0017925")
	if err != nil || len(streams) != 1 || streams[0].URL != "http://files.example/"+general1+".avi" {
		t.Errorf("the first part alone: %+v %v", streams, err)
	}
	id, err := accounts.ParseID(key)
	if err != nil {
		t.Fatal(err)
	}
	var parts []string
	if err := e.pool.QueryRow(t.Context(), "SELECT parts FROM local_files WHERE id = $1", id).Scan(&parts); err != nil || len(parts) != 3 {
		t.Errorf("the parts stored: %v %v", parts, err)
	}
}
