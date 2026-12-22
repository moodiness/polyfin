package playback

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/hls"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/source"
)

// Record copies a channel's live stream into the MPEG-TS file at path as it
// comes, for user, until ctx ends or the stream does. The stream is read as
// live playback reads it, through the loopback relay, so that the headers
// it needs are sent and it stays within its confinement, and of an HLS
// master playlist one variant only (see liveOpener); the recording
// counts toward the user's and the server's live encodings (see
// hls.Manager.Record). session names the recording among them. The
// recording joins the stream's feed first, and holds it while it runs: on
// a tuner, it takes the tuner of a channel only watched, and fails with
// iptv.ErrTunersRecording when every tuner records (see makeRoom).
// What the stream was analyzed to hold is kept for path before FFmpeg
// writes it, and while path holds what it wrote (see Recorded).
func (s *Service) Record(ctx context.Context, user accounts.ID, version library.Version, session, path string) error {
	key := hls.Key{Session: "record " + session, User: user.String(), Version: version.ID.String()}
	defer func() {
		// A stream that wrote nothing leaves path to the next one tried.
		if info, err := os.Stat(path); err != nil || info.Size() == 0 {
			s.recorded.Delete(path)
		}
	}()
	return s.segments.Record(ctx, key, func(ctx context.Context) (hls.Remux, func(), error) {
		ctx = forRecording(ctx)
		held, err := s.openFeed(ctx, version)
		if err != nil && !errors.Is(err, errManifest) {
			s.liveFailed(ctx, version, err, LiveFailure(err) != LiveTimeout)
			return hls.Remux{}, nil, err
		}
		analysis, err := s.AnalyzeLive(ctx, version)
		if err != nil {
			_ = held.Close()
			return hls.Remux{}, nil, err
		}
		video, ok := LiveVideo(analysis)
		if !ok {
			_ = held.Close()
			return hls.Remux{}, nil, ErrNotRemuxable
		}
		target, release := s.loopback.registerRecording(version)
		r := hls.Remux{Input: target, Video: video.Index, Audio: variantAudio(analysis, video, liveAudio(analysis))}
		switch {
		case DASH(analysis):
			if r.InputOptions, _, err = s.dashOptions(ctx, version); err != nil {
				release()
				_ = held.Close()
				return hls.Remux{}, nil, err
			}
		case Manifest(analysis):
			r.InputOptions = media.LiveOptions
		}
		r.InputOptions = slices.Concat(r.InputOptions, media.Opens(r.Input, s.loopback.liveReading(r.Input, analysis)))
		s.recorded.Store(path, analysis)
		return r, func() { release(); _ = held.Close() }, nil
	}, path)
}

// Recorded returns what the live stream a recording copies into path was
// analyzed to hold as Record started it, which no cache's lifetime takes
// away. A recording starts a stream on a part only while the part is
// empty, and the next part once it holds something (see
// recordings.Service.record): once path holds bytes, this describes every
// one of them. ok is false before a stream started on path, once the
// last that did ended having written nothing, and once FinishRecording
// joined path.
func (s *Service) Recorded(path string) (media.Analysis, bool) {
	analysis, ok := s.recorded.Load(path)
	if !ok {
		return media.Analysis{}, false
	}
	return analysis.(media.Analysis), true
}

// CopyLive copies the live stream of a channel's HLS playlist or DASH
// manifest to w as MPEG-TS, as it comes, for user, until ctx ends, the
// stream does or w fails: the stream is read as Record reads it, but as
// one of the user's plays, which may make room on its source as a play
// does (see makeRoom), and the copy counts toward the user's and the
// server's live encodings as a recording does (see hls.Manager.Copy).
// session names the copy among them. An MPEG-TS stream is relayed from its
// feed instead (see ServeFeed).
func (s *Service) CopyLive(ctx context.Context, user accounts.ID, version library.Version, session string, w io.Writer) error {
	key := hls.Key{Session: "copy " + session, User: user.String(), Version: version.ID.String()}
	return s.segments.Copy(ctx, key, func(ctx context.Context) (hls.Remux, func(), error) {
		ctx = ForUser(ctx, user)
		analysis, err := s.AnalyzeLive(ctx, version)
		if err != nil {
			return hls.Remux{}, nil, err
		}
		video, ok := LiveVideo(analysis)
		if !ok {
			return hls.Remux{}, nil, ErrNotRemuxable
		}
		live := s.loopback.registerLiveFor(version, user)
		r := hls.Remux{Input: live.target, Video: video.Index, Audio: variantAudio(analysis, video, liveAudio(analysis))}
		switch {
		case DASH(analysis):
			if r.InputOptions, _, err = s.dashOptions(ctx, version); err != nil {
				live.release()
				return hls.Remux{}, nil, err
			}
		case Manifest(analysis):
			r.InputOptions = media.LiveOptions
		}
		r.InputOptions = slices.Concat(r.InputOptions, media.Opens(r.Input, s.loopback.liveReading(r.Input, analysis)))
		return r, live.release, nil
	}, w)
}

// ConvertLive streams a channel's live stream to w as remux converts it,
// in its Format, as it comes, until ctx ends, the stream does or w fails:
// the stream is read as a live encoding of the app's reads it (see
// liveOpener), and converted as a stream sent as one file is, counting
// toward the server's conversions and taking one of the user's live
// slots, as a copy does (see hls.Manager.ConvertLive). It is the user's
// own encoding, which no other play shares.
func (s *Service) ConvertLive(ctx context.Context, remux Remux, w io.Writer) error {
	return s.segments.ConvertLive(ctx, remux.key(), s.liveOpener(remux), w)
}

// liveAudio is the FFmpeg index of the audio track a recording keeps: the
// stream's default one, else its first; -1 for none. Of an HLS master
// playlist, Record then takes its match in its video's variant (see
// variantAudio).
func liveAudio(analysis media.Analysis) int {
	first := -1
	for _, stream := range analysis.Streams {
		if stream.Type != "audio" {
			continue
		}
		if stream.Default {
			return stream.Index
		}
		if first < 0 {
			first = stream.Index
		}
	}
	return first
}

// FinishRecording joins the MPEG-TS parts of a recording into one Matroska
// file at path (see hls.Manager.Finish), and forgets what they were
// recorded from (see Recorded).
func (s *Service) FinishRecording(ctx context.Context, parts []string, path string) error {
	defer func() {
		for _, part := range parts {
			s.recorded.Delete(part)
		}
	}()
	return s.segments.Finish(ctx, parts, path)
}

// FileVersion describes a file of Polyfin's own, a recording, as a version
// played like an addon's: analyzed, cut into HLS segments and relayed
// through the source cache, read on the loopback interface. id identifies
// the version.
func (s *Service) FileVersion(id accounts.ID, name, path string, size int64) library.Version {
	s.loopback.mu.Lock()
	s.loopback.files[id] = path
	s.loopback.mu.Unlock()
	return library.Version{ID: id, Item: id, Name: name, Filename: filepath.Base(path), Size: size,
		URL: "http://" + s.loopback.listener.Addr().String() + "/file/" + s.loopback.fileKey + "/" + id.String() + filepath.Ext(path)}
}

// ForgetFile stops serving the file of a version FileVersion described, and
// forgets what was learned of it: what was analyzed and indexed of it, and
// the blocks the source cache keeps, so that a file put in its place, as a
// recording converted to HEVC, is read anew.
func (s *Service) ForgetFile(id accounts.ID) {
	s.loopback.mu.Lock()
	delete(s.loopback.files, id)
	s.loopback.mu.Unlock()
	s.analyses.Delete(id)
	s.failures.Delete(id)
	s.unmastered.Delete(id)
	s.unknownRefs.Delete(id)
	s.indexes.Delete(id)
	s.unindexed.Delete(id)
	s.offsets.Delete(id)
	s.warmed.Delete(id)
	s.extractions.Delete(id)
	s.locations.Delete(id)
	s.unlocated.Delete(id)
	s.forgetFill(id)
	s.attached.Delete(id)
	if !s.sources.Discard(id) {
		s.logger.Warn("The cached blocks of a file still read were kept", "version", id.String())
	}
}

// FileInUse reports whether the file of a version FileVersion described
// is read now: through the source cache, or by an encoding of a playback.
func (s *Service) FileInUse(id accounts.ID) bool {
	return s.sources.Read(id) || s.segments.Uses(id.String())
}

// serveFile answers ffprobe's, FFmpeg's and the source cache's requests for
// a file FileVersion described: /file/{fileKey}/{id}.{extension}.
func (l *loopback) serveFile(w http.ResponseWriter, r *http.Request, rest string) {
	key, name, _ := strings.Cut(rest, "/")
	raw, _, _ := strings.Cut(name, ".")
	id, err := accounts.ParseID(raw)
	l.mu.Lock()
	path, ok := l.files[id]
	l.mu.Unlock()
	if key != l.fileKey || err != nil || !ok || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, path)
}

// LocalFiles serves the files of local folders and network shares on the
// loopback interface, as FileVersion serves recordings, played like an
// addon's files: open finds the file a key names, with its modification
// time (see localfiles.Service.Open). It returns the address the keys are
// appended to.
func (s *Service) LocalFiles(open func(ctx context.Context, key string) (io.ReadSeekCloser, time.Time, error)) string {
	s.loopback.mu.Lock()
	s.loopback.local = open
	s.loopback.mu.Unlock()
	return s.localBase()
}

// LocalSources has the source cache read the files of local folders that
// find names straight from their storage, by ranges, rather than through
// the loopback: find tells where by their keys, ok false for the others
// (see localfiles.Service.Source), the files of S3 buckets, SFTP folders
// and rclone remotes. Their versions keep their loopback address, which
// the apps and the version rules know them by.
func (s *Service) LocalSources(find func(ctx context.Context, key string) (source.Location, bool)) {
	s.loopback.mu.Lock()
	s.loopback.stored = find
	s.loopback.mu.Unlock()
}

// localBase is the address the keys of the files of local folders are
// appended to (see LocalFiles).
func (s *Service) localBase() string {
	return "http://" + s.loopback.listener.Addr().String() + "/local/" + s.loopback.fileKey + "/"
}

// serveLocal answers the requests for a file of a local folder or network
// share, byte ranges included: /local/{fileKey}/{key}.
func (l *loopback) serveLocal(w http.ResponseWriter, r *http.Request, rest string) {
	key, name, _ := strings.Cut(rest, "/")
	l.mu.Lock()
	open := l.local
	l.mu.Unlock()
	if key != l.fileKey || open == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.NotFound(w, r)
		return
	}
	file, modified, err := open(r.Context(), name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	http.ServeContent(w, r, name, modified, file)
}
