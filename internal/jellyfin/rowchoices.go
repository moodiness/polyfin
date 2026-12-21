package jellyfin

import (
	"cmp"
	"slices"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/cache"
)

// Only the preparation order learns from plays. The titles, their order
// on screen and the versions a user may see all come from the new row.
type homeRowKind int

const (
	continueRow homeRowKind = iota
	nextUpRow
	rowKinds

	rowVisitLife  = 30 * time.Minute
	rowChoiceLife = 7 * 24 * time.Hour
)

type rowChoice struct {
	place int
	at    time.Time
}

// A visit holds the last page long enough to match one play to a place.
// Only positions enter the history. Each profile has its own two rows.
type rowVisit struct {
	shown  time.Time
	titles [homeRowTitles]accounts.ID
	picks  [8]rowChoice
}

type homeVisits [rowKinds]rowVisit

func newHomeVisits(now func() time.Time) *cache.Cache[accounts.ID, homeVisits] {
	return cache.NewLasting[accounts.ID, homeVisits](256, func() time.Duration { return rowChoiceLife }, now)
}

// visitRow returns the places to prepare in order. A single choice does
// not change it. Ties keep the row's order, including on a first visit.
func (h *Handler) visitRow(user accounts.ID, kind homeRowKind, titles []accounts.ID) []int {
	now := h.now()
	var scores [homeRowTitles]int
	h.visits.Update(user, func(visits homeVisits, _ bool) (homeVisits, bool) {
		row := &visits[kind]
		row.shown, row.titles = now, [homeRowTitles]accounts.ID{}
		copy(row.titles[:], titles)
		for _, pick := range row.picks {
			if !pick.at.IsZero() && now.Sub(pick.at) < rowChoiceLife {
				scores[pick.place]++
			}
		}
		return visits, true
	})
	order := make([]int, len(titles))
	for i := range order {
		order[i] = i
		if scores[i] < 2 {
			scores[i] = 0
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(scores[b], scores[a]) })
	return order
}

// pickedFromRow counts a play once, even if a player reports more starts
// or a resume point put an episode in both rows.
func (h *Handler) pickedFromRow(user, item accounts.ID) {
	now := h.now()
	h.visits.Update(user, func(visits homeVisits, _ bool) (homeVisits, bool) {
		var recent *rowVisit
		var place int
		for i := range visits {
			row := &visits[i]
			if row.shown.IsZero() || now.Sub(row.shown) >= rowVisitLife {
				continue
			}
			if j := slices.Index(row.titles[:], item); j >= 0 {
				if recent == nil || row.shown.After(recent.shown) {
					recent, place = row, j
				}
				row.titles = [homeRowTitles]accounts.ID{}
			}
		}
		if recent == nil {
			return visits, false
		}
		copy(recent.picks[1:], recent.picks[:])
		recent.picks[0] = rowChoice{place, now}
		return visits, true
	})
}
