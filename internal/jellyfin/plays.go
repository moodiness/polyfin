package jellyfin

import (
	"cmp"
	"context"
	"net/http"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/plays"
	"github.com/moodiness/polyfin/internal/userdata"
)

// refusePlay answers a PlaybackInfo that plays nothing with code, as
// Jellyfin does (NoCompatibleStream, or RateLimitExceeded, which
// jellyfin-web tells as media that cannot be played at this time), and
// tells PlayFailed of it for reason. item is the title opened, empty when
// it is not known.
func (h *Handler) refusePlay(w http.ResponseWriter, r *http.Request, user accounts.User, item library.Item, trace *playTrace, code, reason string) {
	trace.Failure = reason
	writeJSON(w, http.StatusOK, noCompatibleStream{MediaSources: []MediaSourceInfo{}, ErrorCode: code})
	h.playFailed(r, user, callerFrom(r.Context()).Device, item, reason)
}

// streamFailed tells PlayFailed that the stream of item broke for user,
// on the app of the device whose identifier deviceID is, as the stream's
// address carries it: stream requests carry no other credentials.
func (h *Handler) streamFailed(r *http.Request, user accounts.User, item library.Item, deviceID string) {
	if h.PlayFailed == nil && h.History == nil {
		return
	}
	device := callerFrom(r.Context()).Device
	if device.DeviceID == "" && deviceID != "" {
		if devices, err := h.Accounts.Devices(r.Context(), user.ID); err == nil {
			for _, d := range devices {
				if d.DeviceID == deviceID {
					device = d
					break
				}
			}
		}
	}
	if h.History != nil && r.Context().Err() == nil {
		h.History.ReportAttempt(query(r, "playSessionId"), user.ID, device.ID, item.ID, plays.ReportFailure, false, nil)
	}
	h.playFailed(r, user, device, item, plays.FailedStream)
}

// playFailed tells PlayFailed, when set, that user's play of item on
// device failed for reason. The notifications keep one per user and title
// an hour.
func (h *Handler) playFailed(r *http.Request, user accounts.User, device accounts.Device, item library.Item, reason string) {
	if h.PlayFailed == nil || r.Context().Err() != nil {
		return
	}
	h.PlayFailed(plays.Failure{User: user.ID, UserName: user.Name, App: device.Client, DeviceName: device.DeviceName, Title: playedTitle(item),
		Reason: reason, At: h.now()})
}

// playsReports are the kinds of tracker reports, by the kind of playback
// report.
var playsReports = map[playbackEvent]int{
	playbackStarted:    plays.ReportStart,
	playbackProgressed: plays.ReportProgress,
	playbackStopped:    plays.ReportStop,
}

// followPlayback tells the playbacks Polyfin follows (see Options.Plays)
// of a report about item, whose length is runtime for a song. playing is
// what the device was known to play before it.
func (h *Handler) followPlayback(ctx context.Context, user accounts.User, device accounts.Device, event playbackEvent, state playback.PlayState, positionKnown bool,
	playing playback.NowPlaying, item library.Item, runtime time.Duration) {
	if h.Plays == nil {
		return
	}
	if playing.Item == state.Item || state.Item == (accounts.ID{}) {
		state.PlayMethod = cmp.Or(state.PlayMethod, playing.PlayMethod)
		state.PlaySessionID = cmp.Or(state.PlaySessionID, playing.PlaySessionID)
	}
	if h.History != nil {
		switched := false
		if h.Playback != nil && state.PlaySessionID != "" {
			_, switched = h.Playback.SwitchedTo(state.PlaySessionID)
		}
		report := playsReports[event]
		if event == playbackStopped && state.Failed {
			report = plays.ReportFailedStop
		}
		var received func(accounts.ID) float64
		if h.Playback != nil && !state.Paused && report == plays.ReportProgress {
			received = h.Playback.ReceivedRate
			if positionKnown && !state.Failed && playing.Item == item.ID &&
				playing.PlaySessionID == state.PlaySessionID && state.Position > playing.Reported {
				report = plays.ReportAdvancing
			}
		}
		h.History.ReportAttempt(state.PlaySessionID, user.ID, device.ID, item.ID, report, switched, received)
		if report == plays.ReportAdvancing && state.PlaySessionID != "" && h.Sent != nil {
			local := callerFrom(ctx).local
			if device.Playback.For(local).Adaptive {
				rate := h.Sent.Rate(device.ID.String(), state.PlaySessionID)
				h.History.ObserveDelivery(state.PlaySessionID, user.ID, device.ID, item.ID, local, rate)
			}
		}
	}
	method, converted := h.playMethod(state)
	h.Plays.Report(plays.Report{
		Kind:          playsReports[event],
		Device:        device.ID,
		DeviceID:      device.DeviceID,
		User:          user.ID,
		UserName:      user.Name,
		App:           device.Client,
		DeviceName:    device.DeviceName,
		Title:         playedTitleOf(item, runtime),
		Position:      state.Position,
		PositionKnown: positionKnown,
		Paused:        state.Paused,
		Method:        method,
		Converted:     converted,
		Sent:          h.sentSoFar(device.ID.String()),
	})
}

// playMethod tells how a playback reaches its app: as the app reports it,
// except that apps report the streams Polyfin sends over HLS as converted,
// even those it only remuxes: the encodings of the play session tell
// which, while they run, and what a conversion converts. It is empty when
// neither tells.
func (h *Handler) playMethod(state playback.PlayState) (string, plays.Converted) {
	switch state.PlayMethod {
	case "DirectPlay":
		return plays.DirectPlay, plays.Converted{}
	case "DirectStream":
		return plays.DirectStream, plays.Converted{}
	case "Transcode":
	default:
		return "", plays.Converted{}
	}
	if state.PlaySessionID == "" || h.Playback == nil {
		return "", plays.Converted{}
	}
	method, converted := "", plays.Converted{}
	for _, running := range h.Playback.Encodings() {
		if running.Key.Session != state.PlaySessionID || !running.Opened {
			continue
		}
		if running.Video != nil || running.AudioCodec != "" {
			// An app switching audio track runs two encodings a moment:
			// what either converts counts.
			method = plays.Conversion
			converted = converted.Or(plays.Converted{Video: running.Video != nil, Audio: running.AudioCodec != ""})
		} else if method == "" {
			method = plays.DirectStream
		}
	}
	return method, converted
}

// playedTitle describes item for the playbacks Polyfin follows; a song
// lasts its item's runtime.
func playedTitle(item library.Item) plays.Title { return playedTitleOf(item, item.Runtime) }

// playedTitleOf is playedTitle for a song that lasts runtime, the length
// its playback tells.
func playedTitleOf(item library.Item, runtime time.Duration) plays.Title {
	t := plays.Title{Item: item.ID, Name: item.Name}
	switch item.Kind {
	case library.KindMovie:
		t.Kind = plays.Movie
	case library.KindVideo:
		t.Kind = plays.HomeVideo
	case library.KindEpisode:
		t.Kind = plays.Episode
		t.SeriesID, t.SeriesName, t.Season, t.Episode = item.SeriesID, item.SeriesName, item.ParentIndexNumber, item.IndexNumber
	case library.KindChannel:
		t.Kind = plays.Channel
		t.ChannelID, t.ChannelName = item.ID, item.Name
	case library.KindRecording:
		t.Kind = plays.Recording
	case library.KindReplay:
		t.Kind = plays.Replay
	case library.KindTrack:
		t.Kind = plays.Song
		t.Length, t.AlbumID, t.Album, t.Podcast = runtime, item.AlbumID, item.Album, item.Podcast
		for _, a := range item.Artists {
			t.Artists = append(t.Artists, plays.Artist{ID: a.ID, Name: a.Name})
		}
	case library.KindAudiobook:
		t.Kind = plays.Audiobook
	case library.KindThemeSong:
		t.Audio = true
	}
	if item.Channel != nil {
		t.ChannelID, t.ChannelName = item.Channel.ID, item.Channel.Name
	}
	switch {
	case len(item.Artists) > 0:
		t.Artist = item.Artists[0].Name
	case len(item.AlbumArtists) > 0:
		t.Artist = item.AlbumArtists[0].Name
	}
	return t
}

// listenedTo reports whether item's plays are its listens (see Listened):
// a song, not a podcast's episode, whose user data follows its reports as
// before.
func listenedTo(item library.Item) bool {
	return item.Kind == library.KindTrack && !item.Podcast
}

// Listened counts a listen of a song (see plays.ListenOf) in its user's
// data, as Jellyfin apps read it: one more play, played, dated when the
// listen started. The user's apps are told, as of a stop.
func (h *Handler) Listened(ctx context.Context, l plays.Listen) {
	ctx = context.WithoutCancel(ctx)
	saved, err := h.UserData.Change(ctx, l.User, []userdata.Item{{ID: l.Song, Song: true}}, func(d *userdata.Data) { d.Listen(l.Started) })
	if err != nil {
		h.Logger.Warn("A listen could not be counted", "error", err)
		return
	}
	user, err := h.Accounts.User(ctx, l.User)
	if err != nil {
		return
	}
	item, err := h.Library.Item(ctx, user, l.Song)
	if err != nil {
		// The song is no longer the user's: no app shows it.
		return
	}
	h.userDataChanged(user, []library.Item{item})
	h.userDataSaved(user, []library.Item{item}, saved, userdata.SavedPlaybackFinished)
}
