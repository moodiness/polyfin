package jellyfin

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/hls"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/subtitles"
)

func styledCodec(codec string) bool {
	return strings.EqualFold(codec, "ass") || strings.EqualFold(codec, "ssa")
}

// styledTrack resolves the very index PlaybackInfo advertised. Files added
// after the first listing may follow the embedded tracks and OCR copies.
// Keep the track read out of playlist requests and repeated segment reads.
func (h *Handler) styledTrack(ctx context.Context, item accounts.ID, version library.Version, analysis media.Analysis, files versionSubtitles, index int) *hls.StyledSubtitle {
	stream := index - len(files.front)
	var file *library.ExternalSubtitle
	switch {
	case index < 0:
		return nil
	case stream < 0:
		file = &files.front[index]
	case index >= playback.TailBase(analysis, len(files.front)):
		if len(files.later) == 0 {
			return nil
		}
		tail, ok := h.tailAt(ctx, item, version, files, index)
		if !ok || tail.Copy != nil {
			return nil
		}
		file = &files.later[tail.Later]
	case !slices.ContainsFunc(analysis.Streams, func(s media.Stream) bool {
		return s.Index == stream && s.Type == "subtitle" && styledCodec(s.Codec)
	}):
		return nil
	}
	key := "stream " + strconv.Itoa(stream)
	if file != nil {
		if !styledCodec(file.Format) {
			return nil
		}
		key = "file " + file.ID.String()
	}
	return &hls.StyledSubtitle{Key: key, Read: func(ctx context.Context) ([]byte, [][]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, trackWait)
		defer cancel()
		var text subtitleText
		if file != nil {
			var err error
			text, err = h.subtitleFile(ctx, *file)
			if err != nil {
				return nil, nil, err
			}
			if text.script == nil || len(text.script.Events) == 0 {
				return nil, nil, errors.New("missing ASS or SSA script")
			}
		} else {
			var ok bool
			text, ok = h.embeddedText(ctx, version, analysis, stream)
			if !ok {
				return nil, nil, errors.New("missing embedded subtitle")
			}
			if text.script == nil {
				// A remux may have extracted only timed text from a
				// container without a usable subtitle index.
				return subtitles.ASS(text.cues), nil, nil
			}
		}
		var fonts [][]byte
		for _, s := range analysis.Streams {
			if !playback.Attached(s) || !slices.Contains(fontMimeTypes, attachmentMimeType(s)) {
				continue
			}
			data, err := h.Playback.Attachment(ctx, version, analysis, s.Index)
			if err != nil {
				break
			}
			fonts = append(fonts, data)
		}
		return text.script.Bytes(), fonts, nil
	}}
}
