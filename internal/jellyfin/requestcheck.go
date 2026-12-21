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
	match := versionMatch{want: m, original: localization.LanguageCode(item.Language), history: h.sourceHistory(user.ID, h.userRules(user))}
	// A slow provider must not hold up the form or block the whole pass.
	work, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	episodes := make(map[int]accounts.ID)
	if series {
		list, err := h.Library.Episodes(work, user, id, nil)
		if err != nil {
			return title, result, ctx.Err()
		}
		for _, e := range list {
			if e.ParentIndexNumber == m.Season && e.IndexNumber >= m.First && e.IndexNumber <= m.Last && e.Available && !hidden.Hides(e) {
				episodes[e.IndexNumber] = e.ID
			}
		}
	} else if item.PremiereDate == nil || !item.PremiereDate.After(h.now()) {
		episodes[0] = id
	}
	result.State = accounts.RequestAvailable
	for number := m.First; number <= m.Last; number++ {
		found := watchlist.Missing
		if target, ok := episodes[number]; ok {
			if work.Err() != nil {
				found = watchlist.Unknown
			} else {
				found, err = h.findVersions(work, user, target, &match)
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
	original string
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
	switch m.want.Language {
	case "VF", "VFF", "VFQ":
		if len(f.languages) == 0 {
			return watchlist.Unknown
		}
		if !slices.Contains(f.languages, "fre") {
			return watchlist.Missing
		}
		if m.want.Language != "VF" {
			region := "fr-FR"
			if m.want.Language == "VFQ" {
				region = "fr-CA"
			}
			if !slices.Contains(f.variants, region) {
				if slices.Contains(f.variants, "fre") {
					return watchlist.Unknown
				}
				return watchlist.Missing
			}
		}
	case "VOSTFR":
		if state := m.subtitled(v, f, known); state != watchlist.Available {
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

func (m versionMatch) subtitled(v library.Version, f versionFacts, known []media.Analysis) watchlist.Found {
	originalKnown := !localization.Undetermined(m.original)
	if originalKnown && len(f.languages) > 0 && !slices.Contains(f.languages, m.original) {
		return watchlist.Missing
	}
	if v.Labels.VOSTFR && len(known) == 0 {
		return watchlist.Available
	}
	if !originalKnown || len(f.languages) == 0 {
		return watchlist.Unknown
	}
	french := func(lang string, forced bool) bool { return !forced && localization.LanguageCode(lang) == "fre" }
	for _, sub := range v.Subtitles {
		if french(sub.Language, sub.Forced) {
			return watchlist.Available
		}
	}
	if len(known) == 0 {
		return watchlist.Unknown
	}
	for _, track := range known[0].Streams {
		if track.Type == "subtitle" && french(track.Language, track.Forced) {
			return watchlist.Available
		}
	}
	return watchlist.Missing
}
