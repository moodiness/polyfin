package jellyfin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/forwarded"
	"github.com/moodiness/polyfin/internal/hls"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localization"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/plays"
	"github.com/moodiness/polyfin/internal/relayed"
	"github.com/moodiness/polyfin/internal/stremio"
)

func (h *Handler) playbackRoutes(rt *router) {
	signedIn := func(method, pattern string, handler http.HandlerFunc) {
		rt.handle(method, pattern, h.authenticated(handler))
	}
	signedIn(http.MethodGet, "/Items/{itemId}/PlaybackInfo", h.playbackInfo)
	signedIn(http.MethodPost, "/Items/{itemId}/PlaybackInfo", h.playbackInfo)
	signedIn(http.MethodGet, "/Polyfin/Playback/Starting", h.playbackStarting)
	signedIn(http.MethodGet, "/Polyfin/Playback/Badges", h.playingBadges)
	// Players fetch media, subtitles and the fonts they use without
	// credentials, as Jellyfin allows: see streamAccess. They may carry a
	// token in the query string (see tokensInQuery). What the media
	// routes send is counted (see metered).
	rt.handle(http.MethodGet, "/Videos/{itemId}/{file}", tokensInQuery(h.meteredFile(h.stream)))
	rt.handle(http.MethodGet, "/Videos/{itemId}/hls1/{playlistId}/{file}", tokensInQuery(h.meteredStream(h.hlsSegment)))
	rt.handle(http.MethodGet, "/Videos/{itemId}/{mediaSourceId}/Subtitles/{index}/{file}", tokensInQuery(http.HandlerFunc(h.subtitle)))
	rt.handle(http.MethodGet, "/Videos/{itemId}/{mediaSourceId}/Subtitles/{index}/{startTicks}/{file}", tokensInQuery(http.HandlerFunc(h.subtitle)))
	rt.handle(http.MethodGet, "/Videos/{itemId}/{mediaSourceId}/Attachments/{index}", tokensInQuery(http.HandlerFunc(h.attachment)))
	rt.handle(http.MethodGet, "/Items/{itemId}/Download", tokensInQuery(h.meteredFile(h.download)))
	signedIn(http.MethodDelete, "/Videos/ActiveEncodings", h.stopEncodings)

	signedIn(http.MethodPost, "/Sessions/Playing", h.reportPlayback("playbackStartInfo", playbackStarted))
	signedIn(http.MethodPost, "/Sessions/Playing/Progress", h.reportPlayback("playbackProgressInfo", playbackProgressed))
	// Moonfin's web app reports a play's stop as its page closes, with a
	// beacon, which carries no header: its token is in the query string.
	rt.handle(http.MethodPost, "/Sessions/Playing/Stopped", tokensInQuery(h.authenticated(h.reportPlayback("playbackStopInfo", playbackStopped))))
	signedIn(http.MethodPost, "/Sessions/Playing/Ping", h.pingPlayback)
	signedIn(http.MethodGet, "/Sessions", h.listSessions)
	for _, prefix := range []string{"/PlayingItems/{itemId}", "/Users/{userId}/PlayingItems/{itemId}"} {
		signedIn(http.MethodPost, prefix, h.legacyReport(playbackStarted))
		signedIn(http.MethodPost, prefix+"/Progress", h.legacyReport(playbackProgressed))
		signedIn(http.MethodDelete, prefix, h.legacyReport(playbackStopped))
	}
}

// record applies a playback report to the device's session and to the
// user's data. A stop that gives no position was at the last position the
// device's progress reports gave for the item, when they gave one: apps
// that send no position on stopping keep their resume point, where
// Jellyfin would mark the item played. An active play without progress
// keeps Jellyfin's rule. With no active play, track protects an existing
// resume point even when the server has restarted.
func (h *Handler) record(r *http.Request, event playbackEvent, state playback.PlayState, positionKnown bool) {
	// The report is saved even if the app hangs up after sending it.
	ctx := context.WithoutCancel(r.Context())
	state.ClientProgress = playback.ClientKeepsProgress(ctx)
	c := callerFrom(ctx)
	played := h.titles.device(c.Device.ID)
	played.mu.Lock()
	defer played.mu.Unlock()
	before, had := h.sessions.Playing(c.Device.ID)
	session := h.ownedSession(ctx, state.PlaySessionID)
	title := state.Item
	if title == (accounts.ID{}) && event != playbackStarted {
		title = before.Item
	}
	title = h.titleOf(title)
	if !played.accept(event, session, title, had, h.now()) {
		// An old stream can still have a conversion of its own to end.
		if event == playbackStopped && session != played.latest {
			h.stopConversion(played, session)
		}
		return
	}
	current, switched := true, false
	if event != playbackStopped {
		current, switched = h.leaveTitle(played, title, event, session)
	}
	state.SubtitleFallback = h.trackChoices.fallbackFor(c.User.ID, c.Device.ID, title, event, state, before)
	var stop *endedTitle
	switch event {
	case playbackStarted:
		h.sessions.Start(c.Device.ID, c.User.ID, state)
	case playbackProgressed:
		h.sessions.Progress(c.Device.ID, c.User.ID, state, positionKnown)
		// A paused channel keeps its buffer growing.
		if session != "" {
			h.Playback.KeepWatching(session)
		}
	case playbackStopped:
		if had && session == "" && positionKnown {
			stop = &played.ended[len(played.ended)-1]
		}
		h.stopConversion(played, session)
		h.sessions.Stop(c.Device.ID)
		// Another of the user's devices may go on from it at once.
		h.served.stopped(c.User.ID, c.Device.ID)
		if !positionKnown && had && before.Progressed && (state.Item == (accounts.ID{}) || state.Item == before.Item) {
			state.Position, positionKnown = before.Reported, true
			state.InferredPosition = true
		}
	}
	h.followTorrents(c.Device.ID, c.User.ID, event, current, switched, had)
	h.recorded(ctx, event, state, positionKnown, before, had, stop)
}

// ownedSession leaves another user's conversions and buffers alone.
func (h *Handler) ownedSession(ctx context.Context, session string) string {
	if session != "" && h.ownsPlaySession(ctx, session) {
		return session
	}
	return ""
}

func (h *Handler) stopConversion(played *titlePlay, session string) {
	if session != "" {
		h.Playback.StopRemux(session)
		played.sessions = slices.DeleteFunc(played.sessions, func(s string) bool { return s == session })
	}
}

// recorded follows a report accepted by the device, with its lock held.
// stop identifies a stop with a position but no play session ID.
func (h *Handler) recorded(ctx context.Context, event playbackEvent, state playback.PlayState, positionKnown bool, before playback.NowPlaying, had bool, stop *endedTitle) {
	c := callerFrom(ctx)
	if event == playbackStopped && h.Thumbnails != nil {
		h.Thumbnails.Wake()
	}
	var item library.Item
	var completed, found bool
	if event == playbackStopped && state.Failed {
		item, found = h.failedStop(ctx, c.User, c.Device, state, positionKnown, before)
	} else {
		item, completed, found = h.track(ctx, c.User, c.Device, event, state, positionKnown, before, stop)
	}
	if found {
		if event != playbackStopped && (!had || state.Item != before.Item && state.Item != (accounts.ID{})) &&
			(item.Kind == library.KindEpisode || item.Kind == library.KindMovie) && h.Accounts.Settings().PrepareAhead {
			h.pickedFromRow(c.User.ID, item.ID)
		}
		h.publishPlayback(c, event, state, positionKnown, item, completed)
	}
}

// failedStop follows a stop the app reports as failed. As with Jellyfin,
// the tracking services hear nothing of it, and the user's data stays as
// it was, but for a song that played long enough before it failed: the
// playbacks Polyfin follows, which learn that it stopped, record it in
// the activity log and count it a listen (see Listened). playing is what
// the device was known to play before. It returns the item played, found
// false when there is none.
func (h *Handler) failedStop(ctx context.Context, user accounts.User, device accounts.Device, state playback.PlayState, positionKnown bool,
	playing playback.NowPlaying) (item library.Item, found bool) {
	id := state.Item
	if id == (accounts.ID{}) {
		id = playing.Item
	}
	if id == (accounts.ID{}) {
		return library.Item{}, false
	}
	item, err := h.played(ctx, user, id)
	if err != nil {
		return library.Item{}, false
	}
	// A pre-roll's play is followed nowhere (see prerolls.go).
	if item.Kind != library.KindPreroll {
		h.confirmVersion(ctx, user.ID, device.ID, item.ID, playbackStopped, state, playing)
		h.followPlayback(ctx, user, device, playbackStopped, state, positionKnown, playing, item, item.Runtime)
	}
	return item, true
}

// sessionWindow is how recently a device must have been active to count as
// a session, unless the request says otherwise.
const sessionWindow = 10 * time.Minute

// listSessions lists the signed-in devices active lately, with what they
// play: the caller's own, or everyone's for an administrator. A device
// holding a socket is active. With controllableByUserId, only the sessions
// that user may send commands to are listed.
func (h *Handler) listSessions(w http.ResponseWriter, r *http.Request) {
	b := bindErrors{}
	seconds, limited := b.int32(r, "activeWithinSeconds")
	controllerID, controlled := b.guid(r, "controllableByUserId")
	if len(b) > 0 {
		validationProblem(w, b)
		return
	}
	window := sessionWindow
	if limited {
		window = time.Duration(seconds) * time.Second
	}
	deviceID := query(r, "deviceId")
	caller := callerFrom(r.Context())
	var controller accounts.User
	if controlled {
		var ok bool
		if controller, ok = h.targetUser(w, r, controllerID, true, unknownListingUser); !ok {
			return
		}
	}
	users := []accounts.User{caller.User}
	// Like Jellyfin, a user allowed to control other users' apps is shown
	// them when asking which sessions they can control.
	if caller.User.IsAdministrator || controlled && caller.User.RemoteControl {
		all, err := h.Accounts.Users(r.Context())
		if err != nil {
			h.internalError(w, r, err)
			return
		}
		users = all
	}
	sessions := []SessionInfo{}
	for _, user := range users {
		if controlled && !mayControl(controller, user.ID) {
			continue
		}
		devices, err := h.Accounts.Devices(r.Context(), user.ID)
		if err != nil {
			h.internalError(w, r, err)
			return
		}
		for _, device := range devices {
			playing, isPlaying := h.sessions.Playing(device.ID)
			connected := h.sockets.latest(device.ID) != nil
			if deviceID != "" && device.DeviceID != deviceID || !isPlaying && !connected && time.Since(device.LastActivityAt) > window {
				continue
			}
			controllable := h.controllable(device)
			if controlled && !controllable {
				continue
			}
			info := newSessionInfo(device, user, h.ServerID, controllable)
			if isPlaying {
				h.describePlaying(r, user, &info, playing)
			}
			h.describeViewing(r, user, &info, device.ID)
			sessions = append(sessions, info)
		}
		// DLNA devices play for a user without signing in, and take no
		// commands.
		if !controlled {
			for _, info := range h.dlnaSessionInfos(r, user) {
				if deviceID == "" || info.DeviceId == deviceID {
					sessions = append(sessions, info)
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, sessions)
}

// describePlaying adds what a device plays to its session.
func (h *Handler) describePlaying(r *http.Request, user accounts.User, info *SessionInfo, playing playback.NowPlaying) {
	info.LastPlaybackCheckIn = Time(playing.CheckedIn)
	if !playing.PausedAt.IsZero() {
		info.LastPausedDate = new(Time(playing.PausedAt))
	}
	info.PlayState = PlayerStateInfo{
		PositionTicks:       new(int64(playing.Position / 100)),
		CanSeek:             playing.CanSeek,
		IsPaused:            playing.Paused,
		IsMuted:             playing.Muted,
		VolumeLevel:         playing.VolumeLevel,
		AudioStreamIndex:    playing.AudioStreamIndex,
		SubtitleStreamIndex: playing.SubtitleStreamIndex,
		MediaSourceId:       playing.MediaSourceID,
		PlayMethod:          playing.PlayMethod,
		RepeatMode:          playing.RepeatMode,
		PlaybackOrder:       playing.PlaybackOrder,
	}
	device, deviceErr := accounts.ParseID(info.Id)
	if deviceErr == nil {
		info.TranscodingInfo = h.transcodingInfo(r.Context(), device, playing)
	}
	item, err := h.played(r.Context(), user, playing.Item)
	if err != nil {
		return
	}
	// Jellyfin describes the item as on its page, without what concerns
	// the user or managing the item; a song tells whether it has lyrics,
	// for the lyrics button of the apps controlling it, and its gain.
	var state userState
	if item.Kind == library.KindTrack {
		state.lyrics = h.Lyrics.Known(r.Context(), []accounts.ID{item.ID})
		state.gains = h.gains(r.Context(), []library.Item{item})
	}
	dto := h.newItemDto(item, nil, true, state)
	var versions []library.Version
	if versioned(item.Kind) {
		// The player may report the title's identifier while playing a
		// different version. Keep its identifiers, but describe the tracks
		// and chapters of the same version as the dashboard.
		selected := playing.Item
		if source, ok := h.playedVersion(device, playing); ok {
			selected = source
		}
		dto.Id = playing.Item.String()
		versions = h.addCachedStreams(r, user, &dto, item, selected)
	} else {
		versions = h.addMediaSources(r, user, &dto, item, playing.Item, false)
	}
	dto.MediaSources, dto.HasSubtitles, dto.People, dto.RemoteTrailers = nil, nil, nil, nil
	dto.CanDelete, dto.CanDownload, dto.LockData, dto.LockedFields, dto.Tags = nil, nil, nil, nil, nil
	dto.Etag, dto.SortName, dto.PlayAccess, dto.DisplayPreferencesId = "", "", "", ""
	dto.UserData = UserItemData{}
	dto.Trickplay = h.trickplayManifest(r.Context(), user, item, versions, playing.Item)
	info.NowPlayingItem = &dto
}

// title resolves the item a player opens: a movie or an episode, by its own
// identifier or by one of its versions'.
func (h *Handler) title(ctx context.Context, user accounts.User, opened accounts.ID) (library.Item, error) {
	item, err := h.played(ctx, user, opened)
	if err == nil && item.Kind == library.KindChannel {
		return library.Item{}, library.ErrNotFound
	}
	return item, err
}

// errNoSources is played's answer for an item the user sees that plays
// nothing itself: a folder, a series, a season, a collection or a library.
// It is library.ErrNotFound to every caller, but PlaybackInfo and the
// stream answer it 400, as Jellyfin answers an item without media sources:
// GetStaticMediaSources throws ArgumentException for it
// (MediaSourceManager.cs at v12.4, lines 383-393), which the exception
// middleware answers 400 (ExceptionMiddleware.cs, line 127).
var errNoSources = fmt.Errorf("%w: the item has no media sources", library.ErrNotFound)

// played resolves what a player opens: a movie, an episode, a replay, a
// channel, a recording, a track or an audiobook, by its own identifier or
// by one of its versions'; errNoSources for an item of another kind.
func (h *Handler) played(ctx context.Context, user accounts.User, opened accounts.ID) (library.Item, error) {
	item, err := h.Library.Item(ctx, user, opened)
	if errors.Is(err, library.ErrNotFound) {
		if owner, ok := h.Library.SavedVersionOwner(ctx, opened); ok {
			item, err = h.Library.Item(ctx, user, owner)
		} else if recording, ok := h.recordingTitle(ctx, user, opened); ok {
			return recording, nil
		}
	}
	if err != nil {
		return library.Item{}, err
	}
	if !hasSources(item.Kind) {
		return library.Item{}, errNoSources
	}
	return item, nil
}

// hasSources reports whether items of kind play, with versions of their
// own: Jellyfin's IHasMediaSources.
func hasSources(kind library.Kind) bool {
	switch kind {
	case library.KindMovie, library.KindVideo, library.KindEpisode, library.KindReplay, library.KindChannel, library.KindTrack, library.KindAudiobook,
		library.KindExtra, library.KindThemeSong, library.KindPreroll:
		return true
	}
	return false
}

// looseInt is a number an app may leave out, or send null or empty: set
// tells whether it sent one. Like any number of a request body (see
// bodyOptions), it comes as a JSON number or a string holding one.
type looseInt struct {
	value int64
	set   bool
}

func (n *looseInt) UnmarshalJSON(data []byte) error {
	text := strings.Trim(string(data), `"`)
	if text == "null" || strings.TrimSpace(text) == "" {
		return nil
	}
	value, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil {
		return err
	}
	*n = looseInt{value: value, set: true}
	return nil
}

// playbackInfoRequest is the PlaybackInfoDto apps post.
type playbackInfoRequest struct {
	trace                *playTrace
	MaxStreamingBitrate  looseInt
	AudioStreamIndex     looseInt
	SubtitleStreamIndex  looseInt
	MediaSourceId        string
	StartTimeTicks       looseInt
	DeviceProfile        *playback.DeviceProfile
	EnableDirectPlay     *bool
	EnableDirectStream   *bool
	AllowAudioStreamCopy *bool
	AllowVideoStreamCopy *bool
	// userLimit is the lower of the account and device limits, 0 for none.
	userLimit int64
	// group is the user's quality group, 0 for none, and conversionHeight
	// the settings' cap on the height of converted video (see limitHeight).
	group, conversionHeight int
	// progressive lets a version be streamed as one file, to an app whose
	// device profile asks for it (see downloadsConverted).
	progressive bool
	// directPlayOff is set when the app itself sent EnableDirectPlay false,
	// as the Jellyfin app for Android does after playback errors, rather
	// than Polyfin for a DLNA device or a guest: the direct-play check
	// still runs, and gives DirectPlayError (see playback.Options).
	directPlayOff bool
	// convertSound converts the audio of the user's videos and channels,
	// evened, the video copied where it would play as it is (see
	// soundConverted).
	convertSound bool
	// filePlayer is set for an app that plays a version's file as it is
	// whatever the answer, reading its subtitle tracks itself (see
	// playsFiles).
	filePlayer bool
	// viewer is the user the play is for, whose track preferences choose
	// a channel's audio track (see liveSource).
	viewer accounts.User
}

// Jellyfin's ticks are 100 ns each. Check the range before converting
// to nanoseconds, since even a value that fits int64 can wrap to zero.
func ticksFitDuration(value int64) bool {
	return value >= math.MinInt64/100 && value <= math.MaxInt64/100
}

func parseTickDuration(raw string) (time.Duration, bool) {
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || !ticksFitDuration(value) {
		return 0, false
	}
	return time.Duration(value) * 100, true
}

// Converted tracks and downloads start at zero for an absent or invalid offset.
func requestedStart(r *http.Request) time.Duration {
	start, _ := parseTickDuration(query(r, "startTimeTicks"))
	return max(0, start)
}

// playbackInfo answers what an app needs to play an item: its version's
// description, whether the app can play it as it is, and a play session.
func (h *Handler) playbackInfo(w http.ResponseWriter, r *http.Request) {
	arrived := time.Now()
	b := bindErrors{}
	opened := b.pathID(r, "itemId")
	var request playbackInfoRequest
	if bitrate, ok := b.int32(r, "maxStreamingBitrate"); ok {
		request.MaxStreamingBitrate = looseInt{int64(bitrate), true}
	}
	if index, ok := b.int32(r, "audioStreamIndex"); ok {
		request.AudioStreamIndex = looseInt{int64(index), true}
	}
	if index, ok := b.int32(r, "subtitleStreamIndex"); ok {
		request.SubtitleStreamIndex = looseInt{int64(index), true}
	}
	if value, ok := b.bool(r, "enableDirectPlay"); ok {
		request.EnableDirectPlay = new(value)
	}
	if value, ok := b.bool(r, "enableDirectStream"); ok {
		request.EnableDirectStream = new(value)
	}
	if value, ok := b.bool(r, "allowAudioStreamCopy"); ok {
		request.AllowAudioStreamCopy = new(value)
	}
	if value, ok := b.bool(r, "allowVideoStreamCopy"); ok {
		request.AllowVideoStreamCopy = new(value)
	}
	request.MediaSourceId = query(r, "mediaSourceId")
	if start := b.ticks(r, "startTimeTicks"); start != nil {
		request.StartTimeTicks = looseInt{*start, true}
	}
	var body []byte
	if r.Method == http.MethodPost {
		var read bool
		if body, read = h.readPlaybackInfoBody(w, r, b, &request); !read {
			return
		}
	}
	h.logAppRequest(r, body)
	listRequested := request.MediaSourceId == ""
	if !ticksFitDuration(request.StartTimeTicks.value) {
		b.add("startTimeTicks", notValid(strconv.FormatInt(request.StartTimeTicks.value, 10)))
	}
	request.directPlayOff = request.EnableDirectPlay != nil && !*request.EnableDirectPlay
	// The Jellyfin iOS app's native player gets over HLS what Jellyfin
	// would stream it as one file (see iosNativeOverHLS).
	if iosNativePlayer(r, request.DeviceProfile) {
		request.DeviceProfile = iosNativeOverHLS(request.DeviceProfile)
	}
	request.filePlayer = playsFiles(callerFrom(r.Context()), request)
	user, ok := h.viewer(w, r, b, notFoundProblem)
	if !ok {
		return
	}
	if reached, err := h.playbackLimitReached(r.Context(), callerFrom(r.Context())); err != nil {
		h.internalError(w, r, err)
		return
	} else if reached {
		// The title is named to the notifications, as far as it is found.
		var item library.Item
		if h.PlayFailed != nil || h.History != nil {
			item, _ = h.played(r.Context(), user, opened)
		}
		request.trace = h.newPlayTrace(r, user, item, arrived)
		defer request.trace.finish(r.Context())
		h.refusePlay(w, r, user, item, request.trace, "RateLimitExceeded", plays.FailedLimit)
		return
	}
	// Whether the device's profile was known before this request: item
	// details then listed the versions for it (see appOrder).
	_, _, profileKnown := h.knownPlay(r.Context(), user)
	h.startingPlays.Add(1)
	defer h.startingPlays.Add(-1)
	h.rememberPlay(r, request)
	limitBitrate(&request, user)
	h.limitHeight(&request, user)
	request.convertSound = user.ConvertSound
	request.viewer = user
	request.progressive = h.downloadsConverted(user)
	r = r.WithContext(h.Library.WithRecords(r.Context(), opened))
	item, err := h.played(r.Context(), user, opened)
	// Jellyfin cannot process the request for an item without media
	// sources, such as a folder (see errNoSources).
	if errors.Is(err, errNoSources) {
		processingError(w, http.StatusBadRequest)
		return
	}
	if err != nil {
		h.browseError(w, r, err)
		return
	}
	request.trace = h.newPlayTrace(r, user, item, arrived)
	defer request.trace.finish(r.Context())
	// A movie waiting for its digital release does not play: Jellyfin's
	// NotAllowed, which jellyfin-web tells as playback not allowed, while
	// its page tells when it is out.
	if item.Kind == library.KindMovie {
		day, held, err := h.Library.Upcoming(r.Context(), user, item.ID)
		if err != nil {
			h.browseError(w, r, err)
			return
		}
		if held {
			out := "not known yet"
			if !day.IsZero() {
				out = day.Format(time.DateOnly)
			}
			h.Logger.Info("A movie waiting for its digital release was not played", "item", item.ID, "out", out)
			request.trace.Failure = "unreleased"
			writeJSON(w, http.StatusOK, noCompatibleStream{MediaSources: []MediaSourceInfo{}, ErrorCode: "NotAllowed"})
			return
		}
	}
	// A channel, and a video whose stream has no end, play live.
	if item.Kind == library.KindChannel || h.liveVideo(r.Context(), user, item) {
		h.livePlaybackInfo(w, r, user, item, opened, request)
		return
	}
	if audioItem(item.Kind) {
		h.audioPlaybackInfo(w, r, user, item, request)
		return
	}
	if item.Kind == library.KindMovie || item.Kind == library.KindEpisode {
		limitDevice(r.Context(), user, &request)
	}
	// The web client tells how the torrents this play tries start, until it
	// answers, then how the one it chose goes on (see startprogress.go).
	starting, start := h.withPlayStart(r.Context())
	r = r.WithContext(starting)
	var picked *library.Version
	defer func() { start.answer(picked) }()
	// A stale list is played as it is, while its addon is asked again: the
	// new answers are waited for only when none of its versions plays.
	sourcesAt := time.Now()
	p, complete, err := h.playableToPlay(r.Context(), user, item, opened, request.MediaSourceId)
	request.trace.Sources = time.Since(sourcesAt)
	if err != nil {
		h.browseError(w, r, err)
		return
	}
	// A torrent's first analysis waits for its pieces, longer than apps
	// wait for a first byte: while one may be waited for, the answer is
	// kept going with spaces before its JSON (see patientWriter), and
	// every answer is then a 200. An app whose request has a time limit
	// in all, which spaces do not extend, is answered before it (see
	// limitedWait): the play waits on r, which ends there, until decided.
	var patient *patientWriter
	asked, limited := r, timeLimited(r)
	patientFor := func(versions []library.Version) {
		if patient == nil && h.mayWaitForTorrent(versions) {
			patient = newPatientWriter(w, playbackInfoPatience)
			w = patient
			if limited {
				r = r.WithContext(h.limitedWait(r.Context(), arrived))
			}
		}
	}
	defer func() {
		if patient != nil {
			patient.stop()
		}
	}()
	patientFor(p.versions)
	settings := h.Accounts.Settings()
	// The title's own identifier names no version in particular: Jellyfin
	// names a single version after its item, and the apps that play from a
	// title's page send it for whichever version comes first. A play of it
	// chooses among the versions as one naming none does. Only a version's
	// own identifier, or that of the version the item was opened as, asks
	// for that version alone.
	requested, _ := parseGUID(request.MediaSourceId)
	explicit := request.MediaSourceId != "" && requested != item.ID
	// An identifier naming no version of the title names none: an app may
	// name another title's version, or an identifier Polyfin no longer
	// lists. The play then chooses as one naming no version, the tracks the
	// app asked for, chosen in that other version, left aside (see
	// candidates.named), and the answer lists the title's versions alone.
	// A stream request naming another title's version stays refused (see
	// namedVersion).
	forget := func(complete bool) {
		if explicit && h.namesNoVersion(r.Context(), item, opened, requested, p.versions, complete) {
			h.Logger.Info("A play named no version of its title: it plays as one naming none", "item", item.ID)
			request.MediaSourceId, explicit = "", false
		}
	}
	forget(complete)
	// A device playing the title already, as an app switching tracks asks
	// again with the title's own identifier, starts from the version it
	// plays: the first version may be another by now, a failure, a late
	// addon answer or a pin having moved it, whose track of the index the
	// app names is not the one meant (see versionPlaying).
	current, playsTitle := h.versionPlaying(r.Context(), item)
	var switching, prefer bool
	plan := func(versions []library.Version) candidates {
		at := openedIndex(opened, versions)
		if explicit {
			for i, version := range versions {
				if version.ID == requested || sourceID(opened, version, i == at) == requested {
					return candidates{order: []int{i}, analyzed: 1, named: i, picked: true}
				}
			}
			return candidates{named: -1}
		}
		// The version the item was opened as first, or the one the device
		// plays, then the others in order. Its tracks are those the app
		// asked for, if it named it: the version played's only, which the
		// app chose them in, and none when that one is not offered now.
		c := candidates{order: make([]int, 0, len(versions)), analyzed: settings.VersionAttempts, named: -1}
		first, named := at, request.MediaSourceId != ""
		if switching {
			if i := slices.IndexFunc(versions, func(v library.Version) bool { return v.ID == current }); i >= 0 {
				first = i
			} else {
				named = false
			}
		}
		if len(versions) > 0 {
			c.order = append(c.order, first)
			if named {
				c.named = first
			}
		}
		for i := range versions {
			if i != first {
				c.order = append(c.order, i)
			}
		}
		return c
	}
	// With PreferDirectPlay, and no version asked for, the version chosen
	// is the first that plays without conversion, as it is or repackaged
	// with its tracks copied, among those analyzed now; else the first that
	// plays at all. Jellyfin 12.2 keeps the version opened first however
	// it plays: the setting departs from it, and is off by default. The
	// title's own identifier asks for no version, but for a device whose
	// profile was known: its version menu was ordered for it, the versions
	// it plays without conversion first (see appOrder), so the identifier,
	// which it sends for the version the menu shows first, picked or not,
	// names a version Play keeps even when it needs a conversion; so does
	// a device playing the title already.
	modes := func() {
		switching = request.MediaSourceId != "" && !explicit && playsTitle
		menuPick := request.MediaSourceId != "" && !explicit && profileKnown
		prefer = settings.PreferDirectPlay && !explicit && !menuPick && !switching
	}
	modes()
	c := plan(p.versions)
	// A picked file may lead a partial menu only until another addon
	// answers. Name it as if opened by its own ID. Otherwise the stream
	// request would wait for all the answers and could play another file.
	source := opened
	if c.picked && !complete {
		source = requested
	}
	choice := h.choose(r, user, p, source, request, c, prefer)
	// The version chosen keeps the connection it holds of its source, if
	// any, until the answer is sent, and then for its play (see choose).
	defer func() { choice.release() }()
	unstarted, full := choice.unstarted || p.unstarted, choice.limited
	// A play that stopped waiting for a torrent does not wait for it again.
	if choice.decided == nil && !complete && !choice.late && r.Context().Err() == nil {
		sourcesAt = time.Now()
		versions, err := h.Library.Versions(r.Context(), user, item.ID)
		request.trace.Sources += time.Since(sourcesAt)
		if err != nil && !appLimitReached(r) {
			if patient != nil {
				h.refusePlay(w, r, user, item, request.trace, "NoCompatibleStream", plays.FailedNoStream)
				return
			}
			h.browseError(w, r, err)
			return
		}
		unstarted = unstarted || h.unstartedTorrent(versions)
		h.offer(r.Context(), user, &p, versions)
		patientFor(p.versions)
		forget(true)
		modes()
		c = plan(p.versions)
		choice = h.choose(r, user, p, opened, request, c, prefer)
		unstarted, full = unstarted || choice.unstarted, full || choice.limited
	}
	// The app's time limit nears: it is answered before it gives up, while
	// the torrents go on starting and their analyses on being read, which
	// its next try finds done (see limitedWait).
	if choice.decided == nil && appLimitReached(r) {
		request.trace.Failure = "timeout"
		h.Logger.Info("A torrent version is still starting as the app's time limit nears: the app is told to try again", "item", item.ID)
		writeJSON(w, http.StatusOK, noCompatibleStream{MediaSources: []MediaSourceInfo{}, ErrorCode: "RateLimitExceeded"})
		return
	}
	r = asked
	if choice.decided == nil {
		if unstarted {
			// A torrent that could not start, for its route or its swarm,
			// may play later: Jellyfin's closest answer, which jellyfin-web
			// tells as media that cannot be played at this time, rather than
			// as media no app plays.
			h.Logger.Info("No version plays now: a torrent version could not start, see System › Health", "item", item.ID)
			h.refusePlay(w, r, user, item, request.trace, "RateLimitExceeded", plays.FailedNoStream)
			return
		}
		if full {
			// A version of a source whose connections were all in use was
			// passed over, and none other plays.
			h.Logger.Info("No version plays now: a version's provider has all its connections in use", "item", item.ID)
			h.refusePlay(w, r, user, item, request.trace, "NoCompatibleStream", plays.FailedLimit)
			return
		}
		h.refusePlay(w, r, user, item, request.trace, "NoCompatibleStream", plays.FailedNoStream)
		return
	}
	chosen, unreadable, versions, at := choice.decided, choice.unreadable, p.versions, openedIndex(opened, p.versions)
	picked = &chosen.version
	h.choseVersion(callerFrom(r.Context()).Device.ID, h.titleOf(item.ID), chosen.version.ID)
	// The Jellyfin app for Android's integrated player plays a version
	// as it is only when it is described as a file (see asFile); before
	// 2.6.3, it fetches that file with its play session alone, which then
	// asks Polyfin to relay it.
	asFile, tokenless := integratedPlayer(r, request)
	grant := playback.Grant{Version: chosen.version.ID, User: user.ID, Device: callerFrom(r.Context()).Device.ID, Key: apiKeyOf(r),
		Relay: keyedRelay(r, tokenless || mustRelay(r, chosen.version))}
	// A play over HLS from the start goes on from what was started for it
	// as the title opened, in that play session (see startEarly); else its
	// FFmpeg starts as the app reads the answer (see startWithPlay).
	fromStart := chosen.decision.HLS && !chosen.decision.Progressive && request.StartTimeTicks.value == 0
	session, early := h.playSession(item.ID, grant, fromStart)
	var selection *library.Version
	if explicit && requested == grant.Version {
		selection = &chosen.version
	}
	h.awaitVersion(r.Context(), item, grant, session, selection)
	h.trackChoices.offered(grant, item.ID, chosen.id, session, chosen.decision.SubtitleOmitted)
	h.titles.offered(grant.Device, session)
	request.trace.Source = chosen.version.Addon
	request.trace.sources.Version = chosen.version.ID
	if request.trace.learn {
		request.trace.sources.Chosen = sourceKey(chosen.version)
	}
	chosenSource := h.decidedSource(r, p, *chosen, request, session)
	// Every version listed is named for the profile sent: the one chosen
	// from its decision, the others from what is known of them.
	namer := h.playbackNamer(item, request, user)
	if namer != nil {
		chosenSource.Name = p.name(chosen.version) + " " + playback.PlayNote(chosen.decision, true, namer.language)
	}
	if chosen.decision.HLS {
		// The bytes of the segment the play begins with are read while the
		// app reads the answer.
		h.Playback.Warm(chosen.version, time.Duration(request.StartTimeTicks.value)*100)
	}
	if fromStart && !early && chosenSource.TranscodingUrl != "" {
		h.startWithPlay(r, user, item, chosen.version, chosenSource.TranscodingUrl, session)
	}
	if asFile {
		h.asFile(r.Context(), &chosenSource, chosen.version)
	}
	// An app that named a version, the title's own identifier included,
	// gets the version chosen alone, as from Jellyfin.
	if request.MediaSourceId != "" {
		request.trace.ready(session, chosen.decision)
		writePlaybackInfo(w, []MediaSourceInfo{chosenSource}, session)
		return
	}
	// An app that asks for no version gets the versions, as from Jellyfin:
	// some, such as Strand, list them for the user to pick. They keep the
	// order item details give them, which neither a pick nor a play
	// changes. The candidates passed over before the one chosen, tried in
	// vain, skipped or still being read, are left out, as are those found
	// unreadable just now: for a title opened by its own identifier, the
	// first source is then the one chosen, which apps play unless the user
	// picks another.
	// The one chosen is described as decided; the others as item details
	// describe them, and decided when an app asks for one. Jellyfin 12.2
	// lists every version and puts the source of a version opened as an
	// item first; Polyfin never moves one.
	passed := map[int]bool{}
	for _, i := range c.order {
		if i == chosen.index {
			break
		}
		passed[i] = true
	}
	// The choice can take long enough for more analyses to arrive. Read
	// the remaining descriptions together now, only for a full reply.
	others := make([]accounts.ID, 0, len(versions)-1)
	for j, other := range versions {
		if j != chosen.index && !passed[j] && !unreadable[j] {
			others = append(others, other.ID)
		}
	}
	if len(others) > 0 {
		r = r.WithContext(h.Playback.AnalyzedAhead(r.Context(), others))
	}
	sources := make([]MediaSourceInfo, 0, len(others)+1)
	for j, other := range versions {
		switch {
		case j == chosen.index:
			sources = append(sources, chosenSource)
		case !passed[j] && !unreadable[j]:
			id := sourceID(opened, other, j == at)
			described := h.describedSource(r, p, other, id, namer)
			// A version known to be above the user's limit, or taller than
			// their quality group, is not offered as it is.
			if described.Bitrate != nil && overUserLimit(request.userLimit, *described.Bitrate) ||
				user.QualityGroup > 0 && !user.FitsGroup(h.versionHeight(r.Context(), other)) {
				described.SupportsDirectPlay, described.SupportsDirectStream = false, false
			}
			// An app may play a version it picks from this list as it is,
			// as Findroid does, fetching its subtitle files at the
			// DeliveryUrl given here.
			if described.SupportsDirectPlay {
				h.deliverSubtitles(r, p.item.ID, id, other.ID, described.MediaStreams, playedAsIs(request.DeviceProfile, described.MediaStreams, described.Container))
			}
			if asFile {
				h.asFile(r.Context(), &described, other)
			}
			sources = append(sources, described)
		}
	}
	request.trace.ready(session, chosen.decision)
	if listRequested && opened == item.ID {
		h.recordTVPlayback(r.Context(), user, item, sources, arrived)
	}
	writePlaybackInfo(w, sources, session)
}

func writePlaybackInfo(w http.ResponseWriter, sources []MediaSourceInfo, session string) {
	fitBitrates(sources)
	writeJSON(w, http.StatusOK, playbackInfoResponse{MediaSources: sources, PlaySessionId: session})
}

type playbackInfoResponse struct {
	MediaSources  []MediaSourceInfo
	PlaySessionId string
}

type noCompatibleStream struct {
	MediaSources []MediaSourceInfo
	ErrorCode    string
}

// mayWaitForTorrent reports whether a play of versions may wait for a
// torrent: one is among them that did not fail to start lately.
func (h *Handler) mayWaitForTorrent(versions []library.Version) bool {
	return slices.ContainsFunc(versions, func(v library.Version) bool { return v.Torrent != nil && !h.didNotStart(v) })
}

// appWaitLimit is how long PlaybackInfo waits for a torrent for an app
// whose request has a time limit in all (see timeLimited), from the
// request's arrival: the Jellyfin SDK for Kotlin gives a request 30
// seconds, the connection and the answer's reading included, which leaves
// the answer 5 seconds.
const appWaitLimit = 25 * time.Second

// errAppTimeLimit ends a play's wait for its versions as the app's time
// limit nears (see limitedWait).
var errAppTimeLimit = errors.New("the app's time limit for the request nears")

// timeLimited reports whether the app asking gives its request a time
// limit in all, which the spaces PlaybackInfo sends while it waits do not
// extend: one on the Jellyfin SDK for Kotlin, which Jellyfin for Android
// TV, the Jellyfin app for Android's integrated player and other Android
// apps use. Its requests end after 30 seconds by default (requestTimeout
// in HttpClientOptions.kt, OkHttp's callTimeout in OkHttpFactory.kt, line
// 51, at v1.9.4), and name it in their User-Agent (OkHttpClient.kt, line
// 120). Earlier versions of the SDK, which named it nowhere, are not told
// apart.
func timeLimited(r *http.Request) bool {
	return strings.Contains(r.UserAgent(), "jellyfin-sdk-kotlin")
}

// limitedWait is ctx, ended with errAppTimeLimit once appWaitLimit passed
// since the request arrived: the play stops waiting for its versions,
// which go on being read for the next play (see choose), and the app is
// told to try again (RateLimitExceeded) rather than giving up on an
// answer it would have had a few seconds later. Its next try finds the
// analyses done, or waits for those still being read.
func (h *Handler) limitedWait(ctx context.Context, arrived time.Time) context.Context {
	limited, cancel := context.WithCancelCause(ctx)
	end := h.appLimitEnd(appWaitLimit - time.Since(arrived))
	go func() {
		select {
		case <-end:
			cancel(errAppTimeLimit)
		case <-limited.Done():
		}
	}()
	return limited
}

// appLimitReached reports whether r's wait ended as the app's time limit
// neared (see limitedWait).
func appLimitReached(r *http.Request) bool {
	return errors.Is(context.Cause(r.Context()), errAppTimeLimit)
}

// readPlaybackInfoBody reads a posted PlaybackInfoDto over the query's
// values, as Jellyfin reads it (see bodyOptions), and returns the body.
// An empty body is allowed; a body without a JSON content type is not. A
// body it cannot read is logged, without its content, as the app shows
// no reason.
func (h *Handler) readPlaybackInfoBody(w http.ResponseWriter, r *http.Request, b bindErrors, request *playbackInfoRequest) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		processingError(w, http.StatusRequestEntityTooLarge)
		return nil, false
	}
	if len(bytes.TrimSpace(body)) == 0 {
		if r.Header.Get("Content-Type") == "" {
			unsupportedMediaTypeProblem(w)
			return nil, false
		}
		return nil, true
	}
	if !jsonContent(r.Header.Get("Content-Type")) {
		unsupportedMediaTypeProblem(w)
		return nil, false
	}
	var posted playbackInfoRequest
	if err := unmarshalBody(body, &posted); err != nil {
		c := callerFrom(r.Context())
		// The reason can quote a value of the body, whatever its length,
		// and the app and the device are named in the app's words: each
		// is cut.
		h.Logger.Warn("A PlaybackInfo request could not be read", "app", truncate(c.Device.Client), "device", truncate(c.Device.DeviceName), "error", truncate(err.Error()))
		b.add("$", "The JSON value could not be converted.")
		validationProblem(w, b)
		return nil, false
	}
	if posted.MaxStreamingBitrate.set {
		request.MaxStreamingBitrate = posted.MaxStreamingBitrate
	}
	if posted.AudioStreamIndex.set {
		request.AudioStreamIndex = posted.AudioStreamIndex
	}
	if posted.SubtitleStreamIndex.set {
		request.SubtitleStreamIndex = posted.SubtitleStreamIndex
	}
	if posted.MediaSourceId != "" {
		request.MediaSourceId = posted.MediaSourceId
	}
	if posted.StartTimeTicks.set {
		request.StartTimeTicks = posted.StartTimeTicks
	}
	if posted.DeviceProfile != nil {
		request.DeviceProfile = posted.DeviceProfile
	}
	if posted.EnableDirectPlay != nil {
		request.EnableDirectPlay = posted.EnableDirectPlay
	}
	if posted.EnableDirectStream != nil {
		request.EnableDirectStream = posted.EnableDirectStream
	}
	if posted.AllowAudioStreamCopy != nil {
		request.AllowAudioStreamCopy = posted.AllowAudioStreamCopy
	}
	if posted.AllowVideoStreamCopy != nil {
		request.AllowVideoStreamCopy = posted.AllowVideoStreamCopy
	}
	return body, true
}

// decided is a version with the decision for the app's device profile:
// index is its place among the title's versions, id the media source it
// is, and source its description so far.
type decided struct {
	analysisTime time.Duration
	index        int
	version      library.Version
	id           accounts.ID
	analysis     media.Analysis
	source       MediaSourceInfo
	decision     playback.Decision
	// unstarted tells, of a version decide refused, a torrent whose index
	// could not be read in time for the play (see
	// playback.TorrentUnstarted).
	unstarted bool
	// lowerable and lowerOverHLS tell, of a version played as it is,
	// whether a lower quality would play it converted, and over HLS (see
	// lowerable).
	lowerable, lowerOverHLS bool
}

// decide decides how the version at index plays on the app, for its device
// profile. Only the conversions allowed are planned: it reports false when
// the version would need another to play on the app. named tells whether
// the app asked for this version, whose tracks it may have chosen. A
// version that is not one file, a DVD, plays only over HLS: never as it
// is, nor on an app that sends no device profile.
func (h *Handler) decide(r *http.Request, p playable, index int, version library.Version, id accounts.ID, analysis media.Analysis,
	request playbackInfoRequest, allowed accounts.Conversions, named bool) (decided, bool) {
	if h.Playback.ReadsInput(version) && request.DeviceProfile == nil {
		return decided{}, false
	}
	source := h.baseSource(r, p, version, id, analysis, true, true)
	decision, options, described := h.trackDecision(p, version, source.MediaStreams, analysis, request, allowed, named)
	// An app requiring the H.264 reference count may otherwise convert
	// a file it could play as is. Do this only for an actual play.
	if decision.NeedsReferenceCount {
		if learned, ok := h.Playback.LearnReferences(r.Context(), version, analysis); ok {
			analysis = learned
			source = h.baseSource(r, p, version, id, analysis, true, true)
			decision, options, described = h.trackDecision(p, version, source.MediaStreams, analysis, request, allowed, named)
		}
	}
	// Over HLS, a version is cut into segments: on its keyframes, or,
	// for a file without an index such as MPEG-TS, every few seconds,
	// which only converted video allows (see hls.NewGridPlan). Such a
	// version is not offered to a user who may not have it converted,
	// rather than offered and failing; nor is a version whose index
	// cannot be read, which nothing could stream.
	if request.DeviceProfile != nil && decision.HLS {
		plan, err := h.Playback.Plan(r.Context(), version)
		// The sound converted alone needs the index too: a version that
		// plays for others without it plays as for them.
		if err != nil && request.convertSound && r.Context().Err() == nil {
			request.convertSound = false
			if usual, usualOptions, _ := h.trackDecision(p, version, source.MediaStreams, analysis, request, allowed, named); !usual.HLS {
				decision, options, err = usual, usualOptions, nil
			}
		}
		if err != nil {
			if r.Context().Err() == nil {
				h.Logger.Info("A version cannot be streamed over HLS", "addon", version.AddonLog, "error", err)
			}
			return decided{unstarted: version.Torrent != nil && playback.TorrentUnstarted(err)}, false
		}
		if decision.HLS && plan.Grid() && decision.Video == nil {
			var ok bool
			if decision, ok = gridDecision(request, described, options); !ok {
				return decided{}, false
			}
		}
	}
	// HDR left to the processor for want of its mastering display, on an
	// Intel GPU, has it learned once, and the version is decided again.
	if learned, ok := h.Playback.LearnMasteringDisplay(r.Context(), version, analysis, decision.Video); ok {
		return h.decide(r, p, index, version, id, learned, request, allowed, named)
	}
	if unplayable(request, analysis, decision, allowed) {
		return decided{}, false
	}
	d := decided{index: index, version: version, id: id, analysis: analysis, source: source, decision: decision}
	if decision.DirectPlay {
		d.lowerable, d.lowerOverHLS = lowerable(request.DeviceProfile, described, options, allowed)
	}
	return d, true
}

// gridDecision decides again, with its video converted, a version played
// over HLS whose plan is cut on a fixed grid (see hls.NewGridPlan): false
// when the app then plays it neither over HLS nor converted.
func gridDecision(request playbackInfoRequest, described playback.MediaSource, options playback.Options) (playback.Decision, bool) {
	options.ConvertVideo = true
	decision := playback.Decide(request.DeviceProfile, described, options)
	return decision, decision.HLS && decision.Video != nil
}

// trackDecision decides how a version plays on the app, for its device
// profile, from its tracks, streams as described, alone: with the tracks
// the app asked for when named, else those the user's preferences choose.
// It reads nothing, leaving to decide whether the version can be cut into
// HLS segments. options are those the decision was made with, and
// described the version as it saw it. For a user who has their sound
// converted, the version is decided as for others, then with its audio
// converted and evened, which plays when soundConverted lets it.
func (h *Handler) trackDecision(p playable, version library.Version, streams []playback.MediaStream, analysis media.Analysis,
	request playbackInfoRequest, allowed accounts.Conversions, named bool) (playback.Decision, playback.Options, playback.MediaSource) {
	decision, options, described := h.decideTracks(p, version, streams, analysis, request, allowed, named, false)
	if !request.convertSound || request.DeviceProfile == nil {
		return decision, options, described
	}
	converted, convertedOptions, _ := h.decideTracks(p, version, streams, analysis, request, allowed, named, true)
	if soundConverted(converted, decision, h.Playback.GridPlanned(version, analysis), allowed) {
		return converted, convertedOptions, described
	}
	return decision, options, described
}

// soundConverted reports whether converted, a version's decision with its
// audio converted and evened for a user who asked for it (see
// accounts.User.ConvertSound), plays in place of usual, the decision
// others get: it converts the audio, which the user may have converted,
// and keeps the subtitle usual shows; and it converts the video only where
// usual does, so that the sound never costs a video conversion, as a
// subtitle burned in would, or a file cut on a fixed grid over HLS, which
// grid tells (see playback.Service.GridPlanned).
func soundConverted(converted, usual playback.Decision, grid bool, allowed accounts.Conversions) bool {
	videoConverted := func(d playback.Decision) bool { return d.Video != nil || d.HLS && grid }
	return converted.Streamed() && converted.Audio != nil && permitted(allowed, converted) &&
		(!videoConverted(converted) || videoConverted(usual)) && converted.SubtitleStreamIndex == usual.SubtitleStreamIndex
}

// decideTracks is trackDecision, its audio converted and evened, never
// played as it is, when sound is set: converted with the app's channels,
// through the normalization of converted audio whatever the settings say
// (see playback.Tuning.Normalize).
func (h *Handler) decideTracks(p playable, version library.Version, streams []playback.MediaStream, analysis media.Analysis,
	request playbackInfoRequest, allowed accounts.Conversions, named, sound bool) (playback.Decision, playback.Options, playback.MediaSource) {
	notFile := h.Playback.ReadsInput(version)
	options := playback.Options{
		MaxStreamingBitrate: request.MaxStreamingBitrate.value,
		UserBitrate:         request.userLimit,
		EnableDirectPlay:    (request.EnableDirectPlay == nil || *request.EnableDirectPlay) && !notFile,
		DirectPlayOff:       request.directPlayOff && !notFile,
		EnableDirectStream:  (request.EnableDirectStream == nil || *request.EnableDirectStream) && !notFile,
		ConvertAudio:        request.AllowAudioStreamCopy != nil && !*request.AllowAudioStreamCopy,
		ConvertVideo:        request.AllowVideoStreamCopy != nil && !*request.AllowVideoStreamCopy,
		MaxHeight:           request.group,
		ConversionHeight:    request.conversionHeight,
		Progressive:         request.progressive,
		Can:                 h.Playback.Capabilities(),
	}
	if sound {
		convertSound(&options)
	}
	// Like Jellyfin, chosen tracks only count with the version they belong
	// to. The user's preferences choose the others. A decision plays the
	// audio track flagged default, else the first, by itself: another
	// preferred one is passed as if asked, so that the decision checks it,
	// and so is the track that plays when none is flagged (see
	// flaggedAudio).
	audio := p.tracks.audio(streams)
	if named && request.AudioStreamIndex.set {
		audio = new(int(request.AudioStreamIndex.value))
		options.AudioStreamIndex = audio
	} else if audio != nil && (*audio != *defaultAudio(streams) || !flaggedAudio(streams)) {
		options.AudioStreamIndex = audio
	}
	if named && request.SubtitleStreamIndex.set {
		options.SubtitleStreamIndex = new(int(request.SubtitleStreamIndex.value))
	} else {
		options.SubtitleStreamIndex = p.tracks.subtitle(streams, audio)
	}
	container := playback.Container(analysis)
	described := playback.MediaSource{Container: container, Bitrate: analysis.Bitrate, Streams: streams}
	if request.DeviceProfile == nil {
		decision := playback.Decision{DirectPlay: true, Container: container, AudioStreamIndex: -1, SubtitleStreamIndex: -1,
			Subtitles: playedAsIs(nil, streams, container)}
		if audio != nil {
			decision.AudioStreamIndex = *audio
		}
		if options.SubtitleStreamIndex != nil {
			decision.SubtitleStreamIndex = *options.SubtitleStreamIndex
		}
		return decision, options, described
	}
	// An app that plays files as they are, whatever the answer, is told so
	// (see playsFiles): the version plays as it is, its subtitle tracks
	// embedded, and none is read into a file for it. A subtitle file it
	// cannot take, as a picture file beside a local file, is left out
	// rather than refusing it, as below for other apps. Above the user's
	// bitrate limit or quality group, for a disc read from its input, for
	// a user who has their sound converted, or with direct play turned off
	// by the app, it is decided as for other apps.
	if request.filePlayer && !request.convertSound {
		profile := filePlayed(request.DeviceProfile, streams)
		decision := playback.Decide(profile, described, options)
		if selected := options.SubtitleStreamIndex; !decision.DirectPlay && selected != nil && *selected >= 0 {
			without := options
			without.SubtitleStreamIndex = new(-1)
			if retry := playback.Decide(profile, described, without); retry.DirectPlay {
				decision, options = retry, without
				decision.SubtitleOmitted = true
			}
		}
		if decision.DirectPlay {
			return decision, options, described
		}
	}
	decision := playback.Decide(request.DeviceProfile, described, options)
	// With no track asked, a picture subtitle the app would need burned in
	// gives way to its text copy, when one was read; otherwise the copy
	// counts as its original (see trackPreferences.subtitle). Naming the
	// version's default track, which the item gives apps and jellyfin-web
	// always sends back, asks for none: another track named stays.
	asked := named && request.SubtitleStreamIndex.set
	if given := p.tracks.subtitle(streams, p.tracks.audio(streams)); asked && given != nil && *given == *options.SubtitleStreamIndex {
		asked = false
	}
	if selected := options.SubtitleStreamIndex; !asked && selected != nil && *selected >= 0 && decision.Subtitles[*selected].Method == "Encode" {
		if copied := textCopyOf(streams, *selected); copied >= 0 {
			options.SubtitleStreamIndex = new(copied)
			decision = playback.Decide(request.DeviceProfile, described, options)
		}
	}
	// Only force a video conversion when we can render the selected
	// track. Keep direct play and the user's preference otherwise.
	if selected := options.SubtitleStreamIndex; !decision.DirectPlay && selected != nil && *selected >= 0 {
		method := decision.Subtitles[*selected].Method
		if method == "Encode" && allowed.Video && burnable(streams, analysis, *selected, options.Can.ASS) {
			burn := options
			burn.ConvertVideo = true
			if burned := playback.Decide(request.DeviceProfile, described, burn); burned.Streamed() && burned.Video != nil && permitted(allowed, burned) {
				decision, method = burned, ""
			}
		}
		if method == "Encode" || (method == "Hls" && !decision.HLS) {
			without := options
			without.SubtitleStreamIndex = new(-1)
			if retry := playback.Decide(request.DeviceProfile, described, without); retry.DirectPlay || (retry.Streamed() && !decision.Streamed()) {
				decision = retry
				decision.SubtitleOmitted = true
			}
		}
	}
	// A stream as one file that needs a conversion the user may not have
	// now is not planned: the app gets the answer it would without
	// converted downloads, and saves the version as it is, if at all. It
	// runs an FFmpeg of its own, so the user's play of the version, which
	// convertible lets through, leaves no room for it at the limit.
	if decision.Progressive && (!permitted(allowed, decision) || decision.Video != nil && !h.Playback.MayConvertAlone()) {
		request.progressive = false
		return h.decideTracks(p, version, streams, analysis, request, allowed, named, sound)
	}
	return decision, options, described
}

// convertSound has options convert the audio and even it, never playing
// the source as it is: the refusal is Polyfin's, as a disc's, and the
// app's own direct-play check is not run (see playback.Options).
func convertSound(options *playback.Options) {
	options.EnableDirectPlay, options.DirectPlayOff, options.ConvertAudio = false, false, true
	options.Can.Tuning.Normalize = true
}

// unplayable reports whether a decision does not play a version on the app:
// it needs a conversion the user may not have, or would send it above the
// user's bitrate limit or taller than their quality group, unconverted.
// Above the limit, a version plays only converted down to it; else the
// next version is tried. PreferDirectPlay thus never takes such a version
// for one that plays without conversion.
func unplayable(request playbackInfoRequest, analysis media.Analysis, decision playback.Decision, allowed accounts.Conversions) bool {
	return decision.Streamed() && !permitted(allowed, decision) || beyondUserLimit(request, analysis.Bitrate, decision) || aboveGroup(request, analysis, decision)
}

// decidedSource describes the version an app is about to play, with the
// decision for its device profile; session is the play session a remux
// belongs to.
func (h *Handler) decidedSource(r *http.Request, p playable, d decided, request playbackInfoRequest, session string) MediaSourceInfo {
	version, id, analysis, source, decision := d.version, d.id, d.analysis, d.source, d.decision
	streams := source.MediaStreams
	// Streaming over HLS needs the keyframe index: a version without one
	// is not offered for it. A stream as one file needs none.
	streamed := decision.Streamed()
	if decision.HLS {
		if _, err := h.Playback.Plan(r.Context(), version); err != nil {
			h.Logger.Info("A version cannot be streamed over HLS", "addon", version.AddonLog, "error", err)
			streamed = false
		}
	}
	h.logPlay(r, p.item.ID, version, decision, streamed)
	h.queueTextCopies(r.Context(), p, decision, streams, version, analysis)
	if h.deliverable(r.Context(), decision, streams, version, analysis, streamed) {
		// The app is about to play the version: the tracks it would have
		// as files are read for its next plays.
		h.Playback.FillSubtitles(version, analysis)
	}
	h.prefetchSubtitle(r.Context(), decision, streams, version, analysis)
	h.prefetchTorrentSubtitle(r.Context(), p, decision, version)

	source.Container = decision.Container
	source.SupportsDirectPlay, source.SupportsDirectStream = decision.DirectPlay, decision.DirectPlay
	if streamed {
		source.SupportsTranscoding = true
		source.TranscodingUrl = h.playURL(r, p, d, request, session)
		source.TranscodingSubProtocol = "hls"
		if decision.Progressive {
			source.TranscodingSubProtocol = "http"
		}
		source.TranscodingContainer = decision.Transcoding.Container
		describeConverted(request, analysis, source.MediaStreams, decision.Video)
	}
	// Played as it is, it offers a lower quality, as Jellyfin does, when
	// one would play it converted: over HLS, once it is known to be cut
	// into segments, as the conversion needs, which the play does not
	// wait to read. It keeps no TranscodingUrl, which apps use only for a
	// source not played as it is.
	if decision.DirectPlay && d.lowerable {
		source.SupportsTranscoding = !d.lowerOverHLS || h.Playback.Segmented(r.Context(), version)
	}
	if decision.AudioStreamIndex >= 0 {
		source.DefaultAudioStreamIndex = new(decision.AudioStreamIndex)
	}
	if slices.ContainsFunc(streams, func(stream playback.MediaStream) bool { return stream.Type == "Subtitle" }) {
		source.DefaultSubtitleStreamIndex = new(decision.SubtitleStreamIndex)
	}
	h.deliverSubtitles(r, p.item.ID, id, version.ID, source.MediaStreams, decision.Subtitles)
	files := h.versionFiles(r.Context(), p.subtitles, version)
	h.markSubtitles(r.Context(), version.ID, files, source.MediaStreams, decision.SubtitleStreamIndex)
	h.rankSubtitles(r.Context(), p.item.Kind, version, files, p.tracks.subtitleLanguage)
	for i := range source.MediaAttachments {
		attachment := &source.MediaAttachments[i]
		attachment.DeliveryUrl = h.attachmentURL(r, p.item.ID, id, attachment.Index)
	}
	return source
}

// deliverSubtitles tells on streams, of version, which the media source id
// of item describes, how each subtitle deliveries names reaches the app:
// an External one at its DeliveryUrl. What the version lists after its
// tracks, a file of the title listed later or a text copy, names the
// version by its own identifier: its index is the version's alone, and the
// title's identifier may come to name another version.
func (h *Handler) deliverSubtitles(r *http.Request, item, id, version accounts.ID, streams []playback.MediaStream, deliveries map[int]playback.SubtitleDelivery) {
	for i := range streams {
		stream := &streams[i]
		delivery, ok := deliveries[stream.Index]
		if stream.Type != "Subtitle" || !ok {
			continue
		}
		stream.DeliveryMethod = delivery.Method
		if delivery.Method == "External" {
			source := id
			if stream.Later != nil || stream.CopyOf != nil {
				source = version
			}
			stream.DeliveryUrl = h.subtitleURL(r, item, source, stream.Index, delivery.Format)
			stream.IsExternalUrl = new(false)
		}
	}
}

// playedAsIs is how the subtitles of streams, a version's of container,
// reach an app that plays the version as it is, by index, as far as no
// read of the version is needed: the files the app's profile takes as
// files, and the tracks inside the version it takes embedded. A track it
// would take only as a file, read out of the version (see deliverable),
// or burned in, is left out. An app that sent no profile, which Polyfin
// answers as playing every version as it is, takes the files in their own
// format and the tracks inside embedded, as jellyfin-web reads a subtitle
// without a delivery; a VobSub pair, which is not one file, is left out.
func playedAsIs(profile *playback.DeviceProfile, streams []playback.MediaStream, container string) map[int]playback.SubtitleDelivery {
	deliveries := map[int]playback.SubtitleDelivery{}
	for i := range streams {
		stream := &streams[i]
		if stream.Type != "Subtitle" {
			continue
		}
		if profile != nil {
			delivery := playback.PlayedAsIs(profile, stream, container)
			if delivery.Method == "External" && stream.IsExternal || delivery.Method == "Embed" && !stream.IsExternal {
				deliveries[stream.Index] = delivery
			}
			continue
		}
		if !stream.IsExternal {
			deliveries[stream.Index] = playback.SubtitleDelivery{Method: "Embed", Format: stream.Codec}
		} else if format, ok := fileFormat(stream.Codec); ok {
			deliveries[stream.Index] = playback.SubtitleDelivery{Method: "External", Format: format}
		}
	}
	return deliveries
}

// fileFormat is the format a subtitle file of codec is served in as it
// is: a text file's, or a PGS file's (see subtitleCodecs and pictureCodecs).
func fileFormat(codec string) (string, bool) {
	for format, named := range subtitleCodecs {
		if strings.EqualFold(named, codec) {
			return format, true
		}
	}
	if strings.EqualFold(codec, pictureCodecs["sup"]) {
		return "sup", true
	}
	return "", false
}

// playURL is the TranscodingUrl of a play of d over HLS, or streamed as
// one file, in the play session session, under the app's bitrate limit,
// once its subtitle deliveries were adapted (see deliverable).
func (h *Handler) playURL(r *http.Request, p playable, d decided, request playbackInfoRequest, session string) string {
	limit := request.MaxStreamingBitrate.value
	if limit <= 0 && request.DeviceProfile.MaxStreamingBitrate != nil {
		limit = *request.DeviceProfile.MaxStreamingBitrate
	}
	return transcodingURL(r, p.item.ID, d.id, d.version, d.analysis, d.source.MediaStreams, d.decision, limit, session,
		h.fastStart(r, d.version, d.decision, request))
}

// fastStart is where a play over HLS that starts with fast segments
// starts, as the request asks (see playback.Service.FastStarts), nil for
// one that starts without. Fast segments are converted smaller than the
// segments after them, which need their own initialization segment in
// fragmented MP4: there, only jellyfin-web, whose players load each,
// gets them. Every app gets them in MPEG-TS segments, which carry what
// decodes them, as it plays a switch to another version.
func (h *Handler) fastStart(r *http.Request, version library.Version, decision playback.Decision, request playbackInfoRequest) *time.Duration {
	if !decision.HLS || decision.Transcoding == nil {
		return nil
	}
	if format, _ := hls.ParseFormat(decision.Transcoding.Container); format == hls.FMP4 && !webClient(callerFrom(r.Context()).Device.Client) {
		return nil
	}
	start := time.Duration(request.StartTimeTicks.value) * 100
	if !h.Playback.FastStarts(r.Context(), version, decision.Video, start) {
		return nil
	}
	return &start
}

// deliverable adapts a Jellyfin decision's subtitle deliveries to what
// Polyfin delivers: subtitles in the container reach the app embedded in
// what it plays as it is; subtitle files, the embedded text tracks that
// remuxes extracted whole or that the version's index lists block by block,
// and the PGS tracks it lists so, as external files; text subtitles as HLS
// renditions; and the pictures chosen, an image track or a picture file,
// burned into converted video. Any other is left out. It reports whether
// an embedded track wanted as a file was left out: the tracks of the
// version awaiting a fill may then be read into the source cache, for the
// plays after (see playback.Service.FillSubtitles).
func (h *Handler) deliverable(ctx context.Context, decision playback.Decision, streams []playback.MediaStream, version library.Version, analysis media.Analysis, streamed bool) (awaited bool) {
	files := subtitleFiles(streams)
	whole := h.Playback.SubtitlesExtracted(ctx, version.ID, analysis.Duration)
	// The index is read only when an embedded track would go out as a file.
	var located map[int]bool
	locate := func(stream int) bool {
		if located == nil {
			located = h.Playback.SubtitlesLocated(ctx, version, analysis)
			if located == nil {
				located = map[int]bool{}
			}
		}
		return located[stream]
	}
	for _, stream := range streams {
		delivery, ok := decision.Subtitles[stream.Index]
		if stream.Type != "Subtitle" || !ok {
			continue
		}
		extractable := !stream.IsExternal && playback.ExtractableSubtitle(analysis, stream.Index-files)
		pgs := !stream.IsExternal && playback.PGSSubtitle(analysis, stream.Index-files)
		switch {
		case delivery.Method == "Embed" && !stream.IsExternal && decision.DirectPlay:
		case delivery.Method == "External" && (stream.IsExternal || (extractable && (whole || locate(stream.Index-files))) ||
			(pgs && locate(stream.Index-files))):
		case delivery.Method == "Hls" && streamed && (stream.IsExternal || extractable):
		case delivery.Method == "Encode" && streamed && decision.Video != nil && stream.Index == decision.SubtitleStreamIndex &&
			burnable(streams, analysis, stream.Index, h.Playback.Capabilities().ASS):
		default:
			awaited = awaited || delivery.Method == "External" && (extractable || pgs)
			decision.Subtitles[stream.Index] = playback.SubtitleDelivery{Method: "Drop"}
		}
	}
	return awaited
}

// subtitleFiles counts the subtitle files that come first among a
// version's streams: its title's files listed later, after its tracks, are
// not, nor the text copies of its picture subtitles (see versionFiles).
func subtitleFiles(streams []playback.MediaStream) int {
	files := 0
	for _, stream := range streams {
		if stream.Type == "Subtitle" && stream.IsExternal && stream.CopyOf == nil && stream.Later == nil {
			files++
		}
	}
	return files
}

// queueTextCopies has a version's picture subtitles read into text when
// the app plays it and cannot draw them: when the decision would burn one
// in, or leave one out, rather than have the app draw it. The track chosen
// is read first. Nothing waits for them: the copies are listed from the
// next PlaybackInfo once read.
func (h *Handler) queueTextCopies(ctx context.Context, p playable, decision playback.Decision, streams []playback.MediaStream,
	version library.Version, analysis media.Analysis) {
	cannot := false
	for _, stream := range streams {
		if stream.Type == "Subtitle" && stream.CopyOf == nil && playback.PictureSubtitle(stream.Codec) {
			if delivery, ok := decision.Subtitles[stream.Index]; ok && delivery.Method == "Encode" {
				cannot = true
			}
		}
	}
	if !cannot {
		return
	}
	h.Playback.QueueTextCopies(ctx, version, analysis, h.listedFiles(ctx, p.subtitles, version).front, decision.SubtitleStreamIndex)
}

// prefetchSubtitle starts reading whole the embedded track the app shows
// by default when it goes out as a file, so that it is ready when the app
// asks for it a moment later.
func (h *Handler) prefetchSubtitle(ctx context.Context, decision playback.Decision, streams []playback.MediaStream, version library.Version, analysis media.Analysis) {
	files := subtitleFiles(streams)
	delivery, ok := decision.Subtitles[decision.SubtitleStreamIndex]
	// Only a track inside the version is read ahead: a file, or the text
	// copy of a picture subtitle, is not in it.
	shown := slices.IndexFunc(streams, func(s playback.MediaStream) bool {
		return s.Type == "Subtitle" && s.Index == decision.SubtitleStreamIndex
	})
	if !ok || delivery.Method != "External" || shown < 0 || streams[shown].IsExternal {
		return
	}
	// Remuxes extract text tracks whole, never PGS ones.
	if !playback.PGSSubtitle(analysis, decision.SubtitleStreamIndex-files) && h.Playback.SubtitlesExtracted(ctx, version.ID, analysis.Duration) {
		return
	}
	if stream := decision.SubtitleStreamIndex - files; h.Playback.SubtitlesLocated(ctx, version, analysis)[stream] {
		h.Playback.PrefetchSubtitle(version, analysis, stream)
	}
}

// prefetchTorrentSubtitle has the subtitle file inside the version's
// torrent in the user's preferred subtitle language fetched as the play
// starts, so that it is ready when the app shows it: the one the app shows
// by default when it is one of them, else the first of them that is not
// forced, else the first. Without a preferred language, only the one the
// app shows by default is. Each of the others costs a piece of the
// torrent, and is fetched when a user picks it (see
// playback.Service.TorrentSubtitle).
func (h *Handler) prefetchTorrentSubtitle(ctx context.Context, p playable, decision playback.Decision, version library.Version) {
	if version.Torrent == nil {
		return
	}
	files := h.listedFiles(ctx, p.subtitles, version).front
	if shown := decision.SubtitleStreamIndex; shown >= 0 && shown < len(files) && files[shown].Torrent != nil {
		h.Playback.PrefetchTorrentSubtitle(files[shown])
		return
	}
	if p.tracks.subtitleLanguage == "" {
		return
	}
	chosen := -1
	for i, file := range files {
		if file.Torrent != nil && localization.SameLanguage(file.Language, p.tracks.subtitleLanguage) &&
			(chosen < 0 || files[chosen].Forced && !file.Forced) {
			chosen = i
		}
	}
	if chosen >= 0 {
		h.Playback.PrefetchTorrentSubtitle(files[chosen])
	}
}

// burnable reports whether the selected subtitle can be drawn on the
// video. An OCR copy is text, never an embedded subtitle.
func burnable(streams []playback.MediaStream, analysis media.Analysis, index int, ass bool) bool {
	if ass && slices.ContainsFunc(streams, func(s playback.MediaStream) bool {
		return s.Index == index && s.Type == "Subtitle" && s.CopyOf == nil && styledCodec(s.Codec)
	}) {
		return true
	}
	files := subtitleFiles(streams)
	if index < files {
		i := slices.IndexFunc(streams, func(s playback.MediaStream) bool { return s.Type == "Subtitle" && s.Index == index })
		return i >= 0 && !streams[i].IsTextSubtitleStream
	}
	return playback.BurnableSubtitle(analysis, index-files)
}

// permitted reports whether the conversions a decision plans, of the video
// and of the audio, are among those allowed. Copying needs none.
func permitted(allowed accounts.Conversions, decision playback.Decision) bool {
	return (decision.Video == nil || allowed.Video) && (decision.Audio == nil || allowed.Audio)
}

// convertible takes the conversion of video out of the conversions allowed
// while the server converts the video of as many playbacks as the settings
// allow: PlaybackInfo then plans none for version, as when it is not
// allowed. The user's own playback of version, which apps start again to
// switch tracks, counts already.
func (h *Handler) convertible(allowed accounts.Conversions, user accounts.User, version library.Version) accounts.Conversions {
	if allowed.Video && !h.Playback.MayConvert(user.ID, version.ID) {
		allowed.Video = false
	}
	return allowed
}

// streamAccess finds who a media request plays for. Players send no
// credentials with media URLs: a signed grant in Path URLs, a signed play
// session, or the caller's token stands for the user. A grant stands as
// granted tells; one that stands no more leaves the token to decide, as a
// play session Polyfin did not sign does. A user outside their allowed
// hours, or outside the local network without remote access, gets
// nothing: Jellyfin serves direct streams without checking who asks, but
// Polyfin knows, and keeps to the hours and the network. The token may
// come as ApiKey or api_key in the address, as on every media route (see
// tokensInQuery). The grant returned for a token names the token's device
// and nothing else: what the request signs in turn is given to that
// device (see filesGrant). An API key, as the token, plays as other
// requests made with it are served (see keyedUser): the grant returned
// names the key, so that what the request signs in turn stands while the
// key does, and it is relayed. A player sent on to a source with an
// address that carries a key could pass it on, as Go's HTTP client does
// in the Referer of the redirected request, to a host that is no concern
// of the key's, which opens the whole API.
func (h *Handler) streamAccess(r *http.Request) (accounts.User, playback.Grant, bool) {
	for _, name := range []string{grantParameter, "playSessionId"} {
		token := query(r, name)
		if token == "" {
			continue
		}
		if user, grant, ok := h.granted(r, token); ok {
			return user, grant, true
		}
	}
	token := readCredentials(r, h.Accounts.Settings().LegacyAuthorization).Token
	if token == "" {
		return accounts.User{}, playback.Grant{}, false
	}
	device, user, err := h.Accounts.DeviceByToken(r.Context(), token, forwarded.Client(r))
	switch {
	case err == nil && !h.outsideHours(user) && !remoteRefused(r, user):
		h.Accounts.TellBackOnline(user, device)
		return user, playback.Grant{Device: device.ID}, true
	case errors.Is(err, accounts.ErrNotFound):
		if user, key, ok := h.keyedUser(r, token); ok {
			return user, playback.Grant{Key: key, Relay: true}, true
		}
	}
	return accounts.User{}, playback.Grant{}, false
}

// watchAccess checks again, every iptvRecheck while ctx lasts, what let
// a stream play for user under grant (see streamAccess), and ends the
// stream by cancel once it no longer stands, as the streams of app links
// end (see watchIPTVLink): the device its grant or token names signed
// out, as when its user is disabled or a password change signs them out
// everywhere; the API key it names revoked; its user disabled, deleted or
// past their end date. The user's allowed hours and network are checked
// as the stream starts only. A check that fails otherwise lets it play
// on.
func (h *Handler) watchAccess(ctx context.Context, cancel context.CancelFunc, user accounts.ID, grant playback.Grant) {
	ticker := time.NewTicker(h.iptvRecheck)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if h.accessEnded(ctx, user, grant) {
			cancel()
			return
		}
	}
}

// endWithAccess ends what w sends for r once the access user plays under
// grant no longer stands (see watchAccess): it returns r with a context
// cancelled then, and its cancel, which the caller defers. w, when
// metered, writes nothing more past it.
func (h *Handler) endWithAccess(w http.ResponseWriter, r *http.Request, user accounts.ID, grant playback.Grant) (*http.Request, context.CancelFunc) {
	ctx, cancel := context.WithCancel(r.Context())
	go h.watchAccess(ctx, cancel, user, grant)
	if counted, metered := w.(*meteredWriter); metered {
		counted.ended = ctx
	}
	return r.WithContext(ctx), cancel
}

// endOnShutdown lets a player reconnect promptly after a restart.
func (h *Handler) endOnShutdown(w http.ResponseWriter, cancel context.CancelFunc) func() {
	return interruptOnCancel(h.directPlays, w, cancel)
}

// Cancelling the request stops reading from the source, but cannot
// unblock a write to a player whose buffer is full. Interrupt that write
// too. The callback must finish before the handler returns the writer to
// net/http.
func interruptOnCancel(ctx context.Context, w http.ResponseWriter, cancel context.CancelFunc) func() {
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		if cancel != nil {
			cancel()
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now())
	})
	return func() {
		if !stop() {
			<-done
		}
	}
}

// accessEnded reports whether what let user play under grant no longer
// stands (see watchAccess). The server itself, as an API key that names
// no user plays, has no account to end.
func (h *Handler) accessEnded(ctx context.Context, user accounts.ID, grant playback.Grant) bool {
	if grant.Device != (accounts.ID{}) {
		if signedIn, err := h.Accounts.SignedIn(ctx, grant.Device); err == nil && !signedIn {
			return true
		}
	}
	if grant.Key != (accounts.ID{}) {
		if found, err := h.Accounts.APIKeyExists(ctx, grant.Key); err == nil && !found {
			return true
		}
	}
	if user == (accounts.ID{}) {
		return false
	}
	current, err := h.Accounts.User(ctx, user)
	return errors.Is(err, accounts.ErrNotFound) || err == nil && current.Refused(h.now())
}

// keyedUser is the user a media request made with the API key token plays
// for, and the key's identifier, as other requests made with an API key
// act (see keyCaller and targetUser): the user it names by userId, whose
// rules apply, else the server itself (keyUser). ok is false for a token
// that is no API key, and for a user named who is unknown, disabled, past
// their end date, outside their allowed hours, or outside the local
// network they may only connect from, as a grant for them is refused (see
// granted). The server is served from outside the local network, as
// every request made with an API key is.
func (h *Handler) keyedUser(r *http.Request, token string) (accounts.User, accounts.ID, bool) {
	key, err := h.Accounts.APIKeyByToken(r.Context(), token)
	if err != nil {
		return accounts.User{}, accounts.ID{}, false
	}
	b := bindErrors{}
	id, set := b.userID(r)
	switch {
	case len(b) > 0:
		return accounts.User{}, accounts.ID{}, false
	case !set:
		return keyUser, key.ID, true
	}
	user, err := h.Accounts.User(r.Context(), id)
	if err != nil || user.Refused(h.now()) || h.outsideHours(user) || remoteRefused(r, user) {
		return accounts.User{}, accounts.ID{}, false
	}
	return user, key.ID, true
}

// keyedGrant is a grant of version given to r's caller: for the caller
// and its device, or, for a request made with an API key, for the user it
// names by userId, as it acts for that user (see targetUser), or for no
// user when it names none, the server (see keyedUser), naming the key and
// relayed (see keyedRelay).
func keyedGrant(r *http.Request, version accounts.ID, relay bool) playback.Grant {
	c := callerFrom(r.Context())
	if c.APIKey == nil {
		return playback.Grant{Version: version, User: c.User.ID, Device: c.Device.ID, Relay: relay}
	}
	user, _ := bindErrors{}.userID(r)
	return playback.Grant{Version: version, User: user, Key: c.APIKey.ID, Relay: true}
}

// keyedRelay is relay for a grant given to r's caller, and true for an API
// key's: what a key's caller plays goes through Polyfin, as granted reads
// any grant naming a key.
func keyedRelay(r *http.Request, relay bool) bool {
	return relay || callerFrom(r.Context()).APIKey != nil
}

// headerTokenRelay reports whether r carries a token in a header, which a
// player following a redirect might send on to the host the redirect
// names: Polyfin then relays the version rather than sending the player
// to its source. The headers are Authorization and the legacy
// X-Emby-Authorization, X-Emby-Token and X-MediaBrowser-Token, which
// carry the token whether or not legacy authorization has Polyfin read
// them. Odin's player sends no header on to another host: checked with
// Odin 1.0.0 on an iPhone (#1734), whose request reached the host it was
// redirected to with neither the header nor the token. So a request
// whose every token in a header signs in a device of Odin, the app it
// signed in with matched exactly without case, whatever its version, is
// sent to the source; never by the User-Agent. A token that signs in no
// device is relayed.
func (h *Handler) headerTokenRelay(r *http.Request) bool {
	for token := range headerTokens(r) {
		if token == "" {
			return true
		}
		device, _, err := h.Accounts.DeviceByToken(r.Context(), token, forwarded.Client(r))
		if err != nil || !strings.EqualFold(device.Client, "Odin") {
			return true
		}
	}
	return false
}

// headerTokens yields each token r carries in a header (see
// headerTokenRelay): that of an Authorization or X-Emby-Authorization
// header holding Token=, empty when it cannot be read, and the value of
// X-Emby-Token and X-MediaBrowser-Token.
func headerTokens(r *http.Request) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, name := range []string{"Authorization", "X-Emby-Authorization"} {
			if value := r.Header.Get(name); strings.Contains(value, "Token=") {
				_, params, _ := strings.Cut(strings.TrimSpace(value), " ")
				if !yield(parseParameters(params).Token) {
					return
				}
			}
		}
		for _, name := range []string{"X-Emby-Token", "X-MediaBrowser-Token"} {
			if value := r.Header.Get(name); value != "" && !yield(value) {
				return
			}
		}
	}
}

// apiKeyOf is the API key r's caller signed with, zero for any other
// caller. The grants and play sessions given to a key's caller name it,
// and stand while it does (see granted). The media addresses Polyfin
// gives any caller carry its play session or a grant, never its token or
// key.
func apiKeyOf(r *http.Request) accounts.ID {
	if key := callerFrom(r.Context()).APIKey; key != nil {
		return key.ID
	}
	return accounts.ID{}
}

// stream serves a version's bytes: /Videos/{itemId}/stream, with an
// optional container extension.
func (h *Handler) stream(w http.ResponseWriter, r *http.Request) {
	h.logAppRequest(r, nil)
	name, extension, _ := strings.Cut(r.PathValue("file"), ".")
	if strings.EqualFold(extension, "m3u8") && (strings.EqualFold(name, "master") || strings.EqualFold(name, "main") || strings.EqualFold(name, "live")) {
		h.hlsPlaylist(w, r, name)
		return
	}
	if !strings.EqualFold(name, "stream") {
		processingError(w, http.StatusNotFound)
		return
	}
	if h.Accounts.Settings().ConvertedDownloads && convertedRequest(r, extension) {
		h.convertedDownload(w, r, extension)
		return
	}
	opened, ok := parseGUID(r.PathValue("itemId"))
	if !ok {
		validationProblem(w, map[string][]string{"itemId": {notValid(r.PathValue("itemId"))}})
		return
	}
	user, grant, ok := h.streamAccess(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	r, cancel := h.endWithAccess(w, r, user.ID, grant)
	defer cancel()
	// The user's playbacks at once count what is sent, reported or not.
	if !h.admitPlay(w, r, user, grant.Device) {
		return
	}
	// The connection a counted file holds is the user's, which their next
	// stream may close once they paused it (see playback.Service.Hold).
	r = r.WithContext(playback.ForUser(r.Context(), user.ID))
	item, err := h.played(r.Context(), user, opened)
	if err != nil {
		// An item without media sources is a request Jellyfin cannot
		// process (see errNoSources).
		status := http.StatusNotFound
		if errors.Is(err, errNoSources) {
			status = http.StatusBadRequest
		}
		processingError(w, status)
		return
	}
	// The version: the one the app names by its tag or media source id,
	// else the grant's, else the item's first. The app's choice wins over
	// the play session's: PlaybackInfo lists every version under one
	// session, and apps play the one the user picks with it, as Jellyfin
	// lets them. The grant only stands for the user, who may play any
	// version of the title.
	wanted := grant.Version
	if wanted == (accounts.ID{}) {
		wanted = opened
	}
	version, title, err := h.namedVersion(r, user, item)
	if err != nil {
		processingError(w, http.StatusBadRequest)
		return
	}
	named := version.ID != (accounts.ID{})
	if title {
		wanted = item.ID
	}
	// The title alone, in a request without a play session, as Infuse and
	// external players ask for it, and as apps that build the address
	// from item details name it, stands for the version the device's last
	// PlaybackInfo chose for the title, or the version its play started
	// with (see lastChosen). Else the title's own identifier stands for
	// the version PlaybackInfo and item details name after it: the first
	// they offer, those that failed lately left out, and those the version
	// rules or the user's quality group hide (see firstWorkingVersion).
	chosen := false
	if !named {
		version, chosen = h.lastChosen(r.Context(), user, grant, item, wanted, fromStart(r))
	}
	// Whether the title stands for the version, which another may then
	// stand in for (see analyzedFirst).
	standsIn := chosen || !named && wanted == item.ID && versioned(item.Kind)
	if !named && !chosen {
		if wanted == item.ID && versioned(item.Kind) {
			wanted = h.firstWorkingVersion(h.mediaContext(r, user), user, item)
		} else if wanted == item.ID && item.Kind == library.KindChannel {
			// As PlaybackInfo lists it (see channelStream).
			wanted = h.channelStream(r.Context(), user, grant.Device, item)
		}
		version, err = h.version(r.Context(), user, item, wanted)
		if err != nil {
			processingError(w, http.StatusBadRequest)
			return
		}
	}
	// An app that may not be told where the version comes from gets it
	// through Polyfin, whatever its grant asks (see keptFromSource). A
	// player that authenticates with a header might send it to the source
	// too (see headerTokenRelay), and one that refuses redirects across
	// protocols cannot follow them (see mustRelay): relay instead of
	// redirecting it.
	relayed := func(version library.Version) (kept, relay bool) {
		kept = h.keptFromSource(r, user, version)
		return kept, grant.Relay || kept || mustRelay(r, version) || h.headerTokenRelay(r) ||
			versioned(item.Kind) && h.androidRange(r, version, grant.Device)
	}
	kept, relay := relayed(version)
	// A player with no play session about to be sent from the start to a
	// version never analyzed has it analyzed first (see analyzedFirst).
	if grant.Version == (accounts.ID{}) && !relay && fromStart(r) && (item.Kind == library.KindMovie || item.Kind == library.KindEpisode) &&
		h.Playback.Redirects(r, version) {
		var ok bool
		if version, ok = h.analyzedFirst(r, user, item, version, standsIn); !ok {
			http.Error(w, "source unavailable", http.StatusBadGateway)
			h.streamFailed(r, user, item, query(r, "deviceId"))
			return
		}
		kept, relay = relayed(version)
	}
	// A play of the title with no play session keeps, past its start, the
	// version it started with (see lastChosen): its requests further into
	// the file, as it seeks, read the same file.
	if standsIn && grant.Version == (accounts.ID{}) && fromStart(r) {
		h.choseVersion(grant.Device, item.ID, version.ID)
	}
	grant.Relay = grant.Relay || kept
	if h.playsLive(r.Context(), item, version) {
		h.serveChannel(w, r, user, item, version, relay, grant)
		return
	}
	// PlaybackInfo never offers a version above the user's bitrate limit,
	// or taller than their quality group, as it is: this guards URLs kept
	// from before the limit was set, or made up. The hide rules are not
	// checked: they choose what is offered, and a play started before a
	// rule hid its version asks for it again as it seeks.
	if analysis, known := h.Playback.Analyzed(r.Context(), version.ID); known && overUserLimit(int64(user.MaxBitrate), analysis.Bitrate) {
		h.Logger.Info("A version above the user's bitrate limit was refused", "addon", version.AddonLog)
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !user.FitsGroup(h.versionHeight(r.Context(), version)) {
		h.Logger.Info("A version taller than the user's quality group was refused", "addon", version.AddonLog)
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if kept && h.namesSource(w, r, version, true) {
		return
	}
	contentType := mimeTypes[strings.ToLower(extension)]
	if item.Kind == library.KindRecording {
		h.serveRecording(w, r, version, contentType)
		return
	}
	if contentType == "" {
		// The type of the file the version's media sources describe, not
		// the one its source answers or its name suggests (see
		// fileContainer).
		contentType = mimeTypes[h.versionContainer(r.Context(), version)]
	}
	// The files of an HLS playlist relayed are the same play's (see
	// liveFile), named with a grant signed once one is named.
	grantToken := sync.OnceValue(func() string {
		return h.filesGrant(grant, user, version)
	})
	link := func(target, name string) string { return h.liveLink(r, item.ID, grantToken())(target, name) }
	if r.Method == http.MethodGet && (item.Kind == library.KindMovie || item.Kind == library.KindEpisode) {
		defer h.endOnShutdown(w, cancel)()
	}
	if err := h.Playback.Serve(w, r, version, playback.Delivery{Relay: relay, ContentType: contentType, Link: link}); err != nil && r.Context().Err() == nil {
		h.Logger.Warn("A stream could not be served", "addon", version.AddonLog, "error", err)
		h.streamFailed(r, user, item, query(r, "deviceId"))
	}
}

// namesNoVersion reports whether id, the version a PlaybackInfo request
// names, names no version of item: it is listed for another title, or,
// once versions is item's complete list, neither among them nor listed
// earlier, as far as the owners of the versions listed are kept (see
// library.Service.SavedVersionOwner). A version of item no longer
// offered, hidden by a rule, above the user's quality group or no longer
// listed by its addon, still names one, which the play refuses.
func (h *Handler) namesNoVersion(ctx context.Context, item library.Item, opened, id accounts.ID, versions []library.Version, complete bool) bool {
	if id == opened || slices.ContainsFunc(versions, func(v library.Version) bool { return v.ID == id }) {
		return false
	}
	if owner, listed := h.Library.SavedVersionOwner(ctx, id); listed {
		return owner != item.ID
	}
	return complete
}

// namedVersion is the version a stream request names: by its tag, where
// Polyfin's own addresses name it, else by its media source id. title
// reports that one of them names the title itself, which stands for no
// version in particular (see lastChosen). Jellyfin reads mediaSourceId
// alone and takes tag for a cache tag: apps that build the address from
// item details send the item's Etag there, or a value of their own. A
// name that is neither the title nor one of its versions is passed over,
// as Jellyfin passes over such a tag. A version of another title, or one
// the user may not play, is refused: err is then set.
func (h *Handler) namedVersion(r *http.Request, user accounts.User, item library.Item) (version library.Version, title bool, err error) {
	for _, name := range []string{"tag", "mediaSourceId"} {
		id, ok := parseGUID(query(r, name))
		if !ok {
			continue
		}
		if id == item.ID {
			title = true
			continue
		}
		known, listed := h.Library.KnownVersion(id)
		if listed && known.Item != item.ID {
			return library.Version{}, false, library.ErrNotFound
		}
		version, err = h.version(r.Context(), user, item, id)
		if err == nil || listed || !errors.Is(err, library.ErrNotFound) {
			return version, false, err
		}
	}
	return library.Version{}, title, nil
}

// lastChosen is the version a stream request for the title alone plays,
// wanted being the title opened, when it names no version (see
// namedVersion) and carries no play session: the one its device's last
// PlaybackInfo chose for the title, or that the device's last play of the
// title with no play session started with. Infuse and external players
// send such requests, and apps that build the address from item details
// name the title's own identifier, which item details give the title's
// first version: they would otherwise get that first version, which
// PlaybackInfo may have passed over, as a host that failed or asked to
// slow down. PlaybackInfo names the version it chose after the title
// only when it is that first version, which stays the choice. A request
// from the start (starting) keeps the choice only while the title still
// offers it to the user (see offered), not once it failed, or a rule or
// the user's quality group hides it, nor a torrent that did not start
// lately, which a play picking no version passes over, nor a version
// above the user's bitrate limit: the play then starts on another, which
// becomes the choice. A request further into the file keeps the choice
// whatever its state, so that a play keeps, as it seeks, the version it
// started with. ok is false when no such choice stands.
func (h *Handler) lastChosen(ctx context.Context, user accounts.User, grant playback.Grant, item library.Item, wanted accounts.ID, starting bool) (library.Version, bool) {
	if wanted != item.ID || !versioned(item.Kind) || grant.Version != (accounts.ID{}) || grant.Device == (accounts.ID{}) {
		return library.Version{}, false
	}
	chosen, ok := h.chosenFor(grant.Device, item.ID)
	if !ok {
		return library.Version{}, false
	}
	if starting {
		versions := h.readyPick(ctx, user, item.ID, chosen)
		if versions == nil {
			var err error
			versions, err = h.Library.Versions(ctx, user, item.ID)
			if err != nil {
				return library.Version{}, false
			}
		}
		if !slices.ContainsFunc(h.offered(ctx, user, item, versions), func(v library.Version) bool {
			if v.ID != chosen || h.didNotStart(v) {
				return false
			}
			// A version above the user's bitrate limit, as one set since
			// the choice, is refused (see stream): the play starts on
			// another.
			analysis, known := h.Playback.Analyzed(ctx, v.ID)
			return !known || !overUserLimit(int64(user.MaxBitrate), analysis.Bitrate)
		}) {
			return library.Version{}, false
		}
	}
	version, err := h.version(ctx, user, item, chosen)
	return version, err == nil
}

// fromStart reports whether a stream request asks for a version's bytes
// from their start: with no range, or a range from byte 0, as a player's
// first request of a file is. Its later requests, as it seeks, ask from
// further on.
func fromStart(r *http.Request) bool {
	asked := strings.TrimSpace(r.Header.Get("Range"))
	return asked == "" || strings.HasPrefix(asked, "bytes=0-")
}

// analyzedFirst is the version a stream request from its start, with no
// play session, is sent to: version, analyzed now if it never was, so
// that an app is never sent to a file the analysis would refuse, as
// PlaybackInfo refuses it: an error file or a short clip its host
// answers in its place, a host that refuses it or asks to slow down, a
// file that is no video. Infuse and external players ask for a stream
// with no PlaybackInfo before; the first byte the stream route checks
// before sending a player to a source tells none of that. The analysis
// is kept, for the play's PlaybackInfo and its next plays. A version
// whose analysis failed lately fails again at once, until its failure is
// forgotten, as in PlaybackInfo.
//
// When the title stands for the version (standsIn), as a request naming
// the title alone, a version whose analysis fails gives way to the next
// one the title offers, analyzed in turn when never analyzed, within
// VersionAttempts in all, as a play picking no version tries them. A
// version the app named itself is the one it plays or nothing: ok is
// false when its analysis fails, or when none of those tried plays.
//
// Torrents, files of Polyfin's own folders and those it reads as inputs,
// and versions holding one of their source's connections are played as
// before: there is no other host's answer to check, or the stream reads
// them as the analysis would.
func (h *Handler) analyzedFirst(r *http.Request, user accounts.User, item library.Item, version library.Version, standsIn bool) (library.Version, bool) {
	ctx := r.Context()
	unchecked := func(v library.Version) bool {
		return v.Torrent != nil || v.LocalFolder || v.HoldsConnection || h.Playback.ReadsInput(v)
	}
	analyzes := func(v library.Version) bool {
		_, err := h.Playback.Analyze(ctx, v)
		if err != nil && ctx.Err() == nil {
			h.Logger.Info("A version a stream asked for could not be analyzed: the app is not sent to it", "addon", v.AddonLog, "error", err)
		}
		return err == nil
	}
	if unchecked(version) || analyzes(version) {
		return version, true
	}
	if !standsIn || ctx.Err() != nil {
		return version, false
	}
	versions, err := h.Library.Versions(ctx, user, item.ID)
	if err != nil {
		return version, false
	}
	tries := h.Accounts.Settings().VersionAttempts - 1
	for _, next := range h.offered(h.mediaContext(r, user), user, item, versions) {
		switch {
		case next.ID == version.ID || h.didNotStart(next):
			continue
		case unchecked(next):
			return next, true
		case tries <= 0 || ctx.Err() != nil:
			return version, false
		}
		tries--
		if analyzes(next) {
			h.Logger.Info("A stream of the title plays its next version", "addon", next.AddonLog)
			return next, true
		}
	}
	return version, false
}

// mimeTypes are the content types of media containers.
var mimeTypes = map[string]string{
	"mkv":  "video/x-matroska",
	"mp4":  "video/mp4",
	"m4v":  "video/mp4",
	"webm": "video/webm",
	"mov":  "video/quicktime",
	"avi":  "video/x-msvideo",
	"ts":   "video/mp2t",
	"mpeg": "video/mpeg",
	"m3u8": "application/vnd.apple.mpegurl",
	"hls":  "application/vnd.apple.mpegurl",
}

// subtitle serves a version's subtitle, an addon's file or a track inside
// the version, in the format the player asks, optionally from a start
// position.
func (h *Handler) subtitle(w http.ResponseWriter, r *http.Request) {
	h.logAppRequest(r, nil)
	name, format, _ := strings.Cut(r.PathValue("file"), ".")
	opened, okItem := parseGUID(r.PathValue("itemId"))
	index, errIndex := strconv.Atoi(r.PathValue("index"))
	if !strings.EqualFold(name, "stream") || !okItem || errIndex != nil {
		processingError(w, http.StatusNotFound)
		return
	}
	var start time.Duration
	if raw := r.PathValue("startTicks"); raw != "" {
		var ok bool
		if start, ok = parseTickDuration(raw); !ok {
			processingError(w, http.StatusNotFound)
			return
		}
	}
	item := opened
	if owner, ok := h.Library.VersionOwner(opened); ok {
		item = owner
	}
	// A signed-in caller gets the files described for them: users see
	// different sources, and so different files (see keptSubtitles).
	// A caller Polyfin does not know gets nothing, and the answer of a
	// title nobody opened whether or not this one was described lately.
	user, _, signedIn := h.streamAccess(r)
	if !signedIn {
		processingError(w, http.StatusNotFound)
		return
	}
	// The caller must still see the title, files kept for them included:
	// a list is kept for hours, past a change of what they may see, as a
	// parental limit or a library taken away.
	title, err := h.title(r.Context(), user, item)
	if err != nil {
		processingError(w, http.StatusNotFound)
		return
	}
	titles, ok := h.keptSubtitles(user, item)
	if !ok {
		// Not described for the caller since the server started: describe
		// the item again for them.
		p, _ := h.playable(r.Context(), user, title)
		titles = p.subtitles
	}
	// A version's streams list first the subtitle files of its title first
	// described, then its own; its tracks follow, served whole (see
	// embeddedTrack and pgsTrack), then the text copies of its picture
	// subtitles and its title's files listed since (see tailItems). The
	// version is looked for past its title's first files only, unless
	// those hold subtitles made by speech recognition, each listed by one
	// version (see speechOf).
	var version library.Version
	files := versionSubtitles{front: titles.files[:titles.first], titles: titles.first, user: titles.user}
	var tail playback.TailItem
	var inTail bool
	byVersion := slices.ContainsFunc(files.front, func(file library.ExternalSubtitle) bool { return file.Speech != nil })
	if index >= titles.first || byVersion {
		found, ok := h.sourceVersion(r, item)
		switch {
		case ok:
			version, files = found, h.listedFiles(r.Context(), titles, found)
			if index >= len(files.front) {
				tail, inTail = h.tailAt(r.Context(), item, found, files, index)
			}
		case byVersion:
			processingError(w, http.StatusNotFound)
			return
		}
	}
	front := len(files.front)
	var file library.ExternalSubtitle
	isFile := index >= 0 && index < front
	switch {
	case isFile:
		file = files.front[index]
	case inTail && tail.Copy == nil:
		file, isFile = files.later[tail.Later], true
	}
	var text subtitleText
	switch {
	case index < 0:
		processingError(w, http.StatusInternalServerError)
		return
	case inTail && tail.Copy != nil:
		// A picture subtitle's text copy, served as other text subtitles
		// are, in the format asked.
		analysis, _ := h.Playback.Analyzed(r.Context(), version.ID)
		var found bool
		if text.cues, found = h.Playback.TextCopyCues(r.Context(), version, analysis, files.front, tail.Copy.Slot); !found {
			processingError(w, http.StatusInternalServerError)
			return
		}
	case !isFile && pgsFormat(format):
		data, found := h.pgsTrack(r, item, index-front)
		if !found {
			processingError(w, http.StatusInternalServerError)
			return
		}
		// As Jellyfin 12.2 serves the raw file: apps that draw PGS read
		// it by ranges as they play.
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
		return
	case !isFile:
		var found bool
		// Jellyfin answers 500 for a subtitle it cannot serve.
		if text, found = h.embeddedTrack(r, item, index-front); !found {
			processingError(w, http.StatusInternalServerError)
			return
		}
	case pictureFile(file):
		// A PGS file goes out as it is, as Jellyfin 12.2 serves one; a
		// VobSub pair is not one file, and pictures are not text.
		if file.Format != "sup" || !pgsFormat(format) {
			processingError(w, http.StatusInternalServerError)
			return
		}
		h.pgsFile(w, r, file)
		return
	default:
		current, err := h.currentFile(r.Context(), version, file)
		if err == nil {
			text, err = h.subtitleFile(r.Context(), current)
		}
		if err != nil {
			h.subtitleReadError(w, r, file, err)
			return
		}
		// An addon's subtitle is synced to the version it is served for.
		if addonSubtitle(current) {
			if played, ok := h.subtitleVersion(r, item); ok {
				text = h.syncedSubtitle(r.Context(), played, current, text)
			}
		}
	}
	data, contentType, ok := text.write(format, start)
	if !ok {
		processingError(w, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentType)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

// trackWait bounds how long a subtitle request waits for its track to be
// read whole through the version's index: seconds usually, longer when the
// host slows Polyfin down.
const trackWait = 2 * time.Minute

// sourceVersion is the version a subtitle URL names, for the caller it
// plays for: the URL carries a grant given to the caller, or an app's own
// token (see streamAccess). The title's own identifier stands for the
// version its first media source describes (see firstWorkingVersion), as
// the app asking is offered them, with the user's track choices on the
// title.
func (h *Handler) sourceVersion(r *http.Request, item accounts.ID) (library.Version, bool) {
	user, _, signedIn := h.streamAccess(r)
	wanted, ok := parseGUID(r.PathValue("mediaSourceId"))
	if !signedIn || !ok {
		return library.Version{}, false
	}
	if wanted == item {
		title, err := h.title(r.Context(), user, item)
		if err != nil {
			return library.Version{}, false
		}
		wanted = h.firstWorkingVersion(h.mediaContext(r, user), user, title)
	}
	version, err := h.Library.Version(r.Context(), user, item, wanted)
	return version, err == nil
}

// embeddedTrack returns an embedded text track of the version a subtitle
// URL names, stream being its FFmpeg index. A track the version's index
// lists is read whole through it, now if it was not before: its file keeps
// what the WebVTT remuxes extract loses, ASS styles first; asking for one
// awaiting a fill queues it (see playback.Service.SubtitleTrack). Else it
// is the track remuxes extracted whole, if they did.
func (h *Handler) embeddedTrack(r *http.Request, item accounts.ID, stream int) (subtitleText, bool) {
	version, ok := h.sourceVersion(r, item)
	if !ok {
		return subtitleText{}, false
	}
	analysis, ok := h.Playback.Analyzed(r.Context(), version.ID)
	if !ok || !playback.ExtractableSubtitle(analysis, stream) {
		return subtitleText{}, false
	}
	return h.embeddedText(r.Context(), version, analysis, stream)
}

func (h *Handler) embeddedText(ctx context.Context, version library.Version, analysis media.Analysis, stream int) (subtitleText, bool) {
	reading, cancel := context.WithTimeout(ctx, trackWait)
	defer cancel()
	if track, err := h.Playback.SubtitleTrack(reading, version, analysis, stream); err == nil {
		if text, err := readSubtitleText(track.Data); err == nil {
			return text, true
		}
	}
	cues, ok := h.Playback.ExtractedTrack(ctx, version.ID, analysis.Duration, stream)
	return subtitleText{cues: cues}, ok
}

// pgsFormat reports whether a subtitle URL asks for PGS, as Jellyfin
// names it: "pgssub", "pgs" or "sup".
func pgsFormat(format string) bool {
	return strings.Contains(strings.ToLower(format), "pgs") || strings.EqualFold(format, "sup")
}

// pgsTrack returns an embedded PGS track of the version a subtitle URL
// names, stream being its FFmpeg index, as a SUP file read whole through
// the version's index, and whether it could be.
func (h *Handler) pgsTrack(r *http.Request, item accounts.ID, stream int) ([]byte, bool) {
	version, ok := h.sourceVersion(r, item)
	if !ok {
		return nil, false
	}
	analysis, ok := h.Playback.Analyzed(r.Context(), version.ID)
	if !ok || !playback.PGSSubtitle(analysis, stream) {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), trackWait)
	defer cancel()
	track, err := h.Playback.SubtitleTrack(ctx, version, analysis, stream)
	if err != nil || track.Format != "sup" {
		return nil, false
	}
	return track.Data, true
}

// pgsFile serves a PGS file beside a local file as it is, byte ranges
// included: apps that draw PGS read it by ranges as they play.
func (h *Handler) pgsFile(w http.ResponseWriter, r *http.Request, file library.ExternalSubtitle) {
	header := http.Header{}
	for _, name := range []string{"Range", "If-Range"} {
		if value := r.Header.Get(name); value != "" {
			header.Set(name, value)
		}
	}
	response, err := h.Stremio.Open(r.Context(), r.Method, file.URL, header, file.Confined)
	if err != nil {
		processingError(w, http.StatusInternalServerError)
		return
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK, http.StatusPartialContent, http.StatusRequestedRangeNotSatisfiable:
	default:
		processingError(w, http.StatusInternalServerError)
		return
	}
	for _, name := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified"} {
		if value := response.Header.Get(name); value != "" {
			w.Header().Set(name, value)
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	relayed.Sandbox(w.Header())
	w.WriteHeader(response.StatusCode)
	_, _ = io.Copy(w, response.Body)
}

// maxSubtitleBytes bounds subtitle downloads.
const maxSubtitleBytes = 8 << 20

// Bound a subtitle file's wait as for a catalog page.
const subtitleWaitMost = 15 * time.Minute

func (h *Handler) subtitleReadError(w http.ResponseWriter, r *http.Request, file library.ExternalSubtitle, err error) {
	// A local refusal during a wait is not another failure upstream.
	if r.Context().Err() == nil && !errors.Is(err, stremio.ErrAskedToWait) {
		h.Logger.Warn("A subtitle could not be read", "addon", file.Addon, "error", err)
	}
	processingError(w, http.StatusInternalServerError)
}

// readSubtitleFile reads a subtitle file, downloading an addon's. A file
// inside a torrent is fetched from its swarm once, then kept (see
// playback.Service.TorrentSubtitle); one a user added, or one made by
// speech recognition, is read from the database. subtitleFile keeps what
// it reads.
func (h *Handler) readSubtitleFile(ctx context.Context, file library.ExternalSubtitle) (subtitleText, error) {
	if file.Uploaded || file.Torrent != nil || file.Speech != nil {
		var data []byte
		var err error
		switch {
		case file.Uploaded:
			data, err = h.Library.UploadedSubtitleText(ctx, file.ID)
		case file.Speech != nil:
			data, err = h.Library.SpeechSubtitleText(ctx, file.ID)
		default:
			data, err = h.Playback.TorrentSubtitle(ctx, file)
		}
		if err != nil {
			return subtitleText{}, err
		}
		text, err := readSubtitleText(data)
		if err != nil {
			return subtitleText{}, err
		}
		return text, nil
	}
	// The file identifier includes the addon and URL. A renewed link or
	// another track on the same host can be tried without waiting.
	if until, ok := h.subtitleWaits.Get(file.ID); ok {
		if left := until.Sub(h.now()); left > 0 {
			return subtitleText{}, stremio.AskedToWait(left)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	response, err := h.Stremio.Open(ctx, http.MethodGet, file.URL, nil, file.Confined)
	if err != nil {
		return subtitleText{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		now := h.now()
		wait, said := stremio.ResponseRetryAfter(response, now)
		if !said && response.StatusCode == http.StatusTooManyRequests {
			wait = 5 * time.Second
		}
		if wait > 0 {
			h.subtitleWaits.Put(file.ID, now.Add(min(wait, subtitleWaitMost)))
		}
		return subtitleText{}, errors.New("subtitle unavailable: HTTP " + strconv.Itoa(response.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxSubtitleBytes))
	if err != nil {
		return subtitleText{}, err
	}
	text, err := readSubtitleText(data)
	if err != nil {
		return subtitleText{}, err
	}
	return text, nil
}

// playbackReport is what apps report about playback: Jellyfin's
// PlaybackStartInfo, PlaybackProgressInfo and PlaybackStopInfo.
type playbackReport struct {
	ItemId              string
	MediaSourceId       string
	PlaySessionId       string
	PlayMethod          string
	PositionTicks       looseInt
	IsPaused            bool
	IsMuted             bool
	CanSeek             bool
	AudioStreamIndex    looseInt
	SubtitleStreamIndex looseInt
	VolumeLevel         looseInt
	RepeatMode          string
	PlaybackOrder       string
	PlaylistItemId      string
	NowPlayingQueue     []queueItem
	// Failed is set on stops of playbacks that failed (PlaybackStopInfo).
	Failed bool
}

func (report playbackReport) state() playback.PlayState {
	state := playback.PlayState{
		MediaSourceID: report.MediaSourceId,
		PlaySessionID: report.PlaySessionId,
		PlayMethod:    report.PlayMethod,
		Position:      time.Duration(report.PositionTicks.value) * 100,
		Paused:        report.IsPaused,
		Muted:         report.IsMuted,
		CanSeek:       report.CanSeek,
		RepeatMode:    report.RepeatMode,
		PlaybackOrder: report.PlaybackOrder,
	}
	state.Item, _ = parseGUID(report.ItemId)
	if report.AudioStreamIndex.set {
		state.AudioStreamIndex = new(int(report.AudioStreamIndex.value))
	}
	if report.SubtitleStreamIndex.set {
		state.SubtitleStreamIndex = new(int(report.SubtitleStreamIndex.value))
	}
	if report.VolumeLevel.set {
		state.VolumeLevel = new(int(report.VolumeLevel.value))
	}
	state.Queued, state.Next = report.NowPlayingQueue != nil, report.next()
	state.Failed = report.Failed
	return state
}

// reportPlayback records a playback report posted as JSON. Like Jellyfin, it
// accepts reports for unknown items and answers nothing.
func (h *Handler) reportPlayback(parameter string, event playbackEvent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !jsonContent(r.Header.Get("Content-Type")) {
			unsupportedMediaTypeProblem(w)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			processingError(w, http.StatusRequestEntityTooLarge)
			return
		}
		if len(bytes.TrimSpace(body)) == 0 {
			validationProblem(w, map[string][]string{
				"":        {"A non-empty request body is required."},
				parameter: {"The " + parameter + " field is required."},
			})
			return
		}
		var report playbackReport
		if err := unmarshalBody(body, &report); err != nil || !ticksFitDuration(report.PositionTicks.value) {
			validationProblem(w, map[string][]string{"$": {"The JSON value could not be converted."}, parameter: {"The " + parameter + " field is required."}})
			return
		}
		h.record(r, event, report.state(), report.PositionTicks.set)
		w.WriteHeader(http.StatusNoContent)
	}
}

// pingPlayback keeps a play session alive: Polyfin's sessions need no
// keeping, but a channel's buffer goes on growing for it (see
// playback.Service.KeepWatching). Another user's play session is left
// alone (see ownsPlaySession).
func (h *Handler) pingPlayback(w http.ResponseWriter, r *http.Request) {
	session := strings.TrimSpace(query(r, "playSessionId"))
	if session == "" {
		validationProblem(w, map[string][]string{"playSessionId": {"The playSessionId field is required."}})
		return
	}
	if h.ownsPlaySession(r.Context(), session) {
		h.Playback.KeepWatching(session)
	}
	w.WriteHeader(http.StatusNoContent)
}

// ownsPlaySession reports whether the caller of ctx may stop or keep
// alive the play session session. Apps only ever name the play sessions
// PlaybackInfo gave them, which Polyfin signs for their user: one signed
// for another user is not theirs. An API key's caller owns the play
// sessions given to it, for a user or for the server. A session Polyfin
// did not sign was made up by the app that names it, but for the key of
// a track's conversion asked with none, which is its user's alone.
func (h *Handler) ownsPlaySession(ctx context.Context, session string) bool {
	c := callerFrom(ctx)
	grant, err := h.Playback.Signer().Verify(session)
	if err != nil {
		// A track's HLS conversion asked with no play session is keyed by
		// its user and version (see audioRemux).
		owner, _, keyed := strings.Cut(session, "|")
		return !keyed || owner == c.User.ID.String()
	}
	return grant.User == c.User.ID || c.APIKey != nil && grant.Key == c.APIKey.ID
}

// legacyReport records a report sent the older way, as query parameters on
// /PlayingItems/{itemId}.
func (h *Handler) legacyReport(event playbackEvent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b := bindErrors{}
		item := b.pathID(r, "itemId")
		var position time.Duration
		positionKnown := false
		if raw := strings.TrimSpace(query(r, "positionTicks")); raw != "" {
			position, positionKnown = parseTickDuration(raw)
			if !positionKnown {
				b.add("positionTicks", notValid(raw))
			}
		}
		paused, _ := b.bool(r, "isPaused")
		if len(b) > 0 {
			validationProblem(w, b)
			return
		}
		h.record(r, event, playback.PlayState{
			Item:          item,
			MediaSourceID: query(r, "mediaSourceId"),
			PlaySessionID: query(r, "playSessionId"),
			Position:      position,
			Paused:        paused,
		}, positionKnown)
		w.WriteHeader(http.StatusNoContent)
	}
}
