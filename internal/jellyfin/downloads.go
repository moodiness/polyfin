package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
)

// download serves a version as a file to save, for the apps that keep
// titles for offline viewing: /Items/{itemId}/Download, where the item is a
// title or one of its versions. A title stands for the version its grant
// names, else for its first version that has not failed, as in item
// details and PlaybackInfo. It is served as the stream route serves it,
// redirected or relayed, under the version's file name.
//
// Jellyfin downloads only files on its own disks; Polyfin's versions are
// all remote, and download as its streams play. Jellyfin also refuses HEAD
// here, which Polyfin answers as it answers GET, as on its other routes.
func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	h.serveFile(w, r, true)
}

// itemFile serves a version as /Items/{itemId}/File does: as the download
// route does, under the same permissions, but to be read rather than
// saved, without a file name. Jellyfin serves any signed-in user the file
// on its disk; Polyfin's files are the addons' streams, which the download
// permissions guard, but for audio, which plays from it (see
// serveAudioFile).
func (h *Handler) itemFile(w http.ResponseWriter, r *http.Request) {
	h.serveFile(w, r, false)
}

// serveFile serves the version a request names, as a file to save when
// attachment is set.
func (h *Handler) serveFile(w http.ResponseWriter, r *http.Request, attachment bool) {
	h.logAppRequest(r, nil)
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
	// The connection a counted file holds is the user's (see
	// playback.Service.Hold).
	r = r.WithContext(playback.ForUser(r.Context(), user.ID))
	// Like Jellyfin's download policy, a download is refused before
	// anything is looked up, whatever the credentials. A file to read is
	// refused once it is known to be no audio (see serveAudioFile).
	mayDownload := h.Accounts.MayDownload(user)
	if !mayDownload && attachment {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	// What is sent ends once the access it was sent under does.
	r, cancel := h.endWithAccess(w, r, user.ID, grant)
	defer cancel()
	item, err := h.Library.Item(r.Context(), user, opened)
	if errors.Is(err, library.ErrNotFound) {
		if owner, isVersion := h.Library.VersionOwner(opened); isVersion {
			item, err = h.Library.Item(r.Context(), user, owner)
		}
	}
	if errors.Is(err, library.ErrNotFound) {
		// A finished recording is a file of Polyfin's own, served as it
		// is, under the same permissions.
		if recording, ok := h.recordingTitle(r.Context(), user, opened); ok {
			if !mayDownload {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			h.serveRecordingFile(w, r, user, recording, attachment)
			return
		}
		notFoundProblem(w)
		return
	}
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	// Jellyfin refuses to download an item that is no file, a folder or a
	// series, as a request it cannot process (BaseItem.CanDownload is
	// false but for videos, audio, books and photos): no addon is asked
	// for streams of it.
	if !hasSources(item.Kind) {
		processingError(w, http.StatusBadRequest)
		return
	}
	if !attachment && audioItem(item.Kind) {
		h.serveAudioFile(w, r, user, grant, item)
		return
	}
	if !mayDownload {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	wanted := opened
	if opened == item.ID {
		wanted = grant.Version
		if wanted == (accounts.ID{}) {
			wanted = h.firstWorkingVersion(h.mediaContext(r, user), user, item)
		}
	}
	version, err := h.Library.Version(r.Context(), user, item.ID, wanted)
	if err != nil {
		processingError(w, http.StatusBadRequest)
		return
	}
	refusal := h.downloadRefusal(r.Context(), user, version)
	if refusal == http.StatusBadRequest || h.hiddenVersion(r.Context(), user, version) {
		// Jellyfin refuses to download what has no file, a series or a
		// season, as a request it cannot process; a version that is not one
		// file is refused the same way (see downloadRefusal), as is one the
		// version rules hide, which is listed nowhere.
		processingError(w, http.StatusBadRequest)
		return
	}
	if refusal == http.StatusForbidden {
		// Without a group the version fits, the title is refused as
		// downloads are without the permission.
		h.Logger.Info("A download taller than the user's quality group was refused", "addon", version.AddonLog)
		w.WriteHeader(http.StatusForbidden)
		return
	}
	// An app that may not be told where the version comes from gets it
	// through Polyfin (see keptFromSource), and no playlist to save: its
	// lines would be its source's addresses.
	kept := h.keptFromSource(r, user, version)
	if kept && h.namesSource(w, r, version, false) {
		return
	}
	container, contentType := h.fileType(r.Context(), item, version)
	delivery := playback.Delivery{
		// A player that authenticates with a header might send it to the
		// source too (see headerTokenRelay): relay instead of redirecting it.
		Relay:       kept || grant.Relay || h.headerTokenRelay(r),
		ContentType: contentType,
	}
	if attachment {
		delivery.Attachment = downloadName(item, version, container)
	}
	if err := h.Playback.Serve(w, r, version, delivery); err != nil && r.Context().Err() == nil {
		h.Logger.Warn("A download could not be served", "addon", version.AddonLog, "error", err)
	}
}

// serveAudioFile answers /Items/{itemId}/File for a track, an audiobook or
// a theme song as /Audio/{itemId}/stream?static=true answers it (see
// audioOf and serveTrack): to every user who may play it, under the limit
// of playbacks at once, whatever their download permission. Music apps
// that play without conversion read a song from it, which Jellyfin serves
// any signed-in user, and the stream route already serves the same bytes
// to every user who plays. A stream that is an HLS playlist or a DASH
// manifest is not one file, and is refused as its download is.
func (h *Handler) serveAudioFile(w http.ResponseWriter, r *http.Request, user accounts.User, grant playback.Grant, item library.Item) {
	if !h.admitPlay(w, r, user, grant.Device) {
		return
	}
	version, _, err := h.namedVersion(r, user, item)
	if errors.Is(err, library.ErrNotFound) || err == nil && version.ID == (accounts.ID{}) {
		version, err = h.version(r.Context(), user, item, item.ID)
	}
	if err != nil || version.Audio != nil && (version.Audio.Manifest == "hls" || version.Audio.Manifest == "dash") {
		processingError(w, http.StatusBadRequest)
		return
	}
	h.choseVersion(grant.Device, item.ID, version.ID)
	h.serveTrack(w, r, audioRequest{user: user, grant: grant, item: item, version: version}, h.audioFileContainer(r.Context(), item, version))
}

// firstWorkingVersion is the version a title's own identifier stands for:
// its first as the user is offered them (see offered), those that failed
// lately left out, and past the torrents that did not start lately, as a
// play picking no version passes them over (see tryable); else the
// title's identifier, which stands for its first. PlaybackInfo names the
// version it chooses after the title when it is the first, so every
// request naming the title's identifier as a media source finds a version
// that may play here, never in the addons' order, whose first may have
// failed and be left out of the answers.
func (h *Handler) firstWorkingVersion(ctx context.Context, user accounts.User, item library.Item) accounts.ID {
	versions, err := h.Library.Versions(ctx, user, item.ID)
	if err != nil {
		return item.ID
	}
	versions = h.offered(ctx, user, item, versions)
	if i := slices.IndexFunc(versions, func(v library.Version) bool { return !h.didNotStart(v) }); i >= 0 {
		return versions[i].ID
	}
	if len(versions) > 0 {
		return versions[0].ID
	}
	return item.ID
}

// downloadRefusal is the status /Items/{itemId}/Download refuses a
// version with for user, 0 when it serves it: what it alone tells, which
// CanDownload tells too. A version that is not one file is refused as a
// request that cannot be processed: a DVD, read from its input; a
// torrent's file, whose swarm only a playback joins; and a track whose
// stream is an HLS playlist or a DASH manifest, which playback reads
// through FFmpeg, as relaying it would give the playlist alone. Only
// versions that fit the user's quality group download, as downloads are
// never converted; the others are refused as downloads are without the
// permission.
func (h *Handler) downloadRefusal(ctx context.Context, user accounts.User, version library.Version) int {
	switch {
	case h.Playback.ReadsInput(version) || version.Torrent != nil ||
		version.Audio != nil && (version.Audio.Manifest == "hls" || version.Audio.Manifest == "dash"):
		return http.StatusBadRequest
	case !user.FitsGroup(h.versionHeight(ctx, version)):
		return http.StatusForbidden
	}
	return 0
}

// setDownload tells apps that a movie or an episode with versions can be
// downloaded, when they asked, the user may download and one of the
// versions downloads (see downloadRefusal), and with withPath names in
// Path the file the version it was opened as (see openedIndex) downloads
// as.
func (h *Handler) setDownload(r *http.Request, user accounts.User, dto *BaseItemDto, item library.Item, versions []library.Version, opened accounts.ID, withPath bool) {
	if len(versions) == 0 {
		return
	}
	if dto.CanDownload != nil && h.Accounts.MayDownload(user) &&
		slices.ContainsFunc(versions, func(v library.Version) bool { return h.downloadRefusal(r.Context(), user, v) == 0 }) {
		dto.CanDownload = new(true)
	}
	if withPath {
		version := versions[openedIndex(opened, versions)]
		container, _ := h.fileType(r.Context(), item, version)
		dto.Path = downloadName(item, version, container)
	}
}

// setAudioDownload tells apps that a track, an audiobook or a theme song
// can be downloaded, when they asked, as Jellyfin tells of its audio: when
// the user may download and the item's version, when known, downloads
// (see downloadRefusal). A listing knows no version of most tracks, and
// never asks their addons: the permission alone tells there, as the
// download asks the addon for the track's link, which is never a
// torrent's file and has no height.
func (h *Handler) setAudioDownload(ctx context.Context, user accounts.User, dto *BaseItemDto, versions []library.Version) {
	if dto.CanDownload == nil {
		return
	}
	dto.CanDownload = new(h.Accounts.MayDownload(user) && (len(versions) == 0 || h.downloadRefusal(ctx, user, versions[0]) == 0))
}

// fileType is the container a version is served in as a file, and its
// content type: a video's container, and for a track or an audiobook its
// audio's (see audioFileContainer), as Jellyfin serves an audio file under
// its own type. The content type is empty when unknown: the source's then
// goes through.
func (h *Handler) fileType(ctx context.Context, item library.Item, version library.Version) (string, string) {
	if audioItem(item.Kind) {
		container := h.audioFileContainer(ctx, item, version)
		return container, audioMimeTypes[container]
	}
	container := h.versionContainer(ctx, version)
	return container, mimeTypes[container]
}

// audioFileContainer is the container of a track's or an audiobook's
// stream: as analyzed, else as its addon describes it, else as its addon
// labels the item; of the names an analysis gives, the first an audio
// file has, else the first. It is empty when none tells.
func (h *Handler) audioFileContainer(ctx context.Context, item library.Item, version library.Version) string {
	var container string
	if analysis, ok := h.Playback.Analyzed(ctx, version.ID); ok {
		container = analyzedAudio(analysis).source.Container
	} else if described, ok := addonAudio(version); ok {
		container = described.source.Container
	} else {
		container = audioContainer(item.Container, "")
	}
	for name := range strings.SplitSeq(container, ",") {
		if audioMimeTypes[name] != "" {
			return name
		}
	}
	first, _, _ := strings.Cut(container, ",")
	return first
}

// downloadName is the name a version is saved as: its file name, else one
// made from the title and container, the version's file type (see
// fileType); "audio" stands for an audio container that is unknown, as in
// a Subsonic download.
func downloadName(item library.Item, version library.Version, container string) string {
	if name := safeFileName(path.Base(strings.ReplaceAll(version.Filename, `\`, "/"))); name != "" && name != "." && name != "/" {
		return name
	}
	title := item.Name
	if item.Kind == library.KindEpisode {
		title = fmt.Sprintf("%s S%02dE%02d %s", item.SeriesName, item.ParentIndexNumber, item.IndexNumber, item.Name)
	}
	if audioItem(item.Kind) {
		container = cmpOr(container, "audio")
	}
	return safeFileName(strings.NewReplacer("/", "-", `\`, "-").Replace(title)) + "." + container
}

// safeFileName drops what a file name may not carry on the devices apps
// save to: control characters and quotes, which Jellyfin also drops.
func safeFileName(name string) string {
	return strings.TrimSpace(strings.Map(func(c rune) rune {
		if c < ' ' || c == 0x7f || c == '"' {
			return -1
		}
		return c
	}, name))
}
