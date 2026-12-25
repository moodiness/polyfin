package library

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
)

// ChannelQuery narrows a viewer's lineup before paging or reading the
// guide. Fold, when supplied, caches folded channel names across searches.
type ChannelQuery struct {
	Term  string
	Fold  func(string) string
	Genre func(string) bool
	IDs   map[accounts.ID]bool
}

// number is the displayed number, including tuner subchannels and
// numbers assigned to channels Polyfin airs.
func (l *lineup) number(e lineupEntry) string {
	if e.src < 0 {
		if n := l.v.virtual[e.at].Number; n > 0 {
			return strconv.Itoa(n)
		}
	} else if n := l.lists[e.src][e.at].GuideNumber; n != "" {
		return n
	}
	return strconv.Itoa(e.number)
}

// Some addons list every channel without a genre and expose membership
// only through the catalog's optional genre filter. Keep the whole list
// authoritative for numbering, visibility and order. A section can label
// an existing channel of this source, never add one or change its group.
func (l *lineup) readSectionGenres(ctx context.Context, complete []bool) {
	sections := make(map[int][]string)
catalogs:
	for i, src := range l.v.channels {
		if !complete[i] || len(l.lists[i]) == 0 {
			continue
		}
		options := liveSections(src)
		if len(options) == 0 || genreRequired(src.catalog) {
			continue
		}
		for j := range l.lists[i] {
			for _, g := range l.lists[i][j].Genres {
				if strings.TrimSpace(g) != "" {
					continue catalogs
				}
			}
		}
		sections[i] = options
	}
	if len(sections) == 0 {
		return
	}
	visible := make(map[int]map[string]accounts.ID)
	for _, e := range l.entries {
		if sections[e.src] == nil {
			continue
		}
		if visible[e.src] == nil {
			visible[e.src] = make(map[string]accounts.ID)
		}
		visible[e.src][e.stremioID] = e.id
	}
	l.sections = make(map[accounts.ID][]string)
	for i, src := range l.v.channels {
		if len(visible[i]) == 0 || ctx.Err() != nil {
			continue
		}
		lists, errs := l.s.sectionPages(ctx, l.v, src, sections[i], l.v.limit(src))
		for j, list := range lists {
			if errs[j] != nil {
				continue
			}
			for k := range list {
				if id, ok := visible[i][list[k].ID]; ok {
					name := strings.TrimSpace(sections[i][j])
					if !slices.Contains(l.sections[id], name) {
						l.sections[id] = append(l.sections[id], name)
					}
				}
			}
		}
	}
}

func (l *lineup) genres(e lineupEntry, set *overrideSet) []string {
	if genres := set.fields[e.id].Genres; genres != nil {
		return genres
	}
	if e.src < 0 {
		return nil
	}
	if genres := l.sections[e.id]; genres != nil {
		return genres
	}
	return l.lists[e.src][e.at].Genres
}

// Groups lists the genres a viewer can select, in lineup order across
// all pages. The names shown in apps can differ from the groups used by
// access rules. Those rules have already been applied.
func (c ChannelLineup) Groups() []string {
	set := c.l.s.overridesNow()
	seen := map[string]bool{}
	groups := []string{}
	for _, e := range c.l.entries {
		for _, g := range c.l.genres(e, set) {
			g = strings.TrimSpace(g)
			if g != "" && !seen[g] {
				seen[g] = true
				groups = append(groups, g)
			}
		}
	}
	return groups
}

// matching returns indexes, describing no channels. An exact number
// comes before a prefix (5 before 50 and 5.1), even on a page of one.
// At each rank retain lineup order and at most the number requested.
func (l *lineup) matching(q ChannelQuery, limit int) []int {
	set := l.s.overridesNow()
	term := iptv.Fold(strings.TrimSpace(q.Term))
	fold := q.Fold
	if fold == nil {
		fold = iptv.Fold
	}
	numeric := len(term) > 0 && term[0] >= '0' && term[0] <= '9'
	var exact, other []int
	for i, e := range l.entries {
		if limit >= 0 && (len(exact) >= limit || !numeric && len(other) >= limit) {
			break
		}
		if q.IDs != nil && !q.IDs[e.id] {
			continue
		}
		if q.Genre != nil && !slices.ContainsFunc(l.genres(e, set), q.Genre) {
			continue
		}
		if numeric {
			number := l.number(e)
			if number == term {
				exact = append(exact, i)
				continue
			}
			if limit >= 0 && len(other) >= limit {
				continue
			}
			if strings.HasPrefix(number, term) {
				other = append(other, i)
				continue
			}
		}
		if term != "" {
			name := l.name(e)
			if n := set.fields[e.id].Name; n != nil {
				name = *n
			}
			if !strings.Contains(fold(name), term) {
				continue
			}
		}
		other = append(other, i)
	}
	if limit >= 0 {
		other = other[:min(len(other), limit-len(exact))]
	}
	if len(exact) == 0 {
		return other
	}
	return append(exact, other...)
}

// MatchingIDs returns the channels to which paging and favorites apply.
func (c ChannelLineup) MatchingIDs(q ChannelQuery) []accounts.ID {
	if q.Term == "" && q.Genre == nil && q.IDs == nil {
		return c.IDs()
	}
	indexes := c.l.matching(q, -1)
	ids := make([]accounts.ID, len(indexes))
	for i, index := range indexes {
		ids[i] = c.l.entries[index].id
	}
	return ids
}

// SearchChannels describes and records only the matches a search needs.
func (s *Service) SearchChannels(ctx context.Context, user accounts.User, q ChannelQuery, limit int) ([]Item, error) {
	c, err := s.ChannelLineup(ctx, user, q.Genre != nil)
	if err != nil {
		return nil, err
	}
	items, records := c.l.describe(ctx, c.l.matching(q, limit))
	return s.overridden(items), s.save(ctx, records)
}
