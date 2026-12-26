package library

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/xmltv"
)

// A guideGap limits a replacement to the time left free by the mapped
// guide. Its start identifies the show on the channel. The original
// start in programRef still locates the description and artwork.
type guideGap struct {
	start, end time.Time
}

// fillGuideGaps supplements only the current listing. Keep the mapping,
// the archive and upcoming shows intact. byID belongs to this read.
func (s *Service) fillGuideGaps(ctx context.Context, v view, mapped map[accounts.ID]guideMapping, byID map[accounts.ID]*Item,
	q GuideQuery, items []Item, now time.Time, keep func(Item) bool) ([]Item, error) {
	listed := len(items)
	hasPast := false
	for i := range items {
		p := &items[i]
		if !p.EndDate.After(now) {
			hasPast = true
		} else if !p.StartDate.After(now) {
			delete(byID, p.Channel.ID)
		}
	}
	var channels []*Item
	var candidates guideCandidates
	for id, channel := range byID {
		if m, ok := mapped[id]; ok && v.channels[m.catalog].guides > 1 {
			channels = append(channels, channel)
			candidates.add(m.channel, m.guide)
		}
	}
	var switched map[accounts.ID]time.Time
	err := s.readGuideGaps(ctx, candidates, now, func(i int, ref programRef, p xmltv.Programme) {
		channel := channels[i]
		program, ok := guideItem(channel, p)
		if !ok {
			return
		}
		if hasPast && ref.gap == nil {
			if switched == nil {
				switched = make(map[accounts.ID]time.Time)
			}
			switched[channel.ID] = p.Start
		}
		if keep(program) {
			ref.channel = channel.StremioID
			s.rememberProgram(program.ID, ref)
			items = append(items, program)
		}
	})
	if err != nil || len(switched) == 0 {
		return items, err
	}
	// The last shows on an exhausted guide may overlap the new one
	// or even have the same identifier. List the current one once.
	replaced := func(p Item) bool {
		start, ok := switched[p.Channel.ID]
		return ok && !p.EndDate.After(now) && p.EndDate.After(start)
	}
	if q.Limit > 0 && listed == q.Limit && slices.ContainsFunc(items[:listed], replaced) {
		// Read through the end of the page, excluding superseded shows
		// before counting them against its limit. Restore the channels
		// already on air that were set aside above.
		for i := range items[:listed] {
			channel := items[i].Channel
			byID[channel.ID] = channel
		}
		page, err := s.guidePrograms(ctx, mapped, byID, q, func(p Item) bool { return !replaced(p) && keep(p) })
		return append(page, items[listed:]...), err
	}
	return slices.DeleteFunc(items, replaced), nil
}

// guideCandidates names the channel and its mapped guide together.
// A channel can belong to more than one catalog.
type guideCandidates struct {
	channels, guides []accounts.ID
}

func (c *guideCandidates) add(channel, guide accounts.ID) {
	c.channels = append(c.channels, channel)
	c.guides = append(c.guides, guide)
}

// otherGuideProgrammeSQL finds the first replacement for mapping m in
// guide g at $3. The coverage report uses the same lookup as the grid.
const otherGuideProgrammeSQL = `
	SELECT a.* FROM live_guides other
	CROSS JOIN LATERAL (
		SELECT * FROM live_guide_programmes a
		WHERE a.guide_id = other.id AND a.generation = other.generation AND a.xmltv_id = m.xmltv_id
			AND a.starts_at <= $3 AND a.ends_at > $3
		ORDER BY a.starts_at DESC LIMIT 1
	) a
	WHERE other.addon_id = g.addon_id AND other.catalog_type = g.catalog_type AND other.catalog_id = g.catalog_id
		AND other.id <> g.id
	ORDER BY other.position LIMIT 1`

// readGuideGaps reads all the missing shows in one round trip. Only an
// automatic match can borrow the same XMLTV ID from another guide in
// this catalog. Read the neighbours even outside the requested window:
// a filter or page limit may also have hidden an airing programme.
func (s *Service) readGuideGaps(ctx context.Context, candidates guideCandidates, now time.Time, add func(int, programRef, xmltv.Programme)) error {
	if len(candidates.channels) == 0 {
		return nil
	}
	rows, err := s.db.Query(ctx, `SELECT c.n, p.guide_id, m.xmltv_id, p.starts_at, p.ends_at, previous.ended,
		(SELECT min(b.starts_at) FROM live_guide_programmes b
			WHERE b.guide_id = g.id AND b.generation = g.generation AND b.xmltv_id = m.xmltv_id AND b.starts_at > $3),
		p.title, p.subtitle, p.description, p.categories, coalesce(p.season, 0), coalesce(p.episode, 0), p.icon, p.is_new, p.previously_shown
		FROM unnest($1::uuid[], $2::uuid[]) WITH ORDINALITY AS c(channel_id, guide_id, n)
		JOIN live_guides g ON g.id = c.guide_id
		JOIN live_guide_maps m ON m.channel_id = c.channel_id AND m.guide_id = g.id
		CROSS JOIN LATERAL (
			SELECT max(b.ends_at) AS ended FROM live_guide_programmes b
			WHERE b.guide_id = g.id AND b.generation = g.generation AND b.xmltv_id = m.xmltv_id AND b.starts_at <= $3
			HAVING max(b.ends_at) IS NULL OR max(b.ends_at) <= $3
		) previous
		CROSS JOIN LATERAL (
			`+otherGuideProgrammeSQL+`
		) p
		WHERE NOT m.manual AND NOT `+iptv.MappedArchiveSQL+`
		ORDER BY c.channel_id`, candidates.channels, candidates.guides, now)
	if err != nil {
		return err
	}
	var n int
	var ref programRef
	var p xmltv.Programme
	var previous, next *time.Time
	_, err = pgx.ForEachRow(rows, []any{&n, &ref.guide, &ref.xmltvID, &p.Start, &p.Stop, &previous, &next, &p.Title, &p.SubTitle, &p.Description,
		&p.Categories, &p.Season, &p.Episode, &p.Icon, &p.New, &p.PreviouslyShown}, func() error {
		// In a break, respect both neighbours. At the end of a guide,
		// use the same start (and ID) as the next useAvailableGuide.
		ref.start, ref.gap = p.Start, nil
		if next != nil {
			if previous != nil && previous.After(p.Start) {
				p.Start = *previous
			}
			if next.Before(p.Stop) {
				p.Stop = *next
			}
			ref.gap = &guideGap{start: p.Start, end: p.Stop}
		}
		add(n-1, ref, p)
		return nil
	})
	return err
}
