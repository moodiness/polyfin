package library

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/xmltv"
)

// Errors of guide mapping.
var (
	ErrInvalidMode    = errors.New("unknown mapping mode")
	ErrInvalidMapping = errors.New("the catalog's guides do not have this guide channel")
	// errChannelsUnreachable is a catalog whose channels could not be
	// listed to map them.
	errChannelsUnreachable = errors.New("the catalog's channels could not be listed")
)

// Automatic mapping modes: AutomapUnmapped maps only the channels without
// a mapping, AutomapRemap every channel, dropping manual mappings; the
// automatic one, after every download, recomputes every mapping but the
// manual ones.
const (
	AutomapUnmapped  = "unmapped"
	AutomapRemap     = "remap"
	automapAutomatic = "automatic"
)

// AutomapResult counts a catalog's channels, those mapped after mapping,
// and those whose mapping changed.
type AutomapResult struct {
	Channels, Mapped, Changed int
}

// catalogChannels lists a live TV catalog's channels, and whether they
// are all it lists: an IPTV source's whole line-up, or what a Stremio
// catalog lists now, by section for one too large to be read whole (see
// livesections.go), which may lack the sections that could not be read.
func (s *Service) catalogChannels(ctx context.Context, c addons.LiveCatalog) ([]stremio.Meta, bool, error) {
	if c.Addon.IPTV() {
		if s.iptv == nil {
			return nil, true, nil
		}
		metas, err := s.iptv.MappingChannels(ctx, c.Addon.ID)
		return metas, err == nil, err
	}
	settings := s.settings()
	v := view{deadline: s.now(), lookups: new(atomic.Int32), held: new(atomic.Bool),
		catalogLimit: settings.CatalogLimit, channelLimit: settings.ChannelLimit, country: settings.RatingCountry}
	src := source{addon: installed{addon: c.Addon, confined: c.Confined, shared: c.Scope.Owner == nil, owner: ownerOf(c.Scope)}, catalog: c.Catalog,
		snapshot: keptOnly(ctx)}
	metas, complete, err := s.liveChannels(ctx, v, src)
	if err != nil {
		return nil, false, err
	}
	seen := map[string]bool{}
	return slices.DeleteFunc(metas, func(m stremio.Meta) bool {
		duplicate := m.ID == "" || seen[m.ID]
		seen[m.ID] = true
		return duplicate
	}), complete, nil
}

// The addon can rename a station without changing its ID. The order of
// the channels does not affect matching. Both whole and section reads
// keep the first occurrence of each ID.
func guideLineupPrint(metas []stremio.Meta) uint64 {
	var print uint64
	for i := range metas {
		if m := &metas[i]; m.ID != "" {
			print += maphash.Comparable(printSeed, [2]string{m.ID, m.Name})
		}
	}
	return print
}

// Unlike an IPTV line-up, an addon's list can change between guide
// downloads. Check the IDs and names before the viewer's channel rules
// apply. When they differ, read the current kept pages without viewer
// filters. A slow reader may still see the list before a refresh.
func (s *Service) checkGuideLineup(ctx context.Context, src source, metas []stremio.Meta) {
	key := addons.LibraryKey{AddonID: src.addon.addon.ID, CatalogType: src.catalog.Type, CatalogID: src.catalog.ID}
	if last, ok := s.guideLineups.Get(key); ok && last == guideLineupPrint(metas) {
		return
	}
	_, err := s.shared(ctx, fmt.Sprintf("guide lineup %v", key), func(ctx context.Context) (any, error) {
		scope := addons.Shared()
		if !src.addon.shared {
			scope = addons.Personal(src.addon.owner)
		}
		c, err := s.addons.LiveCatalogOf(ctx, scope, key)
		if err != nil || len(c.Guides) == 0 || !c.Addon.Enabled {
			return nil, err
		}
		current, complete, err := s.catalogChannels(withKeptOnly(ctx), c)
		if err != nil || !complete || len(current) == 0 {
			return nil, err
		}
		if last, ok := s.guideLineups.Get(key); ok && last == guideLineupPrint(current) {
			return nil, nil
		}
		// The old XMLTV ID may still exist but belong to another station.
		// Check existing automatic matches too, keeping manual choices.
		return s.mapChannels(ctx, c, mappingPlan{mode: automapAutomatic}, current, true)
	})
	if err != nil && ctx.Err() == nil && !errors.Is(err, errNotKept) {
		s.logger.Warn("The guide could not follow a live TV catalog's channels", "catalog", src.catalog.ID, "error", err)
	}
}

type guideMap struct {
	guide  *accounts.ID
	xmltv  *string
	manual bool
}

func (s *Service) catalogMaps(ctx context.Context, key addons.LibraryKey) (map[accounts.ID]guideMap, error) {
	return scanGuideMaps(s.db.Query(ctx, `SELECT channel_id, guide_id, xmltv_id, manual FROM live_guide_maps
		WHERE addon_id = $1 AND catalog_type = $2 AND catalog_id = $3`, key.AddonID, key.CatalogType, key.CatalogID))
}

func scanGuideMaps(rows pgx.Rows, err error) (map[accounts.ID]guideMap, error) {
	if err != nil {
		return nil, err
	}
	maps := map[accounts.ID]guideMap{}
	var id accounts.ID
	var m guideMap
	_, err = pgx.ForEachRow(rows, []any{&id, &m.guide, &m.xmltv, &m.manual}, func() error { maps[id] = m; return nil })
	return maps, err
}

type guideUpdater interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// useAvailableGuide switches exhausted automatic mappings to the first
// guide in the same catalog airing that exact XMLTV channel. A gap
// before a future programme is not the end of a schedule. Check once
// per guide channel, even if several streams share it. A later automap
// restores the preferred guide when it has programmes again. Replacing
// a guide used for Replay would also replace the viewer's archive. Return
// only guides that gained channels, to check their refresh times.
func useAvailableGuide(ctx context.Context, db guideUpdater, c addons.LiveCatalog, now time.Time) ([]accounts.ID, error) {
	if len(c.Guides) < 2 {
		return nil, nil
	}
	// Keep the channel IDs together through the guide lookup, then update
	// by the full mapping key. Joining on the XMLTV ID alone can compare
	// every mapping with every expired channel on a fresh catalog.
	// Read each station's schedule backwards through the starts_at index.
	// One future or ongoing programme is enough. An earlier programme can
	// still be on air after a later, shorter one has ended.
	var guides []accounts.ID
	err := db.QueryRow(ctx, `WITH mapped AS (
			SELECT m.guide_id, m.xmltv_id, g.generation, array_agg(m.channel_id) AS channels FROM live_guide_maps m
			JOIN live_guides g ON g.id = m.guide_id
			WHERE m.addon_id = $1 AND m.catalog_type = $2 AND m.catalog_id = $3 AND NOT m.manual
			GROUP BY m.guide_id, m.xmltv_id, g.generation
		), expired AS MATERIALIZED (
			SELECT * FROM mapped m WHERE (SELECT p.ends_at FROM live_guide_programmes p
				WHERE p.guide_id = m.guide_id AND p.generation = m.generation AND p.xmltv_id = m.xmltv_id AND p.ends_at > $4
				ORDER BY p.starts_at DESC LIMIT 1) IS NULL
		), replacements AS MATERIALIZED (
			SELECT e.guide_id, e.xmltv_id, unnest(e.channels) AS channel_id, replacement.* FROM expired e
			CROSS JOIN LATERAL (
				SELECT g.id, g.addon_id, g.catalog_type, g.catalog_id FROM live_guides g
				WHERE g.addon_id = $1 AND g.catalog_type = $2 AND g.catalog_id = $3 AND g.id <> e.guide_id
				AND EXISTS (SELECT FROM live_guide_programmes p WHERE p.guide_id = g.id AND p.generation = g.generation
					AND p.xmltv_id = e.xmltv_id AND p.starts_at <= $4 AND p.ends_at > $4)
				ORDER BY g.position LIMIT 1
			) replacement
		), changed AS (
			UPDATE live_guide_maps m SET guide_id = r.id FROM replacements r
			WHERE m.addon_id = r.addon_id AND m.catalog_type = r.catalog_type AND m.catalog_id = r.catalog_id
				AND m.channel_id = r.channel_id AND m.guide_id = r.guide_id AND m.xmltv_id = r.xmltv_id AND NOT m.manual
				AND NOT `+iptv.MappedArchiveSQL+`
			RETURNING m.guide_id
		)
		SELECT array_agg(DISTINCT guide_id) FROM changed`, c.Key.AddonID, c.Key.CatalogType, c.Key.CatalogID, now).Scan(&guides)
	return guides, err
}

type mappingPlan struct {
	mode       string
	only       map[accounts.ID]bool // nil for the entire catalog
	downloaded []accounts.ID        // check these schedules even if no mappings change
}

// automap maps a catalog's channels to the channels of its guides (see xmltv.Matcher).
func (s *Service) automap(ctx context.Context, c addons.LiveCatalog, plan mappingPlan) (AutomapResult, error) {
	metas, complete, err := s.catalogChannels(ctx, c)
	if err != nil {
		if ctx.Err() != nil {
			return AutomapResult{}, ctx.Err()
		}
		var pgErr interface{ SQLState() string }
		if errors.As(err, &pgErr) {
			return AutomapResult{}, err
		}
		if ctx.Value(guideRetryKey{}) != nil {
			// The catalog already has a warning. A continued outage is
			// expected, unlike a database error or cancellation.
			return AutomapResult{}, nil
		}
		s.logger.Warn("A live TV catalog could not be listed to map its guides", "catalog", c.Catalog.ID, "error", err)
		return AutomapResult{}, errChannelsUnreachable
	}
	if ctx.Value(guideRetryKey{}) != nil {
		// A scheduled retry must leave existing matches alone until
		// every section returns. A newer download or edit wins.
		if !complete || len(metas) == 0 {
			return AutomapResult{}, nil
		}
		current, err := s.addons.LiveCatalogOf(ctx, c.Scope, c.Key)
		if err != nil || !current.Addon.Enabled || !current.Addon.RefreshedAt.Equal(c.Addon.RefreshedAt) ||
			current.Addon.ManifestURL != c.Addon.ManifestURL || !slices.EqualFunc(current.Guides, c.Guides, func(a, b addons.Guide) bool {
			return a.ID == b.ID && a.Generation == b.Generation && a.Error == b.Error
		}) {
			return AutomapResult{}, err
		}
	}
	return s.mapChannels(ctx, c, plan, metas, complete)
}

// A section may have been absent when a guide changed its XMLTV IDs.
// Check the saved generation, even if the latest download succeeded or
// a later failure replaced the warning. Manual choices always stand.
func (s *Service) missingGuideIDs(ctx context.Context, key addons.LibraryKey) (map[accounts.ID]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT m.channel_id FROM live_guide_maps m
		JOIN live_guides g ON g.id = m.guide_id
		WHERE m.addon_id = $1 AND m.catalog_type = $2 AND m.catalog_id = $3 AND NOT m.manual
			AND NOT EXISTS (SELECT FROM live_guide_channels ch
				WHERE ch.guide_id = g.id AND ch.generation = g.generation AND ch.xmltv_id = m.xmltv_id)`,
		key.AddonID, key.CatalogType, key.CatalogID)
	if err != nil {
		return nil, err
	}
	missing := make(map[accounts.ID]bool)
	var id accounts.ID
	if _, err := pgx.ForEachRow(rows, []any{&id}, func() error { missing[id] = true; return nil }); err != nil {
		return nil, err
	}
	return missing, nil
}

func (s *Service) mapChannels(ctx context.Context, c addons.LiveCatalog, plan mappingPlan, metas []stremio.Meta, complete bool) (AutomapResult, error) {
	mode, only := plan.mode, plan.only
	existing, err := s.catalogMaps(ctx, c.Key)
	if err != nil {
		return AutomapResult{}, err
	}
	// An addon can return an empty page during an outage. Keep the last
	// matches and manual choices until it lists channels again.
	if !c.Addon.IPTV() && len(metas) == 0 && (len(existing) > 0 || awaitingChannels(c)) {
		return AutomapResult{}, errChannelsUnreachable
	}
	var missing map[accounts.ID]bool
	if mode == AutomapUnmapped && len(existing) > 0 {
		missing, err = s.missingGuideIDs(ctx, c.Key)
		if err != nil {
			return AutomapResult{}, err
		}
	}
	matcher := xmltv.NewMatcher(s.settings().Language)
	ids := make([]accounts.ID, len(metas))
	var targets []accounts.ID
	for i, meta := range metas {
		id := itemID(channelKey(meta.ID))
		ids[i] = id
		current, mapped := existing[id]
		if only != nil && !only[id] || mode == automapAutomatic && current.manual {
			continue
		}
		if mode == AutomapUnmapped && mapped && !missing[id] {
			continue
		}
		targets = append(targets, id)
		matcher.AddNumbered(meta.ID, meta.GuideID, meta.Name, meta.GuideNumber)
	}
	for position, g := range c.Guides {
		if matcher.AllByID() {
			break
		}
		rows, err := s.db.Query(ctx, `SELECT xmltv_id, names FROM live_guide_channels WHERE guide_id = $1 AND generation = $2 ORDER BY xmltv_id`,
			g.ID, g.Generation)
		if err != nil {
			return AutomapResult{}, err
		}
		var channel xmltv.Channel
		if _, err := pgx.ForEachRow(rows, []any{&channel.ID, &channel.Names}, func() error {
			matcher.Declare(position, channel)
			if matcher.AllByID() {
				// Skip decoding the rest of this guide's display names.
				rows.Close()
			}
			return nil
		}); err != nil {
			return AutomapResult{}, err
		}
	}
	// Most channels have a unique winner. Only tied channels in the
	// highest-ranked guide need a count of their distinct titles.
	titles := make(map[xmltv.Match]int)
	for position, tied := range matcher.Ties() {
		g := c.Guides[position]
		rows, err := s.db.Query(ctx, `SELECT xmltv_id, count(DISTINCT title) FROM live_guide_programmes
			WHERE guide_id = $1 AND generation = $2 AND xmltv_id = ANY($3) GROUP BY xmltv_id`, g.ID, g.Generation, tied)
		if err != nil {
			return AutomapResult{}, err
		}
		var id string
		var n int
		if _, err := pgx.ForEachRow(rows, []any{&id, &n}, func() error {
			titles[xmltv.Match{Guide: position, ID: id}] = n
			return nil
		}); err != nil {
			return AutomapResult{}, err
		}
	}
	chosen := matcher.Choose(func(m xmltv.Match) int { return titles[m] })
	var setChannels, setGuides []accounts.ID
	var setIDs []string
	var clear []accounts.ID
	var result AutomapResult
	schedules := plan.downloaded
	for i, id := range targets {
		current, mapped := existing[id]
		if chosen[i] == nil {
			if mapped {
				clear = append(clear, id)
				result.Changed++
			}
			continue
		}
		guide, xmltvID := c.Guides[chosen[i].Guide].ID, chosen[i].ID
		if mapped && !current.manual && current.guide != nil && *current.guide == guide && *current.xmltv == xmltvID {
			continue
		}
		result.Changed++
		// A returning channel can have a much shorter schedule than the
		// rest of the same download. Check each affected guide only once.
		if !slices.Contains(schedules, guide) {
			schedules = append(schedules, guide)
		}
		setChannels, setGuides, setIDs = append(setChannels, id), append(setGuides, guide), append(setIDs, xmltvID)
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM live_guide_maps WHERE addon_id = $1 AND catalog_type = $2 AND catalog_id = $3
			AND channel_id = ANY($4) AND (NOT manual OR $5)`, c.Key.AddonID, c.Key.CatalogType, c.Key.CatalogID, clear, mode == AutomapRemap); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO live_guide_maps (addon_id, catalog_type, catalog_id, channel_id, guide_id, xmltv_id)
			SELECT $1, $2, $3, c, g, x FROM unnest($4::uuid[], $5::uuid[], $6::text[]) AS t(c, g, x)
			ON CONFLICT (addon_id, catalog_type, catalog_id, channel_id) DO UPDATE SET guide_id = excluded.guide_id,
				xmltv_id = excluded.xmltv_id, manual = false, listed = true
			WHERE (NOT live_guide_maps.manual OR $7) AND (live_guide_maps.manual
				OR live_guide_maps.guide_id IS DISTINCT FROM excluded.guide_id
				OR live_guide_maps.xmltv_id IS DISTINCT FROM excluded.xmltv_id)`,
			c.Key.AddonID, c.Key.CatalogType, c.Key.CatalogID, setChannels, setGuides, setIDs, mode == AutomapRemap); err != nil {
			return err
		}
		if only == nil && !c.Addon.IPTV() && complete {
			// Channels the catalog no longer lists lose their automatic
			// mappings; a list lacking sections that could not be read
			// does not tell which those are.
			// Give PostgreSQL a set of IDs to hash. A generic plan for
			// ANY(array) can scan all 50,000 IDs for each channel.
			if _, err := tx.Exec(ctx, `DELETE FROM live_guide_maps WHERE addon_id = $1 AND catalog_type = $2 AND catalog_id = $3
				AND NOT manual AND channel_id NOT IN (SELECT unnest($4::uuid[]))`, c.Key.AddonID, c.Key.CatalogType, c.Key.CatalogID, ids); err != nil {
				return err
			}
			// A manual choice, including "no guide", belongs only to its
			// original ID. A download while it was absent did not have
			// to account for its schedule. Check it when it returns.
			var returning []accounts.ID
			if err := tx.QueryRow(ctx, `WITH changed AS (
				UPDATE live_guide_maps SET listed = NOT listed
				WHERE addon_id = $1 AND catalog_type = $2 AND catalog_id = $3
					AND manual AND listed <> (channel_id IN (SELECT unnest($4::uuid[])))
				RETURNING guide_id, listed
			)
			SELECT array_agg(DISTINCT guide_id) FROM changed WHERE listed AND guide_id IS NOT NULL`,
				c.Key.AddonID, c.Key.CatalogType, c.Key.CatalogID, ids).Scan(&returning); err != nil {
				return err
			}
			schedules = append(schedules, returning...)
		}
		if mode == automapAutomatic && only == nil {
			replacements, err := useAvailableGuide(ctx, tx, c, s.now())
			if err != nil {
				return err
			}
			schedules = append(schedules, replacements...)
		}
		// A full list resolves a mapping warning without downloading XMLTV
		// again. Leave newer generations and download failures alone.
		if complete && only == nil && len(ids) > 0 {
			for _, g := range c.Guides {
				if g.Error != GuideChannelsUnreachable {
					continue
				}
				if _, err := tx.Exec(ctx, "UPDATE live_guides SET error = '' WHERE id = $1 AND generation = $2 AND error = $3",
					g.ID, g.Generation, GuideChannelsUnreachable); err != nil {
					return err
				}
			}
		}
		if err := s.scheduleMappedGuides(ctx, tx, c.Key, schedules, nil); err != nil {
			return err
		}
		// Count the same listed assignments as the guide report, including
		// those retained for missing sections. Only a full list can shrink
		// the catalog. A manual "no guide" still counts as a channel.
		return tx.QueryRow(ctx, `WITH counts AS (
			SELECT count(*) AS known, count(guide_id) AS matched FROM live_guide_maps
			WHERE addon_id = $1 AND catalog_type = $2 AND catalog_id = $3 AND listed
		)
		UPDATE libraries SET guide_channels = greatest($4::int, known, CASE WHEN $5 THEN 0 ELSE guide_channels END),
			guide_matched = matched FROM counts
		WHERE addon_id = $1 AND catalog_type = $2 AND catalog_id = $3
		RETURNING guide_channels, guide_matched`,
			c.Key.AddonID, c.Key.CatalogType, c.Key.CatalogID, len(metas), complete && only == nil).
			Scan(&result.Channels, &result.Mapped)
	})
	s.mappingsChanged()
	if err == nil && only == nil && !c.Addon.IPTV() {
		switch {
		case !complete:
			s.guideLineups.Delete(c.Key)
		case mode == AutomapUnmapped:
			// Filling gaps did not check existing matches for renames.
			if last, ok := s.guideLineups.Get(c.Key); ok && last != guideLineupPrint(metas) {
				s.guideLineups.Delete(c.Key)
			}
		default:
			s.guideLineups.Put(c.Key, guideLineupPrint(metas))
		}
	}
	return result, err
}

// LineupChanged maps an IPTV source's channels to its guides again, after
// its line-up changed (see iptv.Service.OnChange): a refresh of its lists,
// its movies and series among them, or new options. Those count as a
// change of what the stored libraries list (see StoredChanges).
func (s *Service) LineupChanged(ctx context.Context, source accounts.ID) {
	s.storedChanges.Add(1)
	// The line-up's refresh drops the mappings of the channels it lost.
	s.mappingsChanged()
	catalogs, err := s.addons.LiveCatalogs(ctx, false)
	if err != nil {
		return
	}
	for _, c := range catalogs {
		if c.Addon.ID == source {
			if _, err := s.automap(ctx, c, mappingPlan{mode: automapAutomatic}); err != nil && ctx.Err() == nil && !errors.Is(err, errChannelsUnreachable) {
				s.logger.Warn("An IPTV source's channels could not be mapped to its guides", "error", err)
			}
		}
	}
}

// CatalogGuides describes a live TV catalog's guides and how its channels
// are mapped: how many it has (when last mapped), those mapped, and those
// mapped (or unmapped) by hand.
type CatalogGuides struct {
	Guides                   []addons.Guide
	Channels, Mapped, Manual int
}

// CatalogGuides describes one of the scope's live TV catalogs' guides.
func (s *Service) CatalogGuides(ctx context.Context, scope addons.Scope, key addons.LibraryKey) (CatalogGuides, error) {
	c, err := s.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil {
		return CatalogGuides{}, err
	}
	result := CatalogGuides{Guides: c.Guides}
	err = s.db.QueryRow(ctx, `SELECT l.guide_channels,
		(SELECT count(*) FROM live_guide_maps m WHERE m.addon_id = l.addon_id AND m.catalog_type = l.catalog_type AND m.catalog_id = l.catalog_id AND m.listed AND m.guide_id IS NOT NULL),
		(SELECT count(*) FROM live_guide_maps m WHERE m.addon_id = l.addon_id AND m.catalog_type = l.catalog_type AND m.catalog_id = l.catalog_id AND m.listed AND m.manual)
		FROM libraries l WHERE l.addon_id = $1 AND l.catalog_type = $2 AND l.catalog_id = $3`, key.AddonID, key.CatalogType, key.CatalogID).
		Scan(&result.Channels, &result.Mapped, &result.Manual)
	return result, err
}

// SetCatalogGuides replaces one of the scope's live TV catalogs' guides
// (see addons.Store.SetGuides), downloads the new ones and maps the
// catalog's channels again. A member's new addresses must not be on a
// local network.
func (s *Service) SetCatalogGuides(ctx context.Context, scope addons.Scope, key addons.LibraryKey, list []addons.GuideAddress) (CatalogGuides, error) {
	c, err := s.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil {
		return CatalogGuides{}, err
	}
	if c.Member {
		for _, entry := range list {
			if parsed, err := url.Parse(strings.TrimSpace(entry.URL)); entry.ID == nil && err == nil {
				if err := stremio.CheckPublic(ctx, parsed.Hostname()); err != nil {
					return CatalogGuides{}, err
				}
			}
		}
	}
	added, err := s.addons.SetGuides(ctx, scope, key, list)
	if err != nil {
		return CatalogGuides{}, err
	}
	if c, err = s.addons.LiveCatalogOf(ctx, scope, key); err != nil {
		return CatalogGuides{}, err
	}
	if c.Addon.Enabled {
		fresh := slices.DeleteFunc(slices.Clone(c.Guides), func(g addons.Guide) bool { return !slices.Contains(added, g.ID) })
		if err := s.refreshCatalog(ctx, c, fresh, true); err != nil {
			return CatalogGuides{}, err
		}
	}
	return s.CatalogGuides(ctx, scope, key)
}

// Automap maps one of the scope's live TV catalogs' channels in mode,
// AutomapUnmapped or AutomapRemap.
func (s *Service) Automap(ctx context.Context, scope addons.Scope, key addons.LibraryKey, mode string) (AutomapResult, error) {
	if mode != AutomapUnmapped && mode != AutomapRemap {
		return AutomapResult{}, ErrInvalidMode
	}
	c, err := s.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil {
		return AutomapResult{}, err
	}
	result, err := s.automap(ctx, c, mappingPlan{mode: mode})
	if errors.Is(err, errChannelsUnreachable) {
		err = stremio.ErrUnreachable
	}
	return result, err
}

// GuideProgramme is a programme of a guide channel.
type GuideProgramme struct {
	Title      string
	Start, End time.Time
}

// GuideChannel is a channel of a catalog's guide, with what it airs now.
type GuideChannel struct {
	Guide         accounts.ID
	GuidePosition int
	ID            string
	Names         []string
	Icon          string
	Now           *GuideProgramme
}

// GuideChannels lists the channels of one of the scope's live TV
// catalogs' guides, of one guide when guide is set, those whose names or
// identifier hold q, in guide order then name. It reports how many match.
func (s *Service) GuideChannels(ctx context.Context, scope addons.Scope, key addons.LibraryKey, q string, guide *accounts.ID, offset, limit int) (int, []GuideChannel, error) {
	if _, err := s.addons.LiveCatalogOf(ctx, scope, key); err != nil {
		return 0, nil, err
	}
	args := []any{key.AddonID, key.CatalogType, key.CatalogID, s.now()}
	filter := ""
	if guide != nil {
		args = append(args, *guide)
		filter += " AND g.id = $5"
	}
	if strings.TrimSpace(q) != "" {
		args = append(args, "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(iptv.Fold(strings.TrimSpace(q)))+"%")
		filter += " AND c.search LIKE $" + strconv.Itoa(len(args))
	}
	rows, err := s.db.Query(ctx, `SELECT g.id, g.position, c.xmltv_id, c.names, c.icon, p.title, p.starts_at, p.ends_at, count(*) OVER ()
		FROM live_guides g JOIN live_guide_channels c ON c.guide_id = g.id AND c.generation = g.generation
		LEFT JOIN LATERAL (SELECT title, starts_at, ends_at FROM live_guide_programmes p WHERE p.guide_id = g.id AND p.generation = g.generation
			AND p.xmltv_id = c.xmltv_id AND p.starts_at <= $4 AND p.ends_at > $4 ORDER BY p.starts_at DESC LIMIT 1) p ON true
		WHERE g.addon_id = $1 AND g.catalog_type = $2 AND g.catalog_id = $3`+filter+`
		ORDER BY g.position, lower(coalesce(c.names[1], c.xmltv_id)), c.xmltv_id OFFSET `+strconv.Itoa(max(offset, 0))+` LIMIT `+strconv.Itoa(cmp.Or(limit, 100)), args...)
	if err != nil {
		return 0, nil, err
	}
	total := 0
	channels, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (GuideChannel, error) {
		var c GuideChannel
		var title *string
		var start, end *time.Time
		if err := row.Scan(&c.Guide, &c.GuidePosition, &c.ID, &c.Names, &c.Icon, &title, &start, &end, &total); err != nil {
			return GuideChannel{}, err
		}
		if title != nil {
			c.Now = &GuideProgramme{Title: *title, Start: *start, End: *end}
		}
		return c, nil
	})
	if channels == nil {
		channels = []GuideChannel{}
	}
	return total, channels, err
}

// ChannelMapping is a catalog's channel with the guide channel it takes;
// Number is the number it shows ("104.5").
type ChannelMapping struct {
	Channel accounts.ID
	Name    string
	Number  string
	GuideID string
	Mapping *Mapping
}

// Mapping is a guide channel a channel takes: a guide and its channel and
// first name, both nil for a manual "no guide".
type Mapping struct {
	Guide        *accounts.ID
	GuideChannel *string
	Name         string
	Manual       bool
}

// Mapping states.
const (
	MappingAll      = "all"
	MappingMapped   = "mapped"
	MappingUnmapped = "unmapped"
	MappingManual   = "manual"
	MappingMissing  = "missing"
)

// mappingNames finds the first names of guide channels.
func (s *Service) mappingNames(ctx context.Context, maps map[accounts.ID]guideMap) (map[string]string, error) {
	var guides []accounts.ID
	var ids []string
	for _, m := range maps {
		if m.guide != nil {
			guides, ids = append(guides, *m.guide), append(ids, *m.xmltv)
		}
	}
	rows, err := s.db.Query(ctx, `SELECT c.guide_id, c.xmltv_id, coalesce(c.names[1], '') FROM unnest($1::uuid[], $2::text[]) AS t(g, x)
		JOIN live_guides g ON g.id = t.g JOIN live_guide_channels c ON c.guide_id = g.id AND c.generation = g.generation AND c.xmltv_id = t.x`,
		guides, ids)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	var guide accounts.ID
	var id, name string
	_, err = pgx.ForEachRow(rows, []any{&guide, &id, &name}, func() error { names[guide.String()+"\x00"+id] = name; return nil })
	return names, err
}

func describeMapping(m guideMap, mapped bool, names map[string]string) *Mapping {
	if !mapped {
		return nil
	}
	result := &Mapping{Guide: m.guide, GuideChannel: m.xmltv, Manual: m.manual}
	if m.guide != nil {
		result.Name = names[m.guide.String()+"\x00"+*m.xmltv]
	}
	return result
}

// Mappings lists one of the scope's live TV catalogs' channels with their
// mapping, in the catalog's order: all of them, or those mapped, unmapped
// mapped by hand or missing a current programme. The search q matches
// the name or guide identifier. It reports how many match.
func (s *Service) Mappings(ctx context.Context, scope addons.Scope, key addons.LibraryKey, state, q string, offset, limit int) (int, []ChannelMapping, error) {
	state = cmp.Or(state, MappingAll)
	if !slices.Contains([]string{MappingAll, MappingMapped, MappingUnmapped, MappingManual, MappingMissing}, state) {
		return 0, nil, ErrInvalidMode
	}
	c, err := s.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil {
		return 0, nil, err
	}
	metas, _, err := s.catalogChannels(ctx, c)
	if err != nil {
		return 0, nil, err
	}
	readMaps := s.catalogMaps
	if state == MappingMissing {
		readMaps = s.missingGuideMaps
	}
	maps, err := readMaps(ctx, key)
	if err != nil {
		return 0, nil, err
	}
	needle := iptv.Fold(strings.TrimSpace(q))
	var matching []ChannelMapping
	for i, meta := range metas {
		id := itemID(channelKey(meta.ID))
		m, mapped := maps[id]
		switch {
		case (state == MappingMapped || state == MappingMissing) && (!mapped || m.guide == nil),
			state == MappingUnmapped && mapped && m.guide != nil,
			state == MappingManual && (!mapped || !m.manual),
			needle != "" && !strings.Contains(iptv.Fold(meta.Name+"\n"+meta.GuideID), needle):
			continue
		}
		number := meta.ChannelNumber
		if number == 0 {
			number = i + 1
		}
		matching = append(matching, ChannelMapping{Channel: id, Name: meta.Name, Number: cmp.Or(meta.GuideNumber, strconv.Itoa(number)),
			GuideID: meta.GuideID})
	}
	total := len(matching)
	offset = min(max(offset, 0), total)
	page := matching[offset:min(offset+cmp.Or(limit, 100), total)]
	names, err := s.mappingNames(ctx, maps)
	if err != nil {
		return 0, nil, err
	}
	for i := range page {
		m, mapped := maps[page[i].Channel]
		page[i].Mapping = describeMapping(m, mapped, names)
	}
	if page == nil {
		page = []ChannelMapping{}
	}
	return total, page, nil
}

// catalogChannel finds a channel of a catalog by its item identifier.
func (s *Service) catalogChannel(ctx context.Context, c addons.LiveCatalog, channel accounts.ID) (ChannelMapping, error) {
	metas, _, err := s.catalogChannels(ctx, c)
	if err != nil {
		return ChannelMapping{}, err
	}
	for i, meta := range metas {
		if itemID(channelKey(meta.ID)) == channel {
			number := cmp.Or(meta.ChannelNumber, i+1)
			return ChannelMapping{Channel: channel, Name: meta.Name, Number: cmp.Or(meta.GuideNumber, strconv.Itoa(number)), GuideID: meta.GuideID}, nil
		}
	}
	return ChannelMapping{}, ErrNotFound
}

func (s *Service) describedMapping(ctx context.Context, key addons.LibraryKey, channel ChannelMapping) (ChannelMapping, error) {
	maps, err := s.catalogMaps(ctx, key)
	if err != nil {
		return ChannelMapping{}, err
	}
	names, err := s.mappingNames(ctx, maps)
	if err != nil {
		return ChannelMapping{}, err
	}
	m, mapped := maps[channel.Channel]
	channel.Mapping = describeMapping(m, mapped, names)
	return channel, nil
}

// SetMapping maps a channel of one of the scope's live TV catalogs by
// hand: to a channel of one of its guides, or, both nil, to no guide.
func (s *Service) SetMapping(ctx context.Context, scope addons.Scope, key addons.LibraryKey, channel accounts.ID, guide *accounts.ID, xmltvID *string) (ChannelMapping, error) {
	if (guide == nil) != (xmltvID == nil) {
		return ChannelMapping{}, ErrInvalidMapping
	}
	c, err := s.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil {
		return ChannelMapping{}, err
	}
	described, err := s.catalogChannel(ctx, c, channel)
	if err != nil {
		return ChannelMapping{}, err
	}
	if guide != nil {
		var found bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM live_guides g JOIN live_guide_channels c ON c.guide_id = g.id AND c.generation = g.generation
			WHERE g.id = $1 AND g.addon_id = $2 AND g.catalog_type = $3 AND g.catalog_id = $4 AND c.xmltv_id = $5)`,
			*guide, key.AddonID, key.CatalogType, key.CatalogID, *xmltvID).Scan(&found); err != nil {
			return ChannelMapping{}, err
		}
		if !found {
			return ChannelMapping{}, ErrInvalidMapping
		}
	}
	if err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO live_guide_maps (addon_id, catalog_type, catalog_id, channel_id, guide_id, xmltv_id, manual)
			VALUES ($1, $2, $3, $4, $5, $6, true) ON CONFLICT (addon_id, catalog_type, catalog_id, channel_id)
			DO UPDATE SET guide_id = excluded.guide_id, xmltv_id = excluded.xmltv_id, manual = true, listed = true`,
			key.AddonID, key.CatalogType, key.CatalogID, channel, guide, xmltvID); err != nil {
			return err
		}
		if guide != nil {
			if err := s.scheduleMappedGuides(ctx, tx, key, []accounts.ID{*guide}, &channel); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE libraries l SET guide_matched = least(guide_channels, (SELECT count(*) FROM live_guide_maps m
			WHERE m.addon_id = l.addon_id AND m.catalog_type = l.catalog_type AND m.catalog_id = l.catalog_id AND m.listed AND m.guide_id IS NOT NULL))
			WHERE l.addon_id = $1 AND l.catalog_type = $2 AND l.catalog_id = $3`, key.AddonID, key.CatalogType, key.CatalogID)
		return err
	}); err != nil {
		return ChannelMapping{}, err
	}
	s.mappingsChanged()
	return s.describedMapping(ctx, key, described)
}

// ClearMapping drops a channel's manual mapping; it is mapped
// automatically again at once.
func (s *Service) ClearMapping(ctx context.Context, scope addons.Scope, key addons.LibraryKey, channel accounts.ID) (ChannelMapping, error) {
	c, err := s.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil {
		return ChannelMapping{}, err
	}
	described, err := s.catalogChannel(ctx, c, channel)
	if err != nil {
		return ChannelMapping{}, err
	}
	if _, err := s.db.Exec(ctx, `DELETE FROM live_guide_maps WHERE addon_id = $1 AND catalog_type = $2 AND catalog_id = $3 AND channel_id = $4`,
		key.AddonID, key.CatalogType, key.CatalogID, channel); err != nil {
		return ChannelMapping{}, err
	}
	s.mappingsChanged()
	plan := mappingPlan{mode: automapAutomatic, only: map[accounts.ID]bool{channel: true}}
	if _, err := s.automap(ctx, c, plan); err != nil && !errors.Is(err, errChannelsUnreachable) {
		return ChannelMapping{}, err
	}
	return s.describedMapping(ctx, key, described)
}
