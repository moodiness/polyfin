package jellyfin

import (
	"context"
	"net/http"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localization"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/speech"
)

// Addons find subtitles for a title, not for the version played: Polyfin
// syncs them to the version once it knows when the version has speech,
// found in the background at the version's first play (see
// playback.Service.FindSpeech and SyncSubtitle).

// findSpeech has the speech of the version a playback started with found,
// for a movie or an episode, the titles addons offer subtitles for, when
// the settings sync them.
func (h *Handler) findSpeech(ctx context.Context, user accounts.User, item library.Item, mediaSource string) {
	if item.Kind != library.KindMovie && item.Kind != library.KindEpisode || !h.Accounts.Settings().SyncAddonSubtitles {
		return
	}
	if version, ok := h.startedVersion(ctx, user, item, mediaSource); ok {
		h.Playback.FindSpeech(version)
	}
}

// addonSubtitle reports whether a subtitle file is an addon's, which is
// synced: not one a user added, nor one beside a local file, which is
// that file's own.
func addonSubtitle(file library.ExternalSubtitle) bool {
	return !file.Uploaded && file.Format == ""
}

// syncedSubtitle is the text of a subtitle file served for a version: an
// addon's synced to the version, once its speech is known, the others as
// they are.
func (h *Handler) syncedSubtitle(ctx context.Context, version accounts.ID, file library.ExternalSubtitle, text subtitleText) subtitleText {
	if !addonSubtitle(file) {
		return text
	}
	timing, ok := h.Playback.SyncSubtitle(ctx, version, file.ID, text.cues)
	if !ok || !timing.Changes() {
		return text
	}
	return text.retimed(timing)
}

// markSubtitles ends the names of the addon subtitles synced to a version
// with "(synced)" in the server language, those its streams mark as best
// timed (see bestTimed) with "(best timed)", and those both with
// "(synced, best timed)" (see playback.MarkedTitle). files are the
// version's subtitle files, which streams list, and shown the stream the
// app shows, -1 for none. Once the version's speech is known, the
// subtitles not synced or measured yet are synced and measured first when
// their text is at hand: those read lately, and the one shown, read now.
func (h *Handler) markSubtitles(ctx context.Context, version accounts.ID, files versionSubtitles, streams []playback.MediaStream, shown int) {
	if !h.Accounts.Settings().SyncAddonSubtitles {
		return
	}
	// addonFile is the addon's file a stream is, if it is one.
	addonFile := func(stream playback.MediaStream) (library.ExternalSubtitle, bool) {
		var file library.ExternalSubtitle
		switch {
		case stream.Type != "Subtitle" || !stream.IsExternal || stream.CopyOf != nil:
			return file, false
		case stream.Later != nil:
			file = files.later[*stream.Later]
		default:
			file = files.front[stream.Index]
		}
		return file, addonSubtitle(file)
	}
	syncs := h.Playback.SubtitleSyncs(ctx, version)
	if _, known := h.Playback.Speech(ctx, version); known {
		for _, stream := range streams {
			file, ok := addonFile(stream)
			if kept, synced := syncs[file.ID]; !ok || synced && kept.Measured {
				continue
			}
			text, read := h.subtitleCache.Get(file.ID)
			if !read && stream.Index == shown {
				var err error
				text, err = h.subtitleFile(ctx, file)
				read = err == nil
			}
			if read {
				h.Playback.SyncSubtitle(ctx, version, file.ID, text.cues)
			}
		}
		syncs = h.Playback.SubtitleSyncs(ctx, version)
	}
	if len(syncs) == 0 {
		return
	}
	language := h.Accounts.Settings().Language
	for i := range streams {
		stream := &streams[i]
		file, ok := addonFile(*stream)
		if !ok {
			continue
		}
		kept, synced := syncs[file.ID]
		if changed := synced && kept.Timing.Changes(); changed || stream.BestTimed {
			stream.DisplayTitle = playback.MarkedTitle(stream.DisplayTitle, language, changed, stream.BestTimed)
		}
	}
}

// bestTimed are the addon subtitles of lists that fit their version best
// of their language, by the fits measured as they are timed to it (see
// playback.Service.SubtitleSyncs): per language, the one whose lines'
// time falls most on speech, the first of equals, when at least two of
// the language were judged and it fits clearly well (see speech.Fit.Clear).
// A subtitle of no stated language is ranked with none.
func bestTimed(syncs map[accounts.ID]playback.SubtitleSync, lists ...[]library.ExternalSubtitle) map[accounts.ID]bool {
	type ranking struct {
		best   accounts.ID
		fit    speech.Fit
		judged int
	}
	var languages map[string]*ranking
	for _, files := range lists {
		for _, file := range files {
			kept, ok := syncs[file.ID]
			if !ok || !kept.Judged || !addonSubtitle(file) || localization.Undetermined(file.Language) {
				continue
			}
			code := localization.LanguageCode(file.Language)
			r := languages[code]
			if r == nil {
				if languages == nil {
					languages = map[string]*ranking{}
				}
				r = &ranking{best: file.ID, fit: kept.Fit}
				languages[code] = r
			} else if kept.Fit.Share > r.fit.Share {
				r.best, r.fit = file.ID, kept.Fit
			}
			r.judged++
		}
	}
	var best map[accounts.ID]bool
	for _, r := range languages {
		if r.judged >= 2 && r.fit.Clear() {
			if best == nil {
				best = map[accounts.ID]bool{}
			}
			best[r.best] = true
		}
	}
	return best
}

// subtitleVersion is the version a subtitle URL names by its media
// source: one listed earlier by its own identifier, else, for a signed-in
// caller, the version the title's identifier stands for.
func (h *Handler) subtitleVersion(r *http.Request, item accounts.ID) (accounts.ID, bool) {
	if wanted, ok := parseGUID(r.PathValue("mediaSourceId")); ok {
		if owner, ok := h.Library.VersionOwner(wanted); ok && owner == item {
			return wanted, true
		}
	}
	version, ok := h.sourceVersion(r, item)
	return version.ID, ok
}
