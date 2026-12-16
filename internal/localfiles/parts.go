package localfiles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/container"
	"github.com/moodiness/polyfin/internal/media"
)

// A movie in parts: a movie whose videos each hold a part of it, named
// alike but for a part marker ending their names, as Jellyfin stacks them
// (see partOf), such as "Movie (1990) part1.avi" and "Movie (1990)
// part2.avi". A scan of a movies folder on the server's disk keeps one
// entry for them, the first part's, sized as the parts together, modified
// when the last of them was, with the parts' paths (see stackParts); it is
// matched by the movie's name, without the marker. Its version is not one
// file: FFmpeg plays the parts one after the other from its input, with
// its concat demuxer (see partsInput), each part for as long as the scan
// probed it plays (see storeDurations), which places the next one and
// lets FFmpeg seek across them. On a share, each part stays a video of
// its own.

// partMarker matches a video's name, without its extension, that a part
// marker ends: separators, a closing bracket ending the name before them,
// or nothing before the marker; cd, dvd, part, pt, disc or disk, in any
// case, maybe in brackets, then separators and a number, or a letter from
// a to d. Jellyfin's rule: VideoFileStackingRules, in
// Emby.Naming/Common/NamingOptions.cs at v12.4.
var partMarker = regexp.MustCompile(`(?i)^(.*?)([ ._-]*)[(\[]?(cd|dvd|part|pt|dis[ck])[ ._-]*([0-9]+|[a-d])[)\]]?$`)

// moviePart is what a video's name tells of the part of a movie it holds:
// the movie's name before the marker, the marker's word in lower case,
// and its number, a letter's place in the alphabet.
type moviePart struct {
	movie  string
	word   string
	number int
	letter bool
}

// partOf reads the part marker ending name, a video's name without its
// extension (see partMarker): a marker glued to the movie's name, as in
// "Rampart2", is none, but after a closing bracket.
func partOf(name string) (moviePart, bool) {
	m := partMarker.FindStringSubmatch(name)
	if m == nil || m[1] != "" && m[2] == "" && !strings.ContainsAny(m[1][len(m[1])-1:], ")]}") {
		return moviePart{}, false
	}
	p := moviePart{movie: m[1], word: strings.ToLower(m[3])}
	if letter := m[4][0] | 0x20; letter >= 'a' && letter <= 'd' {
		p.number, p.letter = int(letter-'a')+1, true
		return p, true
	}
	number, err := strconv.Atoi(m[4])
	if err != nil {
		return moviePart{}, false
	}
	p.number = number
	return p, true
}

// stackParts keeps, of the videos a walk of a movies folder found, one
// entry per movie in parts: videos of one folder whose names tell parts
// of the same movie (see partOf), its name compared in any case, with the
// same marker's word, numbers or letters alike and the same extension, in
// any case, that are its parts 1 to n, or a to the nth letter, each once,
// n at least 2. The entry is the first part's, sized as the parts
// together, modified when the last of them was, with the parts' paths in
// their order. The other videos stay as they are, a movie of its own whose
// name ends with "Part 2" among them, and so do videos whose parts are
// not all there: one missing, or one there twice.
func stackParts(files map[string]found) {
	type stackKey struct {
		dir, movie, word, extension string
		letter                      bool
	}
	stacks := map[stackKey]map[int]string{}
	twice := map[stackKey]bool{}
	for rel := range files {
		// A line break would end the name in FFmpeg's list of the parts.
		if discFile(rel) || strmFile(rel) || strings.ContainsAny(rel, "\n\r") {
			continue
		}
		p, ok := partOf(stem(rel))
		if !ok {
			continue
		}
		key := stackKey{dir: path.Dir(rel), movie: strings.ToLower(p.movie), word: p.word, extension: strings.ToLower(path.Ext(rel)),
			letter: p.letter}
		if stacks[key] == nil {
			stacks[key] = map[int]string{}
		}
		if _, ok := stacks[key][p.number]; ok {
			twice[key] = true
		}
		stacks[key][p.number] = rel
	}
	for key, numbered := range stacks {
		if len(numbered) < 2 || twice[key] {
			continue
		}
		parts := make([]string, 0, len(numbered))
		for number := 1; number <= len(numbered); number++ {
			rel, ok := numbered[number]
			if !ok {
				break
			}
			parts = append(parts, rel)
		}
		if len(parts) < len(numbered) {
			continue
		}
		whole := found{parts: parts}
		for _, rel := range parts {
			f := files[rel]
			whole.size += f.size
			if f.modified.After(whole.modified) {
				whole.modified = f.modified
			}
			delete(files, rel)
		}
		files[parts[0]] = whole
	}
}

// partsStem is the name a movie in parts is known by, rel being its
// first part's path: the first part's without its marker and extension,
// else, for parts named only by their markers, as "CD1.avi", the name of
// their folder, root's (see locationName) for the folder's own.
func partsStem(rel, root string) string {
	if p, ok := partOf(stem(rel)); ok && p.movie != "" {
		return p.movie
	}
	if dir := path.Dir(rel); dir != "." {
		return path.Base(dir)
	}
	return root
}

// partsPath is the path a movie in parts is named by, rel being its first
// part's: its first part's without the marker (see partsStem), as
// "Movie (1990)/Movie (1990).avi" for "Movie (1990)/Movie (1990)
// part1.avi", and "Movie (1990)/.avi" for "Movie (1990)/CD1.avi", which
// the folder names.
func partsPath(rel string) string {
	movie := ""
	if p, ok := partOf(stem(rel)); ok {
		movie = p.movie
	}
	return path.Join(path.Dir(rel), movie+path.Ext(rel))
}

// errPartsUnindexed reports a movie in parts whose keyframes are not read
// (see partsKeyframes).
var errPartsUnindexed = errors.New("the keyframes of the movie's parts are not read")

// movieParts finds the parts of the movie in parts the version key names,
// its identifier as Streams gives it: their paths, through no symbolic
// link leading out of their folder, and how long each plays as the last
// scan probed them, nil when it did not. ok is false for another version.
func (s *Service) movieParts(ctx context.Context, key string) (paths []string, durations []float64, ok bool, err error) {
	id, err := accounts.ParseID(key)
	if err != nil {
		return nil, nil, false, nil
	}
	var root string
	var folder accounts.ID
	var follow bool
	var parts []string
	err = s.db.QueryRow(ctx, `SELECT a.manifest_url, f.addon_id, l.follow_links, f.parts, f.part_durations
		FROM local_files f JOIN addons a ON a.id = f.addon_id JOIN local_folders l ON l.addon_id = f.addon_id
		WHERE f.id = $1 AND f.parts IS NOT NULL`, id).Scan(&root, &folder, &follow, &parts, &durations)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, true, err
	}
	if shareKind(root) != "" {
		return nil, nil, true, ErrGone
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, nil, true, ErrGone
	}
	for _, rel := range parts {
		target, err := s.resolve(ctx, folder, follow, real, rel)
		if err != nil {
			return nil, nil, true, err
		}
		paths = append(paths, target)
	}
	if len(durations) != len(paths) {
		durations = nil
	}
	return paths, durations, true, nil
}

// partsInput is what FFmpeg reads the movie in parts the version key
// names from: its parts one after the other (see media.ConcatInput), each
// for as long as the last scan probed it plays, else as ffprobe tells
// now. ok is false for another version.
func (s *Service) partsInput(ctx context.Context, key string) (in media.Input, ok bool, err error) {
	paths, durations, ok, err := s.movieParts(ctx, key)
	if !ok || err != nil {
		return media.Input{}, ok, err
	}
	lengths := make([]time.Duration, len(paths))
	for i, target := range paths {
		seconds := 0.0
		if durations != nil {
			seconds = durations[i]
		} else {
			probe, err := s.probePart(ctx, target)
			if err != nil {
				return media.Input{}, true, err
			}
			seconds = probe.duration
		}
		if seconds <= 0 {
			return media.Input{}, true, fmt.Errorf("part %d of the movie tells no length", i+1)
		}
		lengths[i] = secondsDuration(seconds)
	}
	in, err = media.ConcatInput(paths, lengths)
	return in, true, err
}

// partsKeyframes reads the keyframe times of the movie in parts the
// version key names, on the timeline FFmpeg plays its parts on one after
// the other (see partsInput): each part's, from its container's index,
// past the parts before it, from when the part's first packet comes. None
// are read when a part has no index, as an AVI file has none, or when the
// parts' videos differ in codec, profile, size or pixel format: their
// video is then converted, rather than copied across parts a player would
// not decode one after the other. ok is false for another version.
func (s *Service) partsKeyframes(ctx context.Context, key string) (times []time.Duration, ok bool, err error) {
	paths, _, ok, err := s.movieParts(ctx, key)
	if !ok || err != nil {
		return nil, ok, err
	}
	offset := time.Duration(0)
	video := ""
	for i, target := range paths {
		probe, err := s.probePart(ctx, target)
		switch {
		case err != nil:
			return nil, true, err
		case probe.duration <= 0:
			return nil, true, fmt.Errorf("%w: part %d tells no length", errPartsUnindexed, i+1)
		case probe.video == "":
			return nil, true, fmt.Errorf("%w: part %d has no video", errPartsUnindexed, i+1)
		case i > 0 && probe.video != video:
			return nil, true, fmt.Errorf("%w: the video of part %d differs from the first's", errPartsUnindexed, i+1)
		}
		video = probe.video
		part, err := partKeyframes(ctx, target)
		if err != nil {
			return nil, true, fmt.Errorf("%w: %w", errPartsUnindexed, err)
		}
		start, length := secondsDuration(probe.start), secondsDuration(probe.duration)
		for _, at := range part {
			if at -= start; at < 0 || at >= length {
				continue
			}
			if len(times) == maxTitleKeyframes {
				return nil, true, fmt.Errorf("%w: the parts list more than %d", errPartsUnindexed, maxTitleKeyframes)
			}
			times = append(times, offset+at)
		}
		offset += length.Round(time.Microsecond)
	}
	return times, true, nil
}

// partKeyframes reads the keyframe times of the file at target, a part of
// a movie, from its container's index (see container.Keyframes).
func partKeyframes(ctx context.Context, target string) ([]time.Duration, error) {
	file, err := os.Open(target)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	return container.Keyframes(ctx, diskReader{file}, info.Size())
}

// diskReader reads a file on the server's disk as container.Keyframes
// reads one.
type diskReader struct{ file *os.File }

func (r diskReader) ReadAt(_ context.Context, p []byte, off int64) (int, error) {
	return r.file.ReadAt(p, off)
}

// partProbe is what ffprobe tells of a part of a movie: how long it plays
// and when its first packet comes, in seconds, and its first video track,
// by what copying it across parts needs alike: codec, profile, size and
// pixel format, "" without one.
type partProbe struct {
	duration, start float64
	video           string
}

// probePart reads a part of a movie at target, a path or an address, with
// ffprobe (see partProbe).
func (s *Service) probePart(ctx context.Context, target string) (partProbe, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.ffprobe, append(append([]string{"-v", "error", "-print_format", "json", "-show_entries",
		"format=duration,start_time:stream=codec_type,codec_name,profile,width,height,pix_fmt:stream_disposition=attached_pic"},
		media.Opens(target, media.File)...), target)...)
	cmd.Env = media.Environ(target)
	out, err := cmd.Output()
	if err != nil {
		return partProbe{}, err
	}
	var probed struct {
		Format struct {
			Duration string `json:"duration"`
			Start    string `json:"start_time"`
		} `json:"format"`
		Streams []struct {
			Type        string         `json:"codec_type"`
			Codec       string         `json:"codec_name"`
			Profile     string         `json:"profile"`
			Width       int            `json:"width"`
			Height      int            `json:"height"`
			PixelFormat string         `json:"pix_fmt"`
			Disposition map[string]int `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &probed); err != nil {
		return partProbe{}, err
	}
	var p partProbe
	p.duration, _ = strconv.ParseFloat(probed.Format.Duration, 64)
	p.start, _ = strconv.ParseFloat(probed.Format.Start, 64)
	for _, stream := range probed.Streams {
		if stream.Type == "video" && stream.Disposition["attached_pic"] == 0 {
			p.video = fmt.Sprintf("%s %s %dx%d %s", stream.Codec, stream.Profile, stream.Width, stream.Height, stream.PixelFormat)
			break
		}
	}
	return p, nil
}
