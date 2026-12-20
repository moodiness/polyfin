package hls

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/moodiness/polyfin/internal/media"
)

// Tracks are converted for players that cannot take them as they are:
// streamed progressively, or cut into HLS segments of AudioSegment, as
// Jellyfin cuts audio. Every audio frame starts anew, so segments start
// exactly every AudioSegment, without a keyframe index. FFmpeg reads at
// most audioReadRate times as fast as the audio plays after a first
// audioBurst, so that a long audiobook is not converted far ahead of the
// listener, and starts again from the segment asked for when a player
// seeks further than audioReach ahead.
const (
	AudioSegment   = 3 * time.Second
	audioReadRate  = "10"
	audioBurst     = "30"
	audioReach     = 20
	audioPoll      = 50 * time.Millisecond
	audioKeptAhead = 200
	// audioKeptBehind is how many segments are kept before the one asked
	// for, for a player that asks again.
	audioKeptBehind = 10
)

// AudioPlan cuts a track lasting duration into segments of AudioSegment,
// and no more than media.MaxDuration of it (see planned).
func AudioPlan(duration time.Duration) Plan {
	duration = planned(duration)
	starts := make([]time.Duration, 1, 1+max(duration, 0)/AudioSegment)
	for at := AudioSegment; at < duration; at += AudioSegment {
		starts = append(starts, at)
	}
	return Plan{starts: starts, duration: duration}
}

// Audio is what a track is converted to: the FFmpeg encoder (aac,
// libmp3lame, libopus, flac, pcm_s16le…), its bitrate (zero for lossless
// codecs), sample rate, zero keeping the source's, the most channels it
// keeps (see atMost), zero keeping the source's, and the filter graph it
// goes through, such as a downmix to stereo, empty for none.
type Audio struct {
	// Input is the URL FFmpeg reads the track from, with InputOptions
	// before it, such as those of the HLS demuxer.
	Input        string
	InputOptions []string
	Encoder      string
	Bitrate      int64
	SampleRate   int
	Channels     int
	Filter       string
}

// args are FFmpeg's options converting the track's first audio stream.
func (a Audio) args() []string {
	args := []string{"-map", "0:a:0", "-map_metadata", "-1", "-map_chapters", "-1", "-vn", "-sn", "-dn", "-c:a", a.Encoder}
	if a.Bitrate > 0 {
		args = append(args, "-b:a", strconv.FormatInt(a.Bitrate, 10))
	}
	if a.SampleRate > 0 {
		args = append(args, "-ar", strconv.Itoa(a.SampleRate))
	}
	switch {
	case a.Filter != "":
		args = append(args, "-ac", strconv.Itoa(a.Channels), "-af", a.Filter)
	case a.Channels > 0:
		args = append(args, "-af", atMost(a.Channels))
	}
	return args
}

// channelLayouts are FFmpeg's channel layouts by their number of
// channels, those FFmpeg 4 already names.
var channelLayouts = [...]string{1: "mono", 2: "stereo", 3: "2.1|3.0|3.0(back)", 4: "3.1|4.0|quad|quad(side)",
	5: "4.1|5.0|5.0(side)", 6: "5.1|5.1(side)|6.0|6.0(front)|hexagonal", 7: "6.1|6.1(back)|6.1(front)|7.0|7.0(front)",
	8: "7.1|7.1(wide)|7.1(wide-side)|octagonal"}

// atMost is the filter keeping audio of up to channels as it is and
// mixing more down to channels, with FFmpeg's own downmix, as Jellyfin
// never converts audio to more channels than its source's: FFmpeg picks
// the layout of the list closest to the source's. A track whose channels
// are not known, as its addon gives none, would be mixed up by -ac, a
// stereo song to 5.1 silent but for its front, its bitrate shared over
// six channels.
func atMost(channels int) string {
	channels = min(channels, len(channelLayouts)-1)
	return "aformat=channel_layouts=" + strings.Join(channelLayouts[1:channels+1], "|")
}

// Convert streams a track converted to format, an FFmpeg muxer (mp3, adts,
// ogg, flac, wav, ipod for MP4 audio…), from start, to w, as it is made.
// A conversion for a player's user takes one of the places of the audio
// conversions (see audioConversionsAtOnce), ErrBusy when there is none;
// one of the server's own, user empty, takes none.
func (m *Manager) Convert(ctx context.Context, user string, audio Audio, format string, start time.Duration, w io.Writer) error {
	if user != "" {
		if !m.audioPool.take(user) {
			return ErrBusy
		}
		defer m.audioPool.give(user)
	}
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error"}
	if start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(start.Seconds(), 'f', 3, 64))
	}
	args = append(args, audio.InputOptions...)
	args = append(args, "-i", audio.Input)
	args = append(args, audio.args()...)
	if format == "ipod" || format == "mp4" {
		// An MP4 written as it is made: fragmented.
		args = append(args, "-movflags", "+frag_keyframe+empty_moov+default_base_moof")
	}
	args = append(args, "-f", format, "pipe:1")
	cmd := exec.CommandContext(ctx, m.ffmpegPath(), args...)
	cmd.Env = media.EnvironOf(cmd.Args)
	cmd.WaitDelay = 5 * time.Second
	stderr := &tail{limit: 4096}
	cmd.Stderr = stderr
	cmd.Stdout = w
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("FFmpeg failed: %w: %s", err, bytes.TrimSpace(stderr.bytes()))
	}
	return nil
}

// AudioOpener prepares an audio encoding: the conversion and its plan, and
// a function releasing its input once the encoding stops.
type AudioOpener func(ctx context.Context) (Audio, Plan, func(), error)

// AudioKey identifies an audio encoding: what a user's play session plays.
// Another user naming the same session has an encoding of their own.
type AudioKey struct {
	User    string
	Session string
	Format  Format
}

// audioEncodingsPerUser is how many audio encodings a user keeps at most:
// past them, or past their share of the audio conversions (see
// audioConversionsAtOnce), the one they asked for least recently stops.
const audioEncodingsPerUser = 8

// audioEncoding is one conversion of a track into segments for a play
// session.
type audioEncoding struct {
	m   *Manager
	key AudioKey
	// dir holds the segments, set once opened.
	dir    string
	opened chan struct{}
	audio  Audio
	plan   Plan
	free   func()
	err    error

	// used is when a player last asked for a segment, in Unix
	// nanoseconds; read without mu, under the manager's lock.
	used atomic.Int64
	// asked is the manager's count of requests at the last one for a
	// segment, which orders a user's encodings: a clock that moves by
	// ticks, as Windows's, reads the same for requests close together,
	// and one set back reads earlier for later ones.
	asked atomic.Int64

	mu      sync.Mutex
	job     *audioJob
	stopped bool
	// pruned is the first segment not removed for being far behind the
	// player.
	pruned int
}

// audioJob is one run of FFmpeg, from segment start onwards.
type audioJob struct {
	start  int
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// AudioInit opens the initialization segment of a fragmented MP4 audio
// encoding.
func (m *Manager) AudioInit(ctx context.Context, key AudioKey, open AudioOpener) (*os.File, error) {
	if key.Format != FMP4 {
		return nil, ErrNotFound
	}
	return m.audioFile(ctx, key, open, -1)
}

// AudioSegment opens segment n of an audio encoding, starting or moving
// FFmpeg to it when needed.
func (m *Manager) AudioSegment(ctx context.Context, key AudioKey, open AudioOpener, n int) (*os.File, error) {
	if n < 0 {
		return nil, ErrNotFound
	}
	return m.audioFile(ctx, key, open, n)
}

func (m *Manager) audioFile(ctx context.Context, key AudioKey, open AudioOpener, n int) (*os.File, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrStopped
	}
	if m.audios == nil {
		m.audios = map[AudioKey]*audioEncoding{}
	}
	e := m.audios[key]
	if e == nil {
		// Each entry owns one pool slot. Transfer the oldest one's slot
		// directly, so another conversion cannot take it in between.
		count, oldest := m.userAudios(key.User)
		if count >= audioEncodingsPerUser || !m.audioPool.take(key.User) {
			if oldest == nil {
				m.mu.Unlock()
				return nil, ErrBusy
			}
			delete(m.audios, oldest.key)
			go oldest.stop()
		}
		e = &audioEncoding{m: m, key: key, opened: make(chan struct{})}
		e.touch()
		m.audios[key] = e
		m.mu.Unlock()
		e.open(ctx, open)
	} else {
		m.mu.Unlock()
	}
	select {
	case <-e.opened:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if e.err != nil {
		return nil, e.err
	}
	if n >= e.plan.Len() {
		return nil, ErrNotFound
	}
	return e.await(ctx, n)
}

// userAudios counts user's encodings and finds the least recently asked
// one. The caller holds m.mu, and takes no encoding's lock under it.
func (m *Manager) userAudios(user string) (count int, oldest *audioEncoding) {
	for key, e := range m.audios {
		if key.User != user {
			continue
		}
		count++
		if oldest == nil || e.asked.Load() < oldest.asked.Load() {
			oldest = e
		}
	}
	return count, oldest
}

func (e *audioEncoding) open(ctx context.Context, open AudioOpener) {
	// Return a failed input's place even if all waiters canceled.
	defer func() {
		if e.err != nil {
			e.m.mu.Lock()
			if e.m.audios[e.key] == e {
				delete(e.m.audios, e.key)
				e.m.audioPool.give(e.key.User)
			}
			e.m.mu.Unlock()
		}
		close(e.opened)
	}()
	audio, plan, free, err := open(context.WithoutCancel(ctx))
	if err != nil {
		e.err = err
		return
	}
	// A folder of its own: one of the same key started as this one stops
	// does not have its segments removed with this one's (see stop).
	dir, err := os.MkdirTemp(e.m.dir, "audio-")
	if err != nil {
		free()
		e.err = err
		return
	}
	e.dir = dir
	e.audio, e.plan, e.free = audio, plan, free
}

func (e *audioEncoding) path(n int) string {
	if n < 0 {
		return filepath.Join(e.dir, "init.mp4")
	}
	return filepath.Join(e.dir, strconv.Itoa(n)+"."+e.key.Format.Extension())
}

func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// await opens segment n, or the initialization segment for n = -1, once
// FFmpeg made it. A segment comes whole: FFmpeg writes each under a
// temporary name first. The initialization segment is complete once the
// job's first segment is.
func (e *audioEncoding) await(ctx context.Context, n int) (*os.File, error) {
	ticker := time.NewTicker(audioPoll)
	defer ticker.Stop()
	for {
		e.mu.Lock()
		e.touch()
		if e.stopped {
			e.mu.Unlock()
			return nil, ErrStopped
		}
		j := e.job
		done := j != nil && jobDone(j)
		if n >= 0 || j != nil && (j.start < e.pruned || exists(e.path(j.start))) {
			file, err := os.Open(e.path(n))
			if err == nil {
				e.prune(n)
			}
			if !errors.Is(err, os.ErrNotExist) {
				e.mu.Unlock()
				return file, err
			}
		}
		target := max(n, 0)
		switch {
		case j == nil:
			e.start(target)
		case done && j.err != nil && (j.start == target || n < 0):
			// Reported once: the next request tries again.
			e.job = nil
			e.mu.Unlock()
			return nil, j.err
		case done && j.err == nil && (n < 0 || n >= max(j.start, e.pruned)):
			// FFmpeg reached the end before this segment.
			e.mu.Unlock()
			return nil, ErrNotFound
		case done || n >= 0 && (n < max(j.start, e.pruned) || n > e.made(j)+audioReach):
			e.start(target)
		}
		e.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

// prune follows a segment the player actually received. A seek past the
// end of a job must not mark unwritten segments as made. For a long seek
// remove only files that exist, skipping the gap between the two runs.
func (e *audioEncoding) prune(n int) {
	until := n - audioKeptBehind
	if until-e.pruned > audioKeptAhead {
		entries, err := os.ReadDir(e.dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if i, ok := segmentNumber(entry.Name()); ok && i < until {
				_ = os.Remove(e.path(i))
			}
		}
		e.pruned = until
		return
	}
	for ; e.pruned < until; e.pruned++ {
		_ = os.Remove(e.path(e.pruned))
	}
}

func jobDone(j *audioJob) bool {
	select {
	case <-j.done:
		return true
	default:
		return false
	}
}

// made is the last segment the job made. The caller holds e.mu.
func (e *audioEncoding) made(j *audioJob) int {
	n := max(j.start, e.pruned) - 1
	for n+1 < e.plan.Len() && exists(e.path(n+1)) {
		n++
	}
	return n
}

// start replaces the running job with one starting at segment n, after
// removing the segments it would write again. The caller holds e.mu.
func (e *audioEncoding) start(n int) {
	e.pruned = min(e.pruned, n)
	if e.job != nil {
		e.job.cancel()
		<-e.job.done
	}
	for i := n; i < e.plan.Len() && i < n+audioKeptAhead; i++ {
		_ = os.Remove(e.path(i))
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &audioJob{start: n, cancel: cancel, done: make(chan struct{})}
	e.job = j
	go e.run(ctx, j)
}

// run runs FFmpeg's HLS muxer from segment start, writing segments as
// they are made, timestamped from the track's start.
func (e *audioEncoding) run(ctx context.Context, j *audioJob) {
	defer close(j.done)
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-readrate", audioReadRate, "-readrate_initial_burst", audioBurst}
	if j.start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(e.plan.Start(j.start).Seconds(), 'f', 6, 64))
	}
	args = append(args, e.audio.InputOptions...)
	args = append(args, "-copyts", "-i", e.audio.Input)
	args = append(args, e.audio.args()...)
	args = append(args, "-avoid_negative_ts", "disabled", "-f", "hls", "-hls_time", strconv.FormatFloat(AudioSegment.Seconds(), 'f', -1, 64),
		"-hls_playlist_type", "vod", "-hls_flags", "temp_file+independent_segments", "-start_number", strconv.Itoa(j.start),
		"-hls_segment_filename", filepath.Join(e.dir, "%d."+e.key.Format.Extension()))
	if e.key.Format == FMP4 {
		args = append(args, "-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", "init.mp4")
	} else {
		args = append(args, "-hls_segment_type", "mpegts")
	}
	args = append(args, hlsPlaylistPath(e.dir, "ffmpeg.m3u8"))
	cmd := exec.CommandContext(ctx, e.m.ffmpegPath(), args...)
	cmd.Env = media.EnvironOf(cmd.Args)
	cmd.WaitDelay = 5 * time.Second
	stderr := &tail{limit: 4096}
	cmd.Stderr = stderr
	started := time.Now()
	err := cmd.Run()
	switch {
	case ctx.Err() != nil:
		err = errStale
		e.m.logger.Debug("An audio conversion was stopped", "from", j.start, "duration", time.Since(started))
	case err != nil:
		err = fmt.Errorf("FFmpeg failed: %w: %s", err, bytes.TrimSpace(stderr.bytes()))
		e.m.logger.Warn("An audio conversion failed", "from", j.start, "error", err)
	default:
		e.m.logger.Debug("An audio conversion reached the end", "from", j.start, "duration", time.Since(started))
	}
	j.err = err
}

// touch records a request for a segment: when it came, which idle reads,
// and its place among the manager's requests, which oldestAudio compares.
func (e *audioEncoding) touch() {
	e.used.Store(time.Now().UnixNano())
	e.asked.Store(e.m.audioAsks.Add(1))
}

// idle reports whether no player asked for a segment for idleTimeout. It
// takes no lock: the manager asks it under its own.
func (e *audioEncoding) idle() bool {
	return time.Since(time.Unix(0, e.used.Load())) > idleTimeout
}

// stop ends the encoding and removes its segments.
func (e *audioEncoding) stop() {
	<-e.opened
	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		return
	}
	e.stopped = true
	j := e.job
	e.mu.Unlock()
	if j != nil {
		j.cancel()
		<-j.done
	}
	if e.err != nil {
		return
	}
	e.free()
	if err := removeAllShared(e.dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		e.m.logger.Warn("The segments of an audio conversion could not be removed", "error", err)
	}
}

// stopAudios stops the audio encodings match selects.
func (m *Manager) stopAudios(match func(AudioKey, *audioEncoding) bool) {
	m.mu.Lock()
	var stopping []*audioEncoding
	for key, e := range m.audios {
		if match(key, e) {
			stopping = append(stopping, e)
			delete(m.audios, key)
			m.audioPool.give(key.User)
		}
	}
	m.mu.Unlock()
	for _, e := range stopping {
		e.stop()
	}
}
