package library

import (
	"context"
	"errors"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/stremio"
)

// GuideCoverage counts mappings across the catalog and separately for
// the requesting profile when its list is complete. Manual includes an explicit
// "no guide". ManualGaps and ReplayGaps count channels that cannot
// borrow a current programme from a second guide. ManualMissingIDs counts
// the manual gaps whose XMLTV channel is absent from the saved guide.
type GuideCoverage struct {
	Guides                                       []addons.Guide
	Profile                                      *GuideProfile
	Channels, Mapped, Manual                     int
	OnGuide, OnOtherGuide, GapBeforeNext, NoNext int
	ManualGaps, ManualMissingIDs, ReplayGaps     int
}

// GuideProfile counts visible channels of this source, those mapped to
// a guide, and those with a current listing, including a fallback.
// Home may combine identical programmes or limit how many it displays.
type GuideProfile struct {
	Channels, Mapped, OnNow int
}

// profileChannels applies the grid's limits and rules to this source alone.
// The report must not ask the addon for a missing page, refresh an old
// one in the background or repair the very mappings being inspected.
func (s *Service) profileChannels(ctx context.Context, user accounts.User, key addons.LibraryKey) ([]accounts.ID, bool, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, false, err
	}
	for _, src := range v.channels {
		if src.addon.addon.ID != key.AddonID || src.catalog.Type != key.CatalogType || src.catalog.ID != key.CatalogID {
			continue
		}
		src.snapshot = true
		metas, complete, err := s.liveChannels(withKeptOnly(ctx), v, src)
		if errors.Is(err, errNotKept) {
			return nil, false, nil
		}
		if err != nil || !complete {
			return nil, false, err
		}
		v.channels, v.virtual = []source{src}, nil
		l := lineup{v: v, lists: [][]stremio.Meta{metas}}
		l.order(true)
		ids := make([]accounts.ID, len(l.entries))
		for i, e := range l.entries {
			ids[i] = e.id
		}
		return ids, true, nil
	}
	// No Live TV access or this source isn't enabled for the viewer.
	return nil, true, nil
}

// GuideCoverage reads only stored listings, at one instant and only when
// someone requests a report. A successful download can hold no current shows.
func (s *Service) GuideCoverage(ctx context.Context, scope addons.Scope, key addons.LibraryKey, user accounts.User) (GuideCoverage, error) {
	c, err := s.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil {
		return GuideCoverage{}, err
	}
	now := s.now()
	result := GuideCoverage{Guides: c.Guides}
	var profile GuideProfile
	visible, complete, err := s.profileChannels(ctx, user, key)
	if err != nil {
		return GuideCoverage{}, err
	}
	if complete {
		profile.Channels = len(visible)
		result.Profile = &profile
	}
	// Only look ahead for holes that remain after any fallback.
	err = s.db.QueryRow(ctx, `WITH coverage AS MATERIALIZED (`+guideCoverageSQL+`
	)
	SELECT (SELECT guide_channels FROM libraries WHERE addon_id = $1 AND catalog_type = $2 AND catalog_id = $4),
		count(id), count(*) FILTER (WHERE manual),
		count(*) FILTER (WHERE state = 'current'), count(*) FILTER (WHERE state = 'other'),
		count(*) FILTER (WHERE state IN ('manual', 'replay', 'empty') AND EXISTS (
			SELECT FROM live_guide_programmes p WHERE p.guide_id = coverage.id AND p.generation = coverage.generation
				AND p.xmltv_id = coverage.xmltv_id AND p.starts_at > $3)),
		count(*) FILTER (WHERE state = 'manual'),
		count(*) FILTER (WHERE state = 'manual' AND NOT EXISTS (
			SELECT FROM live_guide_channels c WHERE c.guide_id = coverage.id AND c.generation = coverage.generation
				AND c.xmltv_id = coverage.xmltv_id)),
		count(*) FILTER (WHERE state = 'replay'),
		count(visible_id) FILTER (WHERE id IS NOT NULL), count(visible_id) FILTER (WHERE state IN ('current', 'other'))
	FROM coverage LEFT JOIN unnest($5::uuid[]) AS v(visible_id) ON visible_id = coverage.channel_id`,
		key.AddonID, key.CatalogType, now, key.CatalogID, visible).
		Scan(&result.Channels, &result.Mapped, &result.Manual, &result.OnGuide, &result.OnOtherGuide,
			&result.GapBeforeNext, &result.ManualGaps, &result.ManualMissingIDs, &result.ReplayGaps, &profile.Mapped, &profile.OnNow)
	result.NoNext = result.Mapped - result.OnGuide - result.OnOtherGuide - result.GapBeforeNext
	return result, err
}

// Classify each mapping once for the report and the channel filter alike.
// Probe other guides only for holes that can take a replacement.
const guideCoverageSQL = `
	SELECT m.channel_id, m.manual, m.xmltv_id, g.id, g.generation,
		CASE WHEN m.guide_id IS NULL THEN 'none'
			WHEN EXISTS (SELECT FROM live_guide_programmes p
				WHERE p.guide_id = g.id AND p.generation = g.generation AND p.xmltv_id = m.xmltv_id
					AND p.starts_at <= $3 AND p.ends_at > $3) THEN 'current'
			WHEN m.manual THEN 'manual'
			WHEN ` + iptv.MappedArchiveSQL + ` THEN 'replay'
			WHEN EXISTS (` + otherGuideProgrammeSQL + `) THEN 'other'
			ELSE 'empty' END AS state
	FROM live_guide_maps m LEFT JOIN live_guides g ON g.id = m.guide_id
	WHERE m.addon_id = $1 AND m.catalog_type = $2 AND m.catalog_id = $4 AND m.listed`

// missingGuideMaps includes only mapped channels still lacking a current
// programme. The administrator can then compare other XMLTV IDs by hand.
func (s *Service) missingGuideMaps(ctx context.Context, key addons.LibraryKey) (map[accounts.ID]guideMap, error) {
	return scanGuideMaps(s.db.Query(ctx, `SELECT channel_id, id, xmltv_id, manual FROM (`+guideCoverageSQL+`) coverage
		WHERE state IN ('manual', 'replay', 'empty')`, key.AddonID, key.CatalogType, s.now(), key.CatalogID))
}
