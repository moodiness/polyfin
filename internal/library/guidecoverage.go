package library

import (
	"context"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
)

// GuideCoverage counts mappings in a catalog, before any viewer's channel
// filters. Manual includes an explicit "no guide". ManualGaps and ReplayGaps
// describe why a channel with no current programme cannot use a second guide.
type GuideCoverage struct {
	Guides                                       []addons.Guide
	Channels, Mapped, Manual                     int
	OnGuide, OnOtherGuide, GapBeforeNext, NoNext int
	ManualGaps, ReplayGaps                       int
}

// GuideCoverage reads only stored listings, at one instant and only when
// someone requests a report. A successful download can hold no current shows.
func (s *Service) GuideCoverage(ctx context.Context, scope addons.Scope, key addons.LibraryKey) (GuideCoverage, error) {
	c, err := s.addons.LiveCatalogOf(ctx, scope, key)
	if err != nil {
		return GuideCoverage{}, err
	}
	result := GuideCoverage{Guides: c.Guides}
	// Only look ahead for holes that remain after any fallback.
	err = s.db.QueryRow(ctx, `WITH coverage AS MATERIALIZED (`+guideCoverageSQL+`
	)
	SELECT (SELECT guide_channels FROM libraries WHERE addon_id = $1 AND catalog_type = $2 AND catalog_id = $4),
		count(id), count(*) FILTER (WHERE manual),
		count(*) FILTER (WHERE state = 'current'), count(*) FILTER (WHERE state = 'other'),
		count(*) FILTER (WHERE state IN ('manual', 'replay', 'empty') AND EXISTS (
			SELECT FROM live_guide_programmes p WHERE p.guide_id = coverage.id AND p.generation = coverage.generation
				AND p.xmltv_id = coverage.xmltv_id AND p.starts_at > $3)),
		count(*) FILTER (WHERE state = 'manual'), count(*) FILTER (WHERE state = 'replay')
	FROM coverage`, key.AddonID, key.CatalogType, s.now(), key.CatalogID).
		Scan(&result.Channels, &result.Mapped, &result.Manual, &result.OnGuide, &result.OnOtherGuide,
			&result.GapBeforeNext, &result.ManualGaps, &result.ReplayGaps)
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
	WHERE m.addon_id = $1 AND m.catalog_type = $2 AND m.catalog_id = $4`

// missingGuideMaps includes only mapped channels still lacking a current
// programme. The administrator can then compare other XMLTV IDs by hand.
func (s *Service) missingGuideMaps(ctx context.Context, key addons.LibraryKey) (map[accounts.ID]guideMap, error) {
	return scanGuideMaps(s.db.Query(ctx, `SELECT channel_id, id, xmltv_id, manual FROM (`+guideCoverageSQL+`) coverage
		WHERE state IN ('manual', 'replay', 'empty')`, key.AddonID, key.CatalogType, s.now(), key.CatalogID))
}
