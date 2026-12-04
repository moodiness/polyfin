package jellyfin

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/dlna"
	"github.com/moodiness/polyfin/internal/forwarded"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
)

// The streams of Xtream apps reach them through Polyfin only. A channel's
// is the one the playlist for IPTV apps plays (see streamChannel). A
// movie's or an episode's is the version Polyfin would play for a Jellyfin
// app asking for a file, chosen as for a DLNA device (see playVideo):
// the file as it is, with byte ranges, when the app takes it, else
// converted to MPEG-TS, the one format the account tells the app it gets.
// Xtream apps tell nothing of what they play: they are taken to play
// the common containers and any codec, embedded subtitles included, as the
// players they are built on do; a version above the user's quality group
// or bitrate is converted down, as for any app. The play counts toward
// the user's playbacks at once, shows in sessions as the sign-in's device,
// and marks the title played once past Marked played after (%), as a DLNA
// device's does: apps send no position, so Polyfin keeps no resume point.

// xtreamPlayer is how Xtream apps play movies and episodes, xtreamProfile
// what they play (see the comment above).
var xtreamPlayer = playerApp{name: xtreamApp, prefix: accounts.AppLinkXtream, marks: true, limited: http.StatusServiceUnavailable, plain: true}

var xtreamProfile = &playback.DeviceProfile{
	Name: "Xtream",
	DirectPlayProfiles: []playback.DirectPlayProfile{{Type: "Video",
		Container: "mkv,webm,mp4,m4v,mov,avi,ts,mpegts,m2ts,mpeg,mpg,wmv,asf,flv,3gp,ogv"}},
	TranscodingProfiles: []playback.TranscodingProfile{{Container: "ts", Type: "Video", VideoCodec: "h264", AudioCodec: "aac,ac3,eac3,mp3",
		Protocol: "hls", Context: "Streaming", OneFile: true}},
	SubtitleProfiles: []playback.SubtitleProfile{
		{Format: "srt", Method: "Embed"}, {Format: "subrip", Method: "Embed"}, {Format: "ass", Method: "Embed"},
		{Format: "ssa", Method: "Embed"}, {Format: "webvtt", Method: "Embed"}, {Format: "mov_text", Method: "Embed"},
		{Format: "pgssub", Method: "Embed"}, {Format: "dvdsub", Method: "Embed"}, {Format: "dvbsub", Method: "Embed"},
	},
}

// xtreamLive serves a channel's stream, /live/{user}/{password}/{n}.ts,
// as the playlist for IPTV apps does, until the sign-in no longer opens
// it. A channel of number n the user does not see is 404.
func (h *Handler) xtreamLive(w http.ResponseWriter, r *http.Request) {
	link, user, ok := h.openXtream(w, r)
	if !ok {
		return
	}
	name, extension, _ := strings.Cut(r.PathValue("file"), ".")
	number, ok := xtreamNumbered(name)
	if !ok || extension != "" && extension != "ts" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	id, err := h.Library.XtreamItemID(r.Context(), number)
	if errors.Is(err, library.ErrNotFound) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	h.streamChannel(w, r, xtreamOutput, link, user, id, h.reopenXtream(r))
}

// xtreamVideo serves the stream of a movie, /movie/{user}/{password}/{n}.*,
// or of an episode, /series/{user}/{password}/{n}.*, of kind, until the
// sign-in no longer opens it (see watchIPTVLink). A number of another
// kind, or of a title the user may not reach, is 404.
func (h *Handler) xtreamVideo(kind library.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		link, user, ok := h.openXtream(w, r)
		if !ok {
			return
		}
		number, ok := xtreamFileNumber(r.PathValue("file"))
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		item, err := h.xtreamItem(ctx, user, number)
		if errors.Is(err, library.ErrNotFound) || err == nil && item.Kind != kind {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err != nil {
			h.internalError(w, r, err)
			return
		}
		go h.watchIPTVLink(ctx, cancel, r, h.reopenXtream(r), false)
		counted := h.meteredDevice(w, r, link.ID)
		defer counted.release()
		play := dlna.Play{Device: dlna.Device{ID: link.ID, Name: link.Name, Address: forwarded.Client(r)}, User: user, Item: item}
		h.playVideo(counted, r.WithContext(ctx), play, xtreamPlayer, h.fileRequest(user, xtreamProfile, false), nil)
	}
}
