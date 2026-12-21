package taste

import (
	"cmp"
	"slices"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// Viewer brings only their visible, unplayed titles. The caller goes
// first so that the metadata returned is always the caller's own.
type Viewer struct {
	Profile Profile
	Items   []library.Item
}

// Together ranks the intersection by equal parts average score and
// lowest score, so one strong preference cannot drown another out.
// Profiles still learning do not vote, but every veto applies. Combined
// catalog position breaks ties and works even without a single profile.
func Together(viewers []Viewer, limit int) []library.Item {
	if len(viewers) < 2 || limit <= 0 {
		return nil
	}
	type candidate struct {
		item                     library.Item
		members, position, votes int
		sum, lowest              float64
	}
	candidates := make(map[accounts.ID]*candidate, len(viewers[0].Items))
	for member, v := range viewers {
		confident := v.Profile.Confident()
		for position, item := range v.Items {
			c := candidates[item.ID]
			if member == 0 && c == nil {
				c = &candidate{item: item}
				candidates[item.ID] = c
			}
			if c == nil || c.members != member {
				continue
			}
			title := TitleOf(item)
			if v.Profile.Vetoed(title) {
				continue
			}
			c.members++
			c.position += position
			if confident {
				score := v.Profile.Score(title)
				if c.votes == 0 || score < c.lowest {
					c.lowest = score
				}
				c.sum += score
				c.votes++
			}
		}
	}
	ranked := make([]*candidate, 0, len(candidates))
	for _, c := range candidates {
		if c.members == len(viewers) {
			ranked = append(ranked, c)
		}
	}
	score := func(c *candidate) float64 { return c.lowest + c.sum/float64(max(1, c.votes)) }
	slices.SortFunc(ranked, func(a, b *candidate) int {
		return cmp.Or(cmp.Compare(score(b), score(a)), cmp.Compare(a.position, b.position), slices.Compare(a.item.ID[:], b.item.ID[:]))
	})
	items := make([]library.Item, min(len(ranked), limit))
	for i := range items {
		items[i] = ranked[i].item
	}
	return items
}
