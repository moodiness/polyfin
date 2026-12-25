package addons

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

// RemovalConfirmation is how long after RefreshSources first found the
// catalog of a library missing from its addon's manifest a later run must
// find it missing too for the library to be removed. It is shorter than
// the task's shortest interval, an hour, so that its next run confirms,
// and long enough that a run started by hand right after does not.
const RemovalConfirmation = 30 * time.Minute

// SourcesRefreshed counts what RefreshSources did with the addons: those
// whose manifest it stored, those it held while catalogs of their
// libraries were missing, those it could not read or that answered as
// another kind of addon, and those skipped by permissions, a concurrent
// change or a host asking to wait.
type SourcesRefreshed struct {
	Refreshed, Held, Failed, Skipped int
}

// RefreshSources downloads again the manifest of every Stremio and Eclipse
// addon, shared and personal, as its Refresh button does. Libraries
// follow renamed catalogs. The server's addons and the
// administrators' own are read as an administrator's Refresh reads them,
// a member's own confined to public addresses, as their own Refresh is.
// The addons of a user who may not refresh them, as their own addons are
// off for them or kept from them by parental control or blocked genres,
// are skipped.
//
// Unlike Refresh, one look removes no library: a manifest that no longer
// lists the catalog of a library, not renamed, is held, nothing of it
// stored, until a run at least RemovalConfirmation after the first that
// found that catalog missing finds it missing still (see holdRemovals).
// An addon that cannot be read, or answers as another kind, is left as it
// is and logged; the run goes on with the next. Only ctx ending, or the
// addons not being listed, ends it with an error.
func (s *Store) RefreshSources(ctx context.Context, users []accounts.User, settings accounts.Settings, logger *slog.Logger) (SourcesRefreshed, error) {
	ctx = stremio.WithOrigin(ctx, stremio.OriginRefresh)
	type source struct {
		scope    Scope
		addon    Addon
		confined bool
	}
	var done SourcesRefreshed
	byHost := map[string][]source{}
	var hosts []string
	scopes, err := s.Scopes(ctx)
	if err != nil {
		return done, err
	}
	add := func(scope Scope, confined, refused bool) {
		for _, addon := range scopes[ownerOf(scope)] {
			switch {
			case !addon.Stremio() && !addon.Eclipse():
			case refused:
				done.Skipped++
			default:
				host := stremio.HostOf(addon.ManifestURL)
				if _, seen := byHost[host]; !seen {
					hosts = append(hosts, host)
				}
				byHost[host] = append(byHost[host], source{scope, addon, confined})
			}
		}
	}
	add(Shared(), false, false)
	for _, user := range users {
		refused := !settings.PersonalAddonsAllowed(user) || user.Restricted()
		add(Personal(user.ID), !user.IsAdministrator, refused)
	}
	// One worker per active host. Keep each host's installation order
	// and leave room for other hosts while one is slow.
	var mu sync.Mutex
	record := func(src source, changes CatalogChanges, err error) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case errors.Is(err, errSuperseded):
			done.Skipped++
		case errors.Is(err, ErrNotFound):
			// Removed since it was listed.
		case err != nil:
			done.Failed++
			logger.Warn("An addon's manifest could not be downloaded again: the addon is left as it is", "addon", src.addon.LogName(),
				"error", err)
		case len(changes.Held) > 0:
			done.Held++
			logger.Info("An addon's manifest no longer lists the catalogs of libraries: it is not stored until a later run finds them missing too",
				"addon", src.addon.LogName(), "libraries", libraryNames(changes.Held), "confirm_after", RemovalConfirmation)
		default:
			done.Refreshed++
			if len(changes.Followed) > 0 || len(changes.Removed) > 0 {
				logger.Info("An addon's manifest downloaded again changed its libraries", "addon", src.addon.LogName(),
					"followed", libraryNames(changes.Followed), "removed", libraryNames(changes.Removed))
			}
		}
	}
	var group errgroup.Group
	group.SetLimit(3)
	for _, host := range hosts {
		if ctx.Err() != nil {
			break
		}
		group.Go(func() error {
			for i, src := range byHost[host] {
				if err := ctx.Err(); err != nil {
					return err
				}
				// An addon replaced while queued may now belong to another
				// host. Never send a request to the old address.
				addon, err := s.InScope(ctx, src.scope, src.addon.ID)
				var changes CatalogChanges
				if err == nil && !addon.sameManifest(src.addon) {
					err = errSuperseded
				}
				if err == nil {
					_, changes, err = s.refresh(ctx, src.scope, addon, src.confined, RemovalConfirmation)
				}
				if err != nil && ctx.Err() != nil {
					return ctx.Err()
				}
				record(src, changes, err)
				if wait, _ := stremio.RetryAfter(err); wait > 0 || stremio.StatusOf(err) == http.StatusTooManyRequests {
					// Defer the rest of this host to the next run. Do not
					// keep a worker asleep or mark these addons as failed.
					mu.Lock()
					done.Skipped += len(byHost[host]) - i - 1
					mu.Unlock()
					break
				}
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return done, err
	}
	return done, ctx.Err()
}

// libraryNames lists the names of libraries, for the log.
func libraryNames(libraries []ChangedLibrary) []string {
	names := make([]string, len(libraries))
	for i, library := range libraries {
		names[i] = library.Name
	}
	return names
}

// holdRemovals returns, in tx, the libraries manifest would remove, those
// of the catalogs of addon, as it was before manifest, that it no longer
// lists and does not rename, while one of them was first found missing
// less than confirmAfter ago: the manifest is then held, nothing of it
// stored. It notes when each is first found missing, and forgets those
// found again. Nil lets the manifest be stored, removing those confirmed.
func holdRemovals(ctx context.Context, tx pgx.Tx, addon Addon, manifest stremio.Manifest, renames []Rename,
	confirmAfter time.Duration) ([]ChangedLibrary, error) {
	gone, err := goneLibraries(ctx, tx, addon, manifest)
	if err != nil {
		return nil, err
	}
	gone = slices.DeleteFunc(gone, func(l ChangedLibrary) bool {
		return slices.ContainsFunc(renames, func(r Rename) bool { return r.CatalogType == l.CatalogType && r.From == l.CatalogID })
	})
	if len(gone) == 0 {
		return nil, nil
	}
	types, ids := make([]string, len(gone)), make([]string, len(gone))
	for i, library := range gone {
		types[i], ids[i] = library.CatalogType, library.CatalogID
	}
	if _, err := tx.Exec(ctx, `DELETE FROM missing_catalogs m WHERE m.addon_id = $1 AND NOT EXISTS (
			SELECT FROM unnest($2::text[], $3::text[]) g (catalog_type, catalog_id) WHERE g.catalog_type = m.catalog_type AND g.catalog_id = m.catalog_id)`,
		addon.ID, types, ids); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO missing_catalogs (addon_id, catalog_type, catalog_id)
			SELECT $1, catalog_type, catalog_id FROM unnest($2::text[], $3::text[]) g (catalog_type, catalog_id) ON CONFLICT DO NOTHING`,
		addon.ID, types, ids); err != nil {
		return nil, err
	}
	var recent bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM missing_catalogs WHERE addon_id = $1 AND since > now() - make_interval(secs => $2))",
		addon.ID, confirmAfter.Seconds()).Scan(&recent); err != nil {
		return nil, err
	}
	if !recent {
		return nil, nil
	}
	return gone, nil
}
