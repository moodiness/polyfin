package library

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

// WatchlistVersions lists the versions of a movie or an episode for the
// checks of the watchlists (see package watchlist), as Versions does, a
// list remembered while fresh included, but within the wait rules of the
// addons that list catalogs (see catalogWaits): an addon whose server asked
// to wait is not asked, and an addon that answers "too many requests"
// (429, or 503 with Retry-After) starts its server's wait, as a refused
// catalog page does, so that the checks that follow do not ask it either.
// They are background work, paced (see pacing): an addon whose server's
// background requests pause is not asked either, nor one that had nothing
// for the title lately (see nothingAnswer), whose answer counts again.
// Only the answers of the addons asked count: complete is false when an
// addon was not asked, failed, or answered only notices refusing the
// request for its rate (see limitedNotices), in which case versions are
// those of the others. Other notices alone, such as an addon's summary of
// the streams its own filters left out, are an answer with nothing to
// play, or the list it gave before when it has one (see
// rememberedAnswer). A movie waiting for its digital release has none,
// and its addons are not asked. For an episode, series identifies the
// series the viewer is checking. For a movie it is zero.
func (s *Service) WatchlistVersions(ctx context.Context, user accounts.User, id, series accounts.ID) (versions []Version, complete bool, err error) {
	return s.watchlistVersions(Background(ctx), user, id, series, nil)
}

// CatalogVersions uses the same visibility and refusal rules as
// WatchlistVersions. Only the stream requests of a page the viewer opened
// can use a third turn on an otherwise idle host. A preview may report a
// match while other sources are still answering. Returning true stops
// further previews. The final result always uses the normal source order.
func (s *Service) CatalogVersions(ctx context.Context, user accounts.User, id, series accounts.ID, preview func([]Version) bool) ([]Version, bool, error) {
	ctx = context.WithValue(stremio.InBackground(ctx), paceKey{}, paceMark{background: true, catalog: true})
	return s.watchlistVersions(ctx, user, id, series, preview)
}

func (s *Service) watchlistVersions(ctx context.Context, user accounts.User, id, series accounts.ID, preview func([]Version) bool) (versions []Version, complete bool, err error) {
	t, v, err := s.target(ctx, user, id)
	if err != nil {
		return nil, false, err
	}
	if t.kind != KindMovie && t.kind != KindEpisode {
		return nil, false, ErrNotFound
	}
	// Another description can claim the same video identifier (see
	// movedAway). Its streams cannot confirm this series either way.
	if series != (accounts.ID{}) && (t.holder == nil || t.holder.ID != series) {
		return nil, false, nil
	}
	if t.kind == KindMovie {
		if _, held, err := s.upcoming(ctx, v, id); err != nil || held {
			return nil, err == nil, err
		}
	}
	s.embed(ctx, v, &t, true)
	serving := s.streamServing(ctx, v, t)
	if len(t.embedded) > 0 {
		serving = slices.DeleteFunc(serving, func(source streamSource) bool { return source.addon.ID == t.embeddedBy.addon.ID })
	}
	if markOf(ctx).catalog {
		return s.catalogAnswers(ctx, t, serving, s.settings().TorrentsAllowed(user), preview)
	}
	complete = true
	// answered are the addons whose answers count; nothing those that
	// answered notices alone, with no list.
	answered, nothing := make([]bool, len(serving)), make([]bool, len(serving))
	var wg sync.WaitGroup
	for i, entry := range serving {
		if own(entry.addon) {
			answered[i] = true
			continue
		}
		host := stremio.HostOf(entry.addon.ManifestURL)
		if _, waits := s.catalogWaitLeft(host); waits || s.pace.paused(host) {
			// A wait affects the whole host. A fresh answer for another
			// title remains usable without making a request. Never count
			// a stale list as a new confirmation while the host is paused.
			_, answered[i], _ = s.streamListOf(ctx, entry.key())
			continue
		}
		wg.Go(func() {
			answered[i], nothing[i] = s.checkStreamList(ctx, entry)
		})
	}
	wg.Wait()
	var asked []streamSource
	for i, entry := range serving {
		switch {
		case nothing[i]:
		case answered[i]:
			asked = append(asked, entry)
		default:
			complete = false
		}
	}
	versions, unknown := s.listVersions(ctx, t, asked, knownOnly, s.settings().TorrentsAllowed(user))
	return versions, complete && len(unknown) == 0, ctx.Err()
}

// checkStreamList distinguishes a source with a list from an explicit
// negative answer without a list. A failed request confirms neither.
func (s *Service) checkStreamList(ctx context.Context, entry streamSource) (answered, nothing bool) {
	streams, err := s.streams(ctx, entry.installed, entry.contentType, entry.id)
	switch {
	case err == nil && len(streams) > 0 && !slices.ContainsFunc(streams, listable):
		// Notices alone, never stored.
		answered = !limitedNotices(streams)
		return answered, answered
	case err == nil:
		return true, false
	case errors.Is(err, errOnlyNotices):
		// A catalog needs a current confirmation before counting a file.
		_, refused := s.noticed.Get(entry.key())
		return !refused && !markOf(ctx).catalog, false
	case ctx.Err() == nil:
		s.catalogRefused(entry.addon.ManifestURL, err)
	}
	return false, false
}
