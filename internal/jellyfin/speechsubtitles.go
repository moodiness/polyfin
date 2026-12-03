package jellyfin

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localization"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/subtitles"
	"github.com/moodiness/polyfin/internal/thumbnails"
	"github.com/moodiness/polyfin/internal/transcribe"
)

// Polyfin offers to make a subtitle by speech recognition (see package
// transcribe) through the remote subtitle search of Jellyfin apps: for a
// version without subtitles in the language searched, the search lists
// one entry, of Polyfin, named as made by speech recognition, and
// downloading it asks for the subtitle, which comes among the version's
// streams once made. Only users with the permission see it, while the
// server has an endpoint; API keys, which have no user to ask for it, do
// not.

// speechSubtitleID names the subtitle by speech recognition of a version
// of a title in a language: the title's identifier, the version's, then
// the language's ISO 639-2/B code.
func speechSubtitleID(item, version accounts.ID, language string) string {
	return item.String() + version.String() + language
}

var speechSubtitlePattern = regexp.MustCompile(`^[0-9a-f]{64}[a-z]{3}$`)

// parseSpeechSubtitleID reads what a speechSubtitleID names.
func parseSpeechSubtitleID(raw string) (item, version accounts.ID, language string, ok bool) {
	if !speechSubtitlePattern.MatchString(raw) {
		return item, version, "", false
	}
	item, errItem := accounts.ParseID(raw[:32])
	version, errVersion := accounts.ParseID(raw[32:64])
	return item, version, raw[64:], errItem == nil && errVersion == nil
}

// speechAllowed reports whether the caller may ask for subtitles made by
// speech recognition now.
func (h *Handler) speechAllowed(c caller) bool {
	return h.Speech != nil && c.APIKey == nil && h.Speech.Allowed(c.User)
}

// transcribable reports whether a version may have its audio read whole
// for speech recognition: one file, of a movie, a video or an episode,
// read without holding a source's connection; not a torrent's file, whose
// whole audio would be downloaded from its swarm.
func (h *Handler) transcribable(item library.Item, version library.Version) bool {
	return (item.Kind == library.KindMovie || item.Kind == library.KindVideo || item.Kind == library.KindEpisode) &&
		version.Torrent == nil && !version.HoldsConnection && version.Audio == nil && !h.Playback.ReadsInput(version)
}

// speechVersion is the version of a title a search names: the version an
// app opened as an item, else the first the user is offered (see
// firstWorkingVersion).
func (h *Handler) speechVersion(ctx context.Context, user accounts.User, item library.Item, opened accounts.ID) (library.Version, error) {
	wanted := opened
	if wanted == item.ID {
		wanted = h.firstWorkingVersion(ctx, user, item)
	}
	return h.Library.Version(ctx, user, item.ID, wanted)
}

// hasSubtitles reports whether a version lists a subtitle in language: a
// file of its title's, those of other versions made by speech recognition
// left out, one of its own, or a track of its file, as far as it was
// analyzed.
func (h *Handler) hasSubtitles(ctx context.Context, version library.Version, titles []library.ExternalSubtitle, language string) bool {
	same := func(file library.ExternalSubtitle) bool { return localization.SameLanguage(file.Language, language) }
	if slices.ContainsFunc(h.speechOf(version, titles), same) || slices.ContainsFunc(version.Subtitles, same) ||
		slices.ContainsFunc(h.Playback.TorrentSubtitles(ctx, version), same) {
		return true
	}
	analysis, known, _ := h.knownAnalysis(ctx, version)
	return known && slices.ContainsFunc(analysis.Streams, func(stream media.Stream) bool {
		return stream.Type == "subtitle" && localization.SameLanguage(stream.Language, language)
	})
}

// speaks reports whether a version may speak language, as far as it was
// analyzed: it has a length, and an audio track in that language or one
// that tells none.
func (h *Handler) speaks(ctx context.Context, version library.Version, language string) bool {
	analysis, known, _ := h.knownAnalysis(ctx, version)
	return !known || analysis.Duration > 0 && slices.ContainsFunc(analysis.Streams, func(stream media.Stream) bool {
		return stream.Type == "audio" && (localization.Undetermined(stream.Language) || localization.SameLanguage(stream.Language, language))
	})
}

// speechEntry is the search's entry for a subtitle by speech recognition
// of the version of item opened as opened, in language, given its title's
// files: false when the caller may not ask for one, the language is none,
// the version cannot be read for it, already has subtitles in it or may
// not speak it.
func (h *Handler) speechEntry(ctx context.Context, c caller, item library.Item, opened accounts.ID, titles []library.ExternalSubtitle,
	language string) (RemoteSubtitleInfo, bool) {
	code, ok := transcribe.Language(language)
	if !ok || !h.speechAllowed(c) {
		return RemoteSubtitleInfo{}, false
	}
	version, err := h.speechVersion(ctx, c.User, item, opened)
	if err != nil || !h.transcribable(item, version) || h.hasSubtitles(ctx, version, titles, code) || !h.speaks(ctx, version, code) {
		return RemoteSubtitleInfo{}, false
	}
	serverLanguage := h.Accounts.Settings().Language
	stream := playback.ExternalStreams([]playback.ExternalSubtitle{{Language: code, Title: library.SpeechTitle(serverLanguage),
		Codec: "subrip"}}, serverLanguage)[0]
	return RemoteSubtitleInfo{
		ThreeLetterISOLanguageName: stream.Language,
		Id:                         speechSubtitleID(item.ID, version.ID, code),
		ProviderName:               "Polyfin",
		Name:                       library.SpeechTitle(serverLanguage),
		Format:                     "srt",
		IsHashMatch:                true,
	}, true
}

// askSpeech asks for the subtitle a search's speech entry names, for the
// caller: 204 once asked, or when it is made or under way already. A
// caller without the permission is refused 403, as Jellyfin refuses
// downloads; a version the caller is not offered, or that cannot be read
// for it, is not found.
func (h *Handler) askSpeech(w http.ResponseWriter, r *http.Request, item library.Item, versionID accounts.ID, language string) {
	c := callerFrom(r.Context())
	if h.Speech == nil || !h.Speech.On() {
		notFoundProblem(w)
		return
	}
	if !h.speechAllowed(c) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	version, err := h.Library.Version(r.Context(), c.User, item.ID, versionID)
	if err != nil {
		h.browseError(w, r, err)
		return
	}
	if !h.transcribable(item, version) {
		notFoundProblem(w)
		return
	}
	if _, err := h.Speech.Ask(r.Context(), c.User, version, thumbnails.Title(item), language); err != nil {
		switch {
		case errors.Is(err, transcribe.ErrLanguage):
			notFoundProblem(w)
		case errors.Is(err, transcribe.ErrOff), errors.Is(err, transcribe.ErrNotAllowed):
			w.WriteHeader(http.StatusForbidden)
		default:
			h.browseError(w, r, err)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// speechFile serves, as SubRip, the subtitle a search's speech entry
// names once it is made; not found before, and for a caller who is not
// offered its version.
func (h *Handler) speechFile(w http.ResponseWriter, r *http.Request, itemID, versionID accounts.ID, language string) {
	user := callerFrom(r.Context()).User
	if h.Speech == nil {
		notFoundProblem(w)
		return
	}
	if _, err := h.Library.Version(r.Context(), user, itemID, versionID); err != nil {
		h.browseError(w, r, err)
		return
	}
	job, err := h.Speech.Find(r.Context(), versionID, language)
	if errors.Is(err, transcribe.ErrNotFound) || err == nil && job.State != transcribe.StateDone {
		notFoundProblem(w)
		return
	}
	var data []byte
	if err == nil {
		data, err = h.Library.SpeechSubtitleText(r.Context(), job.ID)
	}
	if err != nil {
		h.browseError(w, r, err)
		return
	}
	cues, err := subtitles.Parse(data)
	if err != nil {
		processingError(w, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/x-subrip")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(subtitles.SubRip(cues)))
}
