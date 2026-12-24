package jellyfin

import (
	"context"
	"errors"
	"slices"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/watchlist"
)

// FindWatchlistVersions checks a title of user's watchlist for versions,
// for the watchlist checks (see watchlist.Checker). A title the user may
// not see, by parental control, blocked genres, the libraries hidden from
// them or their hidden titles, is watchlist.Unseen: no addon is asked. A
// movie whose release date is to come, a series none of whose regular
// episodes is out, and an episode not out yet are watchlist.Unreleased.
// Otherwise the movie or the episode, or the series' first regular
// episode out, is asked of the user's stream addons, torrents' files
// included for a user who may play them (see library.WatchlistVersions):
// it is available when one of its versions is neither hidden by the
// version rules or the user's version filters nor taller than the user's
// quality group. Playback still
// offers these versions when no other is left, but a title found only in
// them is not told of as available: they are what the user chose not to
// be offered. It is background work, whose requests to addons are paced
// (see library.Background), and builds the user's view once for its reads
// of the library (see library.PerRequest).
func (h *Handler) FindWatchlistVersions(ctx context.Context, user accounts.User, title accounts.ID) (watchlist.Found, error) {
	ctx = library.PerRequest(library.Background(stremio.WithOrigin(ctx, stremio.OriginWatchlists)))
	item, err := h.Library.Item(ctx, user, title)
	if errors.Is(err, library.ErrNotFound) {
		return watchlist.Unseen, nil
	}
	if err != nil {
		return watchlist.Unknown, err
	}
	hidden, err := h.Library.HiddenTitles(ctx, user)
	if err != nil {
		return watchlist.Unknown, err
	}
	if hidden.Hides(item) {
		return watchlist.Unseen, nil
	}
	asked := title
	switch item.Kind {
	case library.KindMovie:
		if item.PremiereDate != nil && item.PremiereDate.After(h.now()) {
			return watchlist.Unreleased, nil
		}
	case library.KindEpisode:
		if !item.Available {
			return watchlist.Unreleased, nil
		}
	case library.KindSeries:
		episodes, err := h.Library.Episodes(ctx, user, title, nil)
		if err != nil {
			return watchlist.Unknown, err
		}
		i := slices.IndexFunc(episodes, func(e library.Item) bool { return e.ParentIndexNumber > 0 && e.Available })
		if i < 0 {
			return watchlist.Unreleased, nil
		}
		asked = episodes[i].ID
	default:
		return watchlist.Unseen, nil
	}
	return h.findVersions(ctx, user, asked, nil, nil)
}

// A request applies its extra conditions to each version that survives
// the same visibility, filter and quality checks as the watchlist.
func (h *Handler) findVersions(ctx context.Context, user accounts.User, asked accounts.ID, match *versionMatch, catalog *catalogCheck) (watchlist.Found, error) {
	list := h.Library.WatchlistVersions
	if catalog != nil {
		list = h.Library.CatalogVersions
	}
	versions, complete, err := list(ctx, user, asked)
	if errors.Is(err, library.ErrNotFound) {
		return watchlist.Unseen, nil
	}
	if err != nil {
		return watchlist.Unknown, err
	}
	rules := h.userRules(user)
	if catalog != nil && len(versions) > 1 {
		ids := make([]accounts.ID, len(versions))
		for i, v := range versions {
			ids[i] = v.ID
		}
		ctx = h.Playback.AnalyzedAhead(ctx, ids)
	}
	for _, v := range versions {
		if ctx.Err() != nil {
			complete = false
			break
		}
		// OtherTitle already accounts for season packs, numbering overrides
		// on local files and remakes. Enforce it even without hide rules.
		if elsewhere(v) {
			complete = false
			if catalog != nil {
				catalog.title.Numbering = true
			}
			continue
		}
		if catalog != nil && h.Playback.Failed(v.ID) && !h.didNotStart(v) {
			complete = false
			continue
		}
		known, analyzed := h.versionEvidence(ctx, v)
		facts := factsFromAnalyses(v, known)
		if rules.hides() && rules.hidden(v, facts) || rules.filters.hidden(v, facts) || !user.FitsGroup(facts.height) {
			continue
		}
		if match == nil {
			return watchlist.Available, nil
		}
		switch match.version(v, facts, known) {
		case watchlist.Available:
			if catalog == nil {
				return watchlist.Available, nil
			}
			catalog.add(v, facts, analyzed)
		case watchlist.Unknown:
			complete = false
		}
	}
	if catalog != nil && len(catalog.title.Versions) != 0 {
		return watchlist.Available, nil
	}
	if !complete {
		return watchlist.Unknown, nil
	}
	return watchlist.Missing, nil
}
