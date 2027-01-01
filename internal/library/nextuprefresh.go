package library

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// The refresh of Next Up works out, in the background, the rows a read
// did not (see nextup.go): those whose series' descriptions are not kept,
// whose episodes it reads from their addon then, and the rows due, whose
// series may have new episodes: it reads their episodes again from their
// addon when the description kept is older than nextUpFresh, and works
// them out again.
//
// A row is due nextUpSoon after it was worked out while its series is
// active, with an episode coming or one out within nextUpActive, and
// nextUpLate after otherwise; nextUpUnlisted after for a series no addon
// lists; up to a tenth sooner, at random, so that the rows worked out
// together, as after the upgrade, come due apart. Its requests to an
// addon go by a lane of their own to the addon's server (see
// pacing.lane): nextUpAtOnce at a time, within the server's window for
// descriptions (paceMetas), which the other requests to it count in, and
// none while the server's background requests pause after it refused one
// for its rate, as a rating lookup's (see lookUpTraits). After a pause
// or a temporary failure the refresh tries again nextUpRetry later.
// An IPTV source's series are read as opening them does, its provider
// asked for their details when they are due, nextUpAtOnce at a time for
// each source.
//
// A change of the addons that describe series, one added, removed,
// turned on or off, reordered or given other settings, marks stale the
// rows of the users it may change (see nextUpAddonsChanged).

const (
	// nextUpAtOnce is how many of the refresh's requests are under way to
	// a server, or an IPTV source, at once.
	nextUpAtOnce = 4
	// nextUpFetches bounds the series whose descriptions the refresh reads
	// at once, across servers.
	nextUpFetches = 8
	// nextUpBatch is how many rows a round of the refresh works out.
	nextUpBatch = 64
	// nextUpPoll is how long the refresh waits for rows once none is left.
	nextUpPoll = 5 * time.Second
	// nextUpFresh is the age past which the refresh reads a series'
	// description again.
	nextUpFresh = metaTTL
	// nextUpSoon, nextUpLate and nextUpUnlisted are how long after it was
	// worked out a row is due (see nextUpCheck); nextUpActive is how long
	// a series counts as active after an episode came out, and
	// nextUpRetry how long the refresh waits to try a row again whose
	// server paused or failed temporarily.
	nextUpSoon     = 12 * time.Hour
	nextUpLate     = 7 * 24 * time.Hour
	nextUpUnlisted = 24 * time.Hour
	nextUpActive   = 365 * 24 * time.Hour
	nextUpRetry    = 10 * time.Minute
)

// nextUpCheck is when a row worked out now is due (see the refresh
// above); listed tells whether its series' episodes were listed.
func nextUpCheck(n NextUpSeries, listed bool, now time.Time) time.Time {
	interval := nextUpLate
	switch {
	case !listed:
		interval = nextUpUnlisted
	case n.Coming != nil, len(n.Upcoming) > 0, n.Released != nil && now.Sub(*n.Released) < nextUpActive:
		interval = nextUpSoon
	}
	return now.Add(interval - rand.N(interval/10))
}

// nextUpRequest marks ctx as the refresh's, whose requests to an addon
// go by their lane (see the refresh above), and count for Health as the
// reads of series' episodes.
func nextUpRequest(ctx context.Context) context.Context {
	return context.WithValue(stremio.WithOrigin(ctx, stremio.OriginCatalogs), paceKey{}, paceMark{lookup: true})
}

// RefreshNextUp runs the refresh of Next Up until ctx ends: a round of
// UpdateNextUp after another while rows are left, then one every
// nextUpPoll.
func (s *Service) RefreshNextUp(ctx context.Context) {
	for {
		n, err := s.UpdateNextUp(ctx)
		if err != nil && ctx.Err() == nil {
			s.logger.Warn("Next Up could not be refreshed", "error", err)
		}
		wait := nextUpPoll
		if n > 0 && err == nil {
			wait = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// UpdateNextUp runs a round of the refresh of Next Up: it works out
// nextUpBatch stale rows at most, the latest watched first, skipping
// those tried lately. If none are left, it takes the longest due first.
// It returns how many rows it worked on.
func (s *Service) UpdateNextUp(ctx context.Context) (int, error) {
	if s.users == nil {
		return 0, nil
	}
	if err := s.nextUpAddonsChanged(ctx); err != nil {
		return 0, err
	}
	// One round trip even when idle. Each branch can use its own partial
	// index, and a pending change takes precedence over all routine checks.
	// The refresh recomputes the episode lists, so leave them in the database.
	result, err := s.db.Query(ctx, `WITH pending AS (
		SELECT user_id, series_id, stale, changes FROM next_up_series
		WHERE stale AND (check_at IS NULL OR check_at <= $1)
		ORDER BY watched_at DESC NULLS LAST LIMIT $2
	)
	SELECT * FROM pending
	UNION ALL
	(SELECT user_id, series_id, stale, changes FROM next_up_series
		WHERE NOT stale AND check_at <= $1 AND NOT EXISTS (SELECT FROM pending)
		ORDER BY check_at LIMIT $2)`, s.now(), nextUpBatch)
	if err != nil {
		return 0, err
	}
	var r nextUpRow
	var users []accounts.ID
	byUser := map[accounts.ID][]nextUpRow{}
	_, err = pgx.ForEachRow(result, []any{&r.user, &r.Series, &r.stale, &r.changes}, func() error {
		if _, seen := byUser[r.user]; !seen {
			users = append(users, r.user)
		}
		byUser[r.user] = append(byUser[r.user], r)
		return nil
	})
	if err != nil {
		return 0, err
	}
	var worked int
	var readErr error
	for _, id := range users {
		user, err := s.users(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				return worked, ctx.Err()
			}
			// A deleted account takes its rows along. On a read failure,
			// finish the other accounts but wait before taking this batch again.
			if !errors.Is(err, accounts.ErrNotFound) && readErr == nil {
				readErr = err
			}
			continue
		}
		if err := s.workOut(ctx, user, byUser[id], true); err != nil {
			return worked, err
		}
		worked += len(byUser[id])
	}
	return worked, readErr
}

// nextUpAddons is what the refresh of Next Up knows of the addons of each
// scope (see nextUpAddonsChanged): the count of the addons' changes it
// read them at, and a print of those of each scope, by owner.
type nextUpAddons struct {
	mu      sync.Mutex
	read    bool
	changes uint64
	prints  map[accounts.ID]uint64
}

// nextUpAddonsChanged marks stale the rows the addons' changes since the
// last round may change, the addons of a scope that describe series then
// being others, in another order or with other settings: every user's for
// the server's addons, their owner's for a user's own. The first round
// reads them only: the rows of the addons before were worked out already.
func (s *Service) nextUpAddonsChanged(ctx context.Context) error {
	a := &s.nextUpAddons
	a.mu.Lock()
	defer a.mu.Unlock()
	changes := s.addons.Changes()
	if a.read && changes == a.changes {
		return nil
	}
	scopes, err := s.addons.Scopes(ctx)
	if err != nil {
		return err
	}
	prints := make(map[accounts.ID]uint64, len(scopes))
	for owner, list := range scopes {
		if print := describersPrint(list); print != 0 {
			prints[owner] = print
		}
	}
	if a.read {
		var owners []accounts.ID
		for owner, print := range prints {
			if a.prints[owner] != print {
				owners = append(owners, owner)
			}
		}
		for owner := range a.prints {
			if _, ok := prints[owner]; !ok {
				owners = append(owners, owner)
			}
		}
		for _, owner := range owners {
			// A row worked out meanwhile, under the addons before, is
			// marked too, so that it is worked out again.
			sql := `UPDATE next_up_series SET stale = true, changes = changes + 1, check_at = NULL`
			args := []any{}
			if owner != (accounts.ID{}) {
				sql, args = sql+" WHERE user_id = $1", append(args, owner)
			}
			if _, err := s.db.Exec(ctx, sql, args...); err != nil {
				return err
			}
			if owner == (accounts.ID{}) {
				break
			}
		}
	}
	a.read, a.changes, a.prints = true, changes, prints
	return nil
}

// describersPrint is a print of what of a scope's addons, in order, tells
// which of them describe a series, and how: those serving descriptions
// (see describers), the others left out. It is 0 for a scope without any.
func describersPrint(list []addons.Addon) uint64 {
	h := fnv.New64a()
	serving := false
	for _, addon := range list {
		if !slices.ContainsFunc(addon.Manifest.Resources, func(r stremio.Resource) bool { return r.Name == "meta" }) {
			continue
		}
		serving = true
		_, _ = fmt.Fprintln(h, addon.ID, addon.Kind, addon.Enabled, addon.ManifestURL, addon.Language, addon.UsedBy,
			addon.Manifest.Types, addon.Manifest.IDPrefixes, addon.Manifest.Resources)
	}
	if !serving {
		return 0
	}
	return h.Sum64()
}

// nextUpFetchAll reads the descriptions of the series of rows from their
// addons, as the refresh does (see nextUpFetch), nextUpFetches at a time;
// a row not stale is due, and its description read again when the one
// kept is older than nextUpFresh. It returns the series to retry after
// a pause or temporary failure.
func (s *Service) nextUpFetchAll(ctx context.Context, v view, rows []nextUpRow) map[accounts.ID]bool {
	retry := make([]bool, len(rows))
	var g errgroup.Group
	g.SetLimit(nextUpFetches)
	for i, r := range rows {
		g.Go(func() error {
			retry[i] = !s.nextUpFetch(ctx, v, r.Series, !r.stale)
			return nil
		})
	}
	_ = g.Wait()
	result := map[accounts.ID]bool{}
	for i, r := range rows {
		if retry[i] {
			result[r.Series] = true
		}
	}
	return result
}

// nextUpFetch reads the description of a series from the first of its
// describers for v, in its lane (see the refresh above): when none is
// kept, or when fresh is set and the one kept is older than nextUpFresh.
// An IPTV source's series is read as opening it does; a local folder's
// is never read. It reports false to retry a temporary failure sooner
// than the next routine check, even when an older description is kept.
func (s *Service) nextUpFetch(ctx context.Context, v view, id accounts.ID, fresh bool) bool {
	r, err := s.load(ctx, id)
	if err != nil || r.Meta == nil || r.Kind != KindSeries && !r.shownTitle() {
		return true
	}
	candidates := describers(v, r, false)
	if len(candidates) == 0 {
		return true
	}
	first := candidates[0]
	switch {
	case first.addon.Local():
		return true
	case first.addon.IPTV():
		release, err := s.pace.lane(ctx, "iptv "+first.addon.ID.String(), laneNextUp, nextUpAtOnce)
		if err != nil {
			return true
		}
		defer release()
		// Not kept only: it opens the series (see describedSeries).
		_, _, _, _, _ = s.describedSeries(nextUpRequest(ctx), v, id)
		return true
	}
	// The addon whose description is kept, if any, is read again.
	by := first
	var at time.Time
	found := false
	for _, candidate := range candidates {
		if own(candidate.addon) {
			continue
		}
		key := metaKey{candidate.addon.ID, r.Meta.Type, r.Meta.ID}
		meta, ok := s.metas.Get(key)
		if !ok {
			meta, ok = s.loadMeta(ctx, candidate, key)
		}
		if ok {
			by, at, found = candidate, meta.at, true
			break
		}
	}
	if found && (!fresh || s.now().Sub(at) <= nextUpFresh) {
		return true
	}
	host := stremio.HostOf(by.addon.ManifestURL)
	if s.pace.refusing(host) {
		return false
	}
	release, err := s.pace.lane(ctx, host, laneNextUp, nextUpAtOnce)
	if err != nil {
		return !errors.Is(err, errLookupPaused)
	}
	defer release()
	request := nextUpRequest(ctx)
	if !found {
		_, _, _, _, retry := s.describeFrom(request, v, r, false, candidates)
		return !retry
	}
	key := metaKey{by.addon.ID, r.Meta.Type, r.Meta.ID}
	if _, err := s.shared(request, fmt.Sprintf("refresh meta %v", key), func(ctx context.Context) (any, error) {
		return s.fetchKeptMeta(ctx, by, key)
	}); err != nil {
		s.logger.Debug("Next Up could not read a series' description again", "addon", by.addon.LogName(), "error", err)
		return !temporaryDescriptionFailure(err) && !s.pace.refusing(host)
	}
	return true
}
