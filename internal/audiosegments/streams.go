package audiosegments

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/mediasegments"
)

// Streamed episodes, those of addons and IPTV sources, are compared from
// what the source cache holds of their files alone: the parts their plays,
// the preloads and the analyses read, and the opening Polyfin reads ahead
// of an episode about to play (see Stream.Ahead). A version's part is
// fingerprinted once the cache holds enough of it, then compared with the
// same part of its season's other episodes, comparedWith of them at most
// at a time, the nearest first. Their files may be of any release, and the
// cache may hold any length of them: a stretch is a version's intro, or its
// credits, only where agreeing other episodes share it at the same place
// in it (see agreed), so that a recap two episodes share is none. What is
// found is kept by version, and outlives the fingerprints, keptPerSeason
// of which are kept for each part of a season's episodes.
const (
	// agreeing is how many other episodes must share a stretch of a
	// version's audio, at the same place in it, for it to be found.
	agreeing = 2
	// comparedWith bounds the episodes a version is compared with at a
	// time.
	comparedWith = 10
	// keptPerSeason bounds the fingerprints kept for each part of a
	// season's episodes, the latest read.
	keptPerSeason = 24
	// minHeard is the least audio a fingerprint of a streamed part holds
	// to be kept: the cache may hold little of a part.
	minHeard = 30 * time.Second
	// streamQueueLength bounds the batches of streams waiting to be
	// listened to; a stream left out is queued again by its next play.
	streamQueueLength = 32
	// An episode's opening is read ahead to where its season's intros
	// found so far end, and aheadMargin more; before any is found, its
	// first maxAhead, for learning of its season's episodes at most: a
	// season whose episodes share no intro has none to find.
	aheadMargin = time.Minute
	maxAhead    = 5 * time.Minute
	learning    = 5
)

// Stream is a version of a streamed episode, whose file the source cache
// may hold parts of.
type Stream struct {
	Version accounts.ID
	// Size is the file's: as analyzed, else as the cache found it, else as
	// its addon announces it.
	Size int64
	// Episode and Season tell the episode and its season, and Number its
	// number in it: the version is compared with the season's other
	// episodes, the nearest first.
	Episode, Season accounts.ID
	Number          int
	// Duration is how long the file lasts: as its analysis found when
	// Analyzed, else as its title is listed. Its end is listened to only
	// once analyzed, as only then is its length known.
	Duration time.Duration
	Analyzed bool
	// Again reads again the parts kept short of their end, as a play may
	// have brought more of them into the cache since; a preload, which
	// reads the same bytes each time, does not.
	Again bool
	// Read runs read on what the source cache holds of the file, and
	// nothing else (see playback.Service.ReadCached): it reports whether
	// FFmpeg met bytes the cache does not hold.
	Read func(ctx context.Context, read func(ctx context.Context, input string, options []string) error) (cut bool, err error)
	// Ahead, unless nil, reads the opening of the file into the source
	// cache, up to the time given, before it is listened to (see ahead).
	Ahead func(ctx context.Context, upTo time.Duration) error
}

// streamsOn tells whether the settings turn the search in streamed
// episodes' audio on.
func (s *Service) streamsOn() bool {
	settings := s.Settings()
	return settings.SkipButtons && settings.StreamIntros
}

// Listen has streams listened to in the background, in turn, once those
// queued before are (see listenTo): what the source cache holds of each
// file is fingerprinted and compared with its season's other episodes,
// its opening read ahead first when the stream says how. A stream queued
// already is left out; all are when the queue is full, or the settings
// turn the search off.
func (s *Service) Listen(streams ...Stream) {
	if !s.streamsOn() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// All senders hold mu, so a free slot stays available. Mark each
	// version as it joins the batch to catch duplicates within it too.
	if len(s.streams) == cap(s.streams) {
		return
	}
	var batch []Stream
	for _, stream := range streams {
		if !s.listening[stream.Version] && stream.Size > 0 && stream.Duration > 0 {
			s.listening[stream.Version] = true
			batch = append(batch, stream)
		}
	}
	if len(batch) > 0 {
		s.streams <- batch
	}
}

// listen listens to a batch of streams, in turn, while the settings turn
// the search on.
func (s *Service) listen(ctx context.Context, batch []Stream) {
	defer func() {
		s.mu.Lock()
		for _, stream := range batch {
			delete(s.listening, stream.Version)
		}
		s.mu.Unlock()
	}()
	for _, stream := range batch {
		if !s.streamsOn() || ctx.Err() != nil {
			return
		}
		if err := s.listenTo(ctx, stream); err != nil && ctx.Err() == nil {
			s.Logger.Warn("The audio of a streamed episode could not be compared", "error", err)
		}
	}
}

// listenTo listens to a stream: its opening read ahead first when it says
// how (see ahead), then each part of its file fingerprinted from what the
// cache holds of it, unless kept already, compared with the same part of
// its season's other episodes, and the segments they agree on kept.
func (s *Service) listenTo(ctx context.Context, stream Stream) error {
	if stream.Size <= 0 || stream.Duration <= 0 {
		return nil
	}
	// A file of another size under the same version is another file: what
	// was kept of the one before goes.
	if _, err := s.DB.Exec(ctx, `DELETE FROM stream_fingerprints WHERE version = $1 AND abs(size - $2) > $2 / 100`,
		stream.Version, stream.Size); err != nil {
		return err
	}
	if _, err := s.DB.Exec(ctx, `DELETE FROM stream_segments WHERE version = $1 AND abs(size - $2) > $2 / 100`,
		stream.Version, stream.Size); err != nil {
		return err
	}
	if stream.Ahead != nil {
		upTo, ok, err := s.ahead(ctx, stream)
		if err != nil {
			return err
		}
		if ok {
			if err := stream.Ahead(ctx, upTo); err != nil && ctx.Err() == nil {
				s.Logger.Debug("The opening of a streamed episode could not be read ahead", "error", err)
			}
		}
	}
	for _, l := range looks {
		if l.kind == mediasegments.Outro && !stream.Analyzed {
			continue
		}
		if err := s.listenFor(ctx, stream, l); err != nil {
			return err
		}
	}
	return nil
}

// ahead is how far into a stream's opening to read ahead: to where the
// intros found in its season so far end, and aheadMargin more, within the
// part intros are looked for in; before any is found, that part, maxAhead
// at most, while fewer than learning of the season's episodes were heard.
// It is nothing once the version's own opening was heard whole.
func (s *Service) ahead(ctx context.Context, stream Stream) (time.Duration, bool, error) {
	var complete bool
	err := s.DB.QueryRow(ctx, `SELECT complete FROM stream_fingerprints WHERE version = $1 AND part = $2`,
		stream.Version, intros.part).Scan(&complete)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, err
	}
	if complete {
		return 0, false, nil
	}
	_, part := intros.listened(stream.Duration)
	var end *int64
	var heard int
	err = s.DB.QueryRow(ctx, `SELECT
			(SELECT max(end_ms) FROM stream_segments WHERE season = $1 AND type = $2 AND start_ms IS NOT NULL),
			(SELECT count(DISTINCT episode) FROM stream_fingerprints WHERE season = $1 AND part = $3)`,
		stream.Season, string(intros.kind), intros.part).Scan(&end, &heard)
	switch {
	case err != nil:
		return 0, false, err
	case end != nil:
		return min(time.Duration(*end)*time.Millisecond+aheadMargin, part), true, nil
	case heard < learning:
		return min(maxAhead, part), true, nil
	}
	return 0, false, nil
}

// listenFor fingerprints the part l looks in of a stream's file from what
// the cache holds of it, unless kept already, whole or, when the stream
// does not read again, at all; then compares it with the same part of its
// season's other episodes not compared with yet, and keeps what the
// season agrees on for each version compared (see agree). A file FFmpeg
// cannot read, as one without audio, is left as it is.
func (s *Service) listenFor(ctx context.Context, stream Stream, l look) error {
	heard, complete, found, err := s.heardOf(ctx, stream.Version, l.part)
	if err != nil {
		return err
	}
	kept := false
	if !found || !complete && stream.Again {
		f, whole, err := s.readCached(ctx, stream, l)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			s.Logger.Info("The audio of a streamed episode could not be read", "error", err, "type", string(l.kind))
		case f.heard() >= minHeard && (!found || f.heard() > heard || whole && !complete):
			if err := s.keep(ctx, stream, l, f, whole); err != nil {
				return err
			}
			found, kept = true, true
		}
	}
	if !found {
		return nil
	}
	compared, err := s.compareStream(ctx, stream, l)
	if err != nil {
		return err
	}
	// Nothing new to agree on: no other episode compared, and the
	// fingerprint kept as it was.
	if len(compared) == 1 && !kept {
		return nil
	}
	for _, version := range compared {
		if err := s.agree(ctx, version, l); err != nil {
			return err
		}
	}
	return nil
}

// heard is how long the audio a fingerprint holds lasts.
func (f Fingerprint) heard() time.Duration {
	return time.Duration(len(f.Frames)*hop) * time.Second / sampleRate
}

// heardOf tells how long the audio kept of a version's part lasts, and
// whether it is the whole part, if any is kept.
func (s *Service) heardOf(ctx context.Context, version accounts.ID, part string) (heard time.Duration, complete, found bool, err error) {
	var frames int
	err = s.DB.QueryRow(ctx, `SELECT length(frames) / 4, complete FROM stream_fingerprints WHERE version = $1 AND part = $2`,
		version, part).Scan(&frames, &complete)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, false, nil
	}
	if err != nil {
		return 0, false, false, err
	}
	return time.Duration(frames*hop) * time.Second / sampleRate, complete, true, nil
}

// readCached fingerprints the part l looks in of a stream's file from
// what the source cache holds of it, and tells whether the cache held it
// whole: a read cut short at bytes the cache does not hold keeps what
// FFmpeg heard before them.
func (s *Service) readCached(ctx context.Context, stream Stream, l look) (Fingerprint, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	from, to := l.listened(stream.Duration)
	// Kept in whole milliseconds, as it is stored.
	from = from.Truncate(time.Millisecond)
	var f Fingerprint
	cut, err := stream.Read(ctx, func(ctx context.Context, input string, options []string) error {
		var err error
		f, err = listen(ctx, s.FFmpeg, input, options, from, to-from)
		return err
	})
	switch {
	case cut:
		return f, false, nil
	case err != nil:
		return Fingerprint{}, false, err
	}
	return f, true, nil
}

// keep keeps a version's fingerprint of the part l looks in, in place of
// the one before, which loses its matches, and the keptPerSeason latest
// of its season's.
func (s *Service) keep(ctx context.Context, stream Stream, l look, f Fingerprint, complete bool) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM stream_matches WHERE part = $1 AND (a = $2 OR b = $2)`, l.part, stream.Version); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO stream_fingerprints (version, part, size, season, episode, number, start_ms, complete, frames, read_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now())
			ON CONFLICT (version, part) DO UPDATE SET size = $3, season = $4, episode = $5, number = $6, start_ms = $7,
				complete = $8, frames = $9, read_at = now()`,
			stream.Version, l.part, stream.Size, stream.Season, stream.Episode, stream.Number, f.Start.Milliseconds(), complete,
			encode(f.Frames)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM stream_fingerprints WHERE season = $1 AND part = $2 AND version NOT IN (
				SELECT version FROM stream_fingerprints WHERE season = $1 AND part = $2 ORDER BY read_at DESC, version LIMIT $3)`,
			stream.Season, l.part, keptPerSeason)
		return err
	})
}

// streamPrint returns the fingerprint kept of a version's part.
func (s *Service) streamPrint(ctx context.Context, version accounts.ID, part string) (Fingerprint, error) {
	var start int64
	var frames []byte
	err := s.DB.QueryRow(ctx, `SELECT start_ms, frames FROM stream_fingerprints WHERE version = $1 AND part = $2`,
		version, part).Scan(&start, &frames)
	return Fingerprint{Start: time.Duration(start) * time.Millisecond, Frames: decode(frames)}, err
}

// compareStream compares the part l looks in of a stream's file with the
// same part of its season's other episodes not compared with yet: the
// latest version kept of each, comparedWith of them at most, the nearest
// first, but for the files of its own size, which may be its own file
// listed for another episode too. It keeps the longest stretch each pair
// shares, none included, and returns the versions compared, the stream's
// first.
func (s *Service) compareStream(ctx context.Context, stream Stream, l look) ([]accounts.ID, error) {
	own, err := s.streamPrint(ctx, stream.Version, l.part)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT version, start_ms, frames FROM (
			SELECT DISTINCT ON (episode) version, start_ms, frames, number, read_at FROM stream_fingerprints
			WHERE season = $1 AND part = $2 AND episode <> $3 AND size <> $4
			ORDER BY episode, read_at DESC
		) latest
		WHERE NOT EXISTS (SELECT FROM stream_matches m WHERE m.part = $2
			AND (m.a = $5 AND m.b = latest.version OR m.b = $5 AND m.a = latest.version))
		ORDER BY abs(number - $6), read_at DESC, version
		LIMIT $7`,
		stream.Season, l.part, stream.Episode, stream.Size, stream.Version, stream.Number, comparedWith)
	if err != nil {
		return nil, err
	}
	type other struct {
		version accounts.ID
		print   Fingerprint
	}
	var others []other
	for rows.Next() {
		var o other
		var start int64
		var frames []byte
		if err := rows.Scan(&o.version, &start, &frames); err != nil {
			rows.Close()
			return nil, err
		}
		o.print = Fingerprint{Start: time.Duration(start) * time.Millisecond, Frames: decode(frames)}
		others = append(others, o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	compared := []accounts.ID{stream.Version}
	if len(others) == 0 {
		return compared, nil
	}
	batch := &pgx.Batch{}
	for _, o := range others {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m, ok := shared(own, o.print, l.shortest, l.longest)
		a, b, inA, inB := stream.Version, o.version, m.a, m.b
		if bytes.Compare(b[:], a[:]) < 0 {
			a, b, inA, inB = b, a, inB, inA
		}
		var aStart, aEnd, bStart, bEnd *int64
		if ok {
			aStart, aEnd = new(inA.Start.Milliseconds()), new(inA.End.Milliseconds())
			bStart, bEnd = new(inB.Start.Milliseconds()), new(inB.End.Milliseconds())
		}
		batch.Queue(`INSERT INTO stream_matches (part, a, b, a_start_ms, a_end_ms, b_start_ms, b_end_ms) VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (part, a, b) DO UPDATE SET a_start_ms = $4, a_end_ms = $5, b_start_ms = $6, b_end_ms = $7`,
			l.part, a, b, aStart, aEnd, bStart, bEnd)
		compared = append(compared, o.version)
	}
	if err := s.DB.SendBatch(ctx, batch).Close(); err != nil {
		return nil, err
	}
	s.Logger.Debug("The audio of a streamed episode was compared", "episodes", len(others), "type", string(l.kind))
	return compared, nil
}

// agree keeps, as a version's segment of l's type, the stretch its
// season's other episodes agree on (see agreed), or none.
func (s *Service) agree(ctx context.Context, version accounts.ID, l look) error {
	rows, err := s.DB.Query(ctx, `SELECT f.episode, f.size,
			CASE WHEN m.a = $1 THEN m.a_start_ms ELSE m.b_start_ms END,
			CASE WHEN m.a = $1 THEN m.a_end_ms ELSE m.b_end_ms END
		FROM stream_matches m
		JOIN stream_fingerprints f ON f.part = m.part AND f.version = CASE WHEN m.a = $1 THEN m.b ELSE m.a END
		WHERE m.part = $2 AND (m.a = $1 OR m.b = $1) AND m.a_start_ms IS NOT NULL`, version, l.part)
	if err != nil {
		return err
	}
	// Each episode counts once, by the longest stretch one of its versions
	// shares, and so does a file listed for two episodes, by its size.
	type candidate struct {
		stretch span
		size    int64
	}
	longest := map[accounts.ID]candidate{}
	for rows.Next() {
		var episode accounts.ID
		var size, start, end int64
		if err := rows.Scan(&episode, &size, &start, &end); err != nil {
			rows.Close()
			return err
		}
		stretch := span{time.Duration(start) * time.Millisecond, time.Duration(end) * time.Millisecond}
		if stretch.length() > longest[episode].stretch.length() {
			longest[episode] = candidate{stretch, size}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var stretches []span
	sizes := map[int64]bool{}
	for _, episode := range slices.SortedFunc(maps.Keys(longest), func(a, b accounts.ID) int { return bytes.Compare(a[:], b[:]) }) {
		if other := longest[episode]; !sizes[other.size] {
			sizes[other.size] = true
			stretches = append(stretches, other.stretch)
		}
	}
	var start, end *int64
	if found, ok := agreed(stretches, l.shortest); ok {
		start, end = new(found.Start.Milliseconds()), new(found.End.Milliseconds())
	}
	_, err = s.DB.Exec(ctx, `INSERT INTO stream_segments (version, type, size, season, start_ms, end_ms, updated_at)
		SELECT version, $2, size, season, $3, $4, now() FROM stream_fingerprints WHERE version = $1 AND part = $5
		ON CONFLICT (version, type) DO UPDATE SET size = EXCLUDED.size, season = EXCLUDED.season,
			start_ms = EXCLUDED.start_ms, end_ms = EXCLUDED.end_ms, updated_at = now()`,
		version, string(l.kind), start, end, l.part)
	return err
}

// agreed is the stretch of a version's audio its season's other episodes
// agree on, from the stretches each of them shares with it, one per
// episode: those overlapping the one most of them overlap, each by half
// the shorter of the two at least, the longer winning a tie. It runs from
// the later of their middle starts to the earlier of their middle ends,
// so that what a single episode shares next to it, such as a recap, is
// left out. It is none when fewer than agreeing agree, or when what they
// agree on lasts less than shortest.
func agreed(stretches []span, shortest time.Duration) (span, bool) {
	slices.SortFunc(stretches, func(a, b span) int { return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(a.End, b.End)) })
	best, support := -1, 0
	for i, a := range stretches {
		n := 0
		for _, b := range stretches {
			if overlapping(a, b) {
				n++
			}
		}
		if n > support || n == support && best >= 0 && a.length() > stretches[best].length() {
			best, support = i, n
		}
	}
	if support < agreeing {
		return span{}, false
	}
	var starts, ends []time.Duration
	for _, b := range stretches {
		if overlapping(stretches[best], b) {
			starts, ends = append(starts, b.Start), append(ends, b.End)
		}
	}
	slices.Sort(starts)
	slices.Sort(ends)
	found := span{starts[len(starts)/2], ends[(len(ends)-1)/2]}
	if found.length() < shortest {
		return span{}, false
	}
	return found, true
}

// overlapping reports whether two stretches overlap by half the shorter of
// them at least.
func overlapping(a, b span) bool {
	overlap := min(a.End, b.End) - max(a.Start, b.Start)
	return overlap > 0 && 2*overlap >= min(a.length(), b.length())
}

// StreamSegments returns the segments found in the audio of a streamed
// episode's version (see Listen), its intro and its credits, those found,
// while the settings turn the search on: none when the file listened to
// was of another size than size by more than a hundredth, 0 telling none.
func (s *Service) StreamSegments(ctx context.Context, version accounts.ID, size int64) []mediasegments.Segment {
	if !s.streamsOn() {
		return nil
	}
	// Typed as a bigint where first met: compared with 0, PostgreSQL would
	// take it for an integer, which a file over 2 GiB does not fit.
	rows, err := s.DB.Query(ctx, `SELECT type, start_ms, end_ms FROM stream_segments
		WHERE version = $1 AND start_ms IS NOT NULL AND ($2::bigint <= 0 OR abs(size - $2) <= $2 / 100) ORDER BY start_ms`, version, size)
	if err != nil {
		s.Logger.Warn("The segments found in a streamed episode's audio could not be read", "error", err)
		return nil
	}
	segments, err := foundSegments(rows)
	if err != nil {
		s.Logger.Warn("The segments found in a streamed episode's audio could not be read", "error", err)
		return nil
	}
	return segments
}

// foundSegments reads the segments rows list, by their type, start and
// end in milliseconds, as found in the audio.
func foundSegments(rows pgx.Rows) ([]mediasegments.Segment, error) {
	defer rows.Close()
	var segments []mediasegments.Segment
	for rows.Next() {
		var kind string
		var start, end int64
		if err := rows.Scan(&kind, &start, &end); err != nil {
			return nil, err
		}
		segments = append(segments, mediasegments.Segment{Type: mediasegments.Type(kind),
			Start: time.Duration(start) * time.Millisecond, End: time.Duration(end) * time.Millisecond,
			Origin: mediasegments.Origin{Found: mediasegments.InAudio}})
	}
	return segments, rows.Err()
}
