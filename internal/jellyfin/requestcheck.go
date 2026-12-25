package jellyfin

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localization"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/plays"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/watchlist"
)

// FindRequest checks the exact catalog entry chosen by this viewer. A title
// with an inaccessible ID gets the same answer as one that doesn't exist.
func (h *Handler) FindRequest(ctx context.Context, user accounts.User, m accounts.RequestMatch) (accounts.RequestTitle, accounts.RequestCheck, error) {
	return h.findRequest(ctx, user, m, 10*time.Second)
}

// RecheckRequest gives each episode the time a single movie would get.
// With a fixed deadline for the whole season, later episodes might never
// be reached when fresh results are needed from a slow provider.
func (h *Handler) RecheckRequest(ctx context.Context, user accounts.User, m accounts.RequestMatch) (accounts.RequestTitle, accounts.RequestCheck, error) {
	return h.findRequest(ctx, user, m, time.Duration(m.Last-m.First+1)*10*time.Second)
}

func (h *Handler) findRequest(ctx context.Context, user accounts.User, m accounts.RequestMatch, timeout time.Duration) (accounts.RequestTitle, accounts.RequestCheck, error) {
	var title accounts.RequestTitle
	result := accounts.RequestCheck{State: accounts.RequestUnknown}
	id, err := accounts.ParseID(m.ItemID)
	if err != nil || user.Refused(h.now()) {
		return title, result, accounts.ErrInvalidRequest
	}
	ctx = library.PerRequest(library.Background(stremio.WithOrigin(ctx, stremio.OriginWatchlists)))
	item, err := h.Library.Item(ctx, user, id)
	if errors.Is(err, library.ErrNotFound) {
		return title, result, accounts.ErrInvalidRequest
	}
	if err != nil {
		return title, result, err
	}
	hidden, err := h.Library.HiddenTitles(ctx, user)
	if err != nil {
		return title, result, err
	}
	movie := item.Kind == library.KindMovie && m.First == 0
	series := item.Kind == library.KindSeries && m.First > 0
	if hidden.Hides(item) || !movie && !series {
		return title, result, accounts.ErrInvalidRequest
	}
	title = accounts.RequestTitle{Title: item.Name, Kind: string(item.Kind), Year: item.ProductionYear}
	if title.Year < 1870 || title.Year > 2200 {
		title.Year = 0
	}
	match := versionMatch{want: m, history: h.sourceHistory(user.ID, h.userRules(user))}
	if m.AudioLanguage == "original" {
		match.original = slices.DeleteFunc(localization.LanguageCodes(item.Language), func(code string) bool { return !accounts.FilterLanguage(code) })
	}
	// A slow provider must not hold up the form or block the whole pass.
	work, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	episodes := make(map[int]accounts.ID)
	var seriesID accounts.ID
	if series {
		seriesID = id
		list, err := h.Library.Episodes(work, user, id, nil)
		if err != nil {
			return title, result, ctx.Err()
		}
		for _, e := range list {
			if e.ParentIndexNumber == m.Season && e.IndexNumber >= m.First && e.IndexNumber <= m.Last && e.Available && !hidden.Hides(e) {
				if other, ok := episodes[e.IndexNumber]; ok && other != e.ID {
					// Conflicting catalog entries cannot confirm a request.
					episodes[e.IndexNumber] = accounts.ID{}
				} else {
					episodes[e.IndexNumber] = e.ID
				}
			}
		}
	} else if item.PremiereDate == nil || !item.PremiereDate.After(h.now()) {
		episodes[0] = id
	}
	result.State = accounts.RequestAvailable
	for number := m.First; number <= m.Last; number++ {
		found := watchlist.Missing
		if target, ok := episodes[number]; ok {
			if work.Err() != nil || target == (accounts.ID{}) {
				found = watchlist.Unknown
			} else {
				found, err = h.findVersions(work, user, target, seriesID, &match, nil)
				if err != nil {
					found = watchlist.Unknown
				}
			}
		}
		if found == watchlist.Available {
			continue
		}
		if number > 0 {
			result.Waiting = append(result.Waiting, number)
		}
		if found == watchlist.Unknown || found == watchlist.Unseen {
			result.State = accounts.RequestUnknown
		} else if result.State != accounts.RequestUnknown {
			result.State = accounts.RequestMissing
		}
	}
	return title, result, ctx.Err()
}

type versionMatch struct {
	want     accounts.RequestMatch
	original []string
	history  map[plays.SourceKey]plays.SourceStats
}

// A single, permitted version must meet all the conditions. Never combine
// an audio track from one file with video or subtitles from another.
func (m versionMatch) version(v library.Version, f versionFacts, known []media.Analysis) watchlist.Found {
	if v.Cached != nil && !*v.Cached {
		return watchlist.Missing
	}
	if m.want.MinHeight > 0 && f.height == 0 || m.want.HDR && f.hdr == library.UnknownRange {
		return watchlist.Unknown
	}
	if f.height < m.want.MinHeight || m.want.HDR && f.hdr != library.HighRange {
		return watchlist.Missing
	}
	if m.want.AudioLanguage != "" {
		if state := m.audio(v, f, len(known) > 0); state != watchlist.Available {
			return state
		}
	}
	if m.want.SubtitleLanguage != "" {
		if state := m.subtitled(v, known); state != watchlist.Available {
			return state
		}
	}
	// Use only opt-in source history. Slow starts alone don't mean the
	// title is missing. Repeated failures warrant waiting for another source.
	if len(m.history) > 0 && reliabilityReason(m.history[sourceKey(v)], f.bitrate) == "failures" {
		return watchlist.Unknown
	}
	return watchlist.Available
}

// A release can explicitly advertise an original soundtrack even if
// the catalog does not say which language it is. Actual tracks take
// precedence, and a generic language tag cannot confirm a regional dub.
func (m versionMatch) audio(v library.Version, f versionFacts, analyzed bool) watchlist.Found {
	want := m.want.AudioLanguage
	uncertain := len(f.languages) == 0 || f.multi || slices.ContainsFunc(f.languages, func(code string) bool { return !accounts.FilterLanguage(code) })
	if want == "original" {
		if !analyzed && v.Labels.OriginalAudio && (len(f.languages) == 0 || len(m.original) == 0) {
			return watchlist.Available
		}
		if slices.ContainsFunc(m.original, func(code string) bool { return slices.Contains(f.languages, code) }) {
			return watchlist.Available
		}
		if len(m.original) == 0 || uncertain {
			return watchlist.Unknown
		}
		return watchlist.Missing
	}
	code := localization.LanguageCode(want)
	if !slices.Contains(f.languages, code) {
		if uncertain {
			return watchlist.Unknown
		}
		return watchlist.Missing
	}
	if localization.AudioVariantOffered(want) && !slices.Contains(f.variants, want) {
		if slices.Contains(f.variants, code) || f.multi {
			return watchlist.Unknown
		}
		return watchlist.Missing
	}
	return watchlist.Available
}

func (m versionMatch) subtitled(v library.Version, known []media.Analysis) watchlist.Found {
	code := localization.LanguageCode(m.want.SubtitleLanguage)
	for _, sub := range v.Subtitles {
		if !sub.Forced && localization.LanguageCode(sub.Language) == code {
			return watchlist.Available
		}
	}
	if len(known) == 0 {
		if slices.Contains(v.Labels.SubtitleLanguages, code) {
			return watchlist.Available
		}
		return watchlist.Unknown
	}
	state := watchlist.Missing
	for _, track := range known[0].Streams {
		if track.Type != "subtitle" || track.Forced {
			continue
		}
		if localization.LanguageCode(track.Language) == code {
			return watchlist.Available
		}
		if localization.Undetermined(track.Language) {
			state = watchlist.Unknown
		}
	}
	return state
}
