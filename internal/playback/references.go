package playback

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
)

// LearnReferences fills in a count a client requires but ffprobe omitted.
// Use the file's cached header. Leave live sources, disc inputs and
// providers with a connection limit alone. A failed read must never
// disqualify an otherwise playable version.
func (s *Service) LearnReferences(ctx context.Context, version library.Version, a media.Analysis) (media.Analysis, bool) {
	if !a.Remote || version.HoldsConnection || s.ReadsInput(version) || Manifest(a) {
		return a, false
	}
	i := slices.IndexFunc(a.Streams, func(t media.Stream) bool { return t.Type == "video" && !t.AttachedPicture })
	if i < 0 || a.Streams[i].Codec != "h264" || a.Streams[i].RefFrames != 0 {
		return a, false
	}
	if _, failed := s.unknownRefs.Get(version.ID); failed {
		return a, false
	}
	stream := a.Streams[i]
	result, _, _ := s.flight.Do("refs "+version.ID.String(), func() (any, error) {
		if known, ok := s.analyses.Get(version.ID); ok && i < len(known.Streams) && known.Streams[i].Index == stream.Index && known.Streams[i].RefFrames > 0 {
			return known, nil
		}
		probe, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if s.limited(probe, version) {
			return nil, nil
		}
		in, release, err := s.probeInput(probe, version)
		if err != nil {
			return nil, nil
		}
		defer release()
		n := s.ffprobe().H264References(probe, in, stream.Index)
		if n == 0 {
			if ctx.Err() == nil {
				s.unknownRefs.Put(version.ID, struct{}{})
			}
			return nil, nil
		}
		learned := a
		learned.Streams = slices.Clone(a.Streams)
		learned.Streams[i].RefFrames = n
		// Avoid overwriting a reanalysis or reviving an evicted file.
		if before, err := json.Marshal(a); err == nil {
			path := []string{"streams", strconv.Itoa(i), "refFrames"}
			tag, err := s.db.Exec(ctx, "UPDATE media_analyses SET analysis=jsonb_set(analysis, $2, to_jsonb($3::int)) WHERE version_id=$1 AND analysis=$4", version.ID, path, n, before)
			if err != nil && ctx.Err() == nil {
				s.logger.Warn("Saving the reference frame count failed", "error", err)
			} else if err == nil && tag.RowsAffected() == 1 {
				s.analyses.Put(version.ID, learned)
			}
		}
		return learned, nil
	})
	learned, ok := result.(media.Analysis)
	return learned, ok
}
