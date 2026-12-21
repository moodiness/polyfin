package library

import (
	"context"
	"slices"

	"github.com/moodiness/polyfin/internal/accounts"
)

// FamilyCandidates reads the shared catalogs as this user sees them,
// using only kept pages, as WarmedTitles does. Each member needs a fresh
// view, even when several are read in one HTTP request. Never consult a
// member's personal addon or ask for missing ratings on another's behalf.
func (s *Service) FamilyCandidates(ctx context.Context, user accounts.User) ([]Item, error) {
	const perLibrary, maxTitles = 48, 480
	v, err := s.buildView(ctx, user)
	if err != nil {
		return nil, err
	}
	v = v.withoutWait()
	ctx = withKeptOnly(ctx)
	var items []Item
	var ids []accounts.ID
	seen := make(map[accounts.ID]bool)
	for _, l := range v.libraries {
		if !l.addon.shared || l.addon.addon.HasMusic() || l.catalog.Type == "collection" {
			continue
		}
		page, err := s.libraryChildren(ctx, v, l, 0, perLibrary, "", false)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			if (item.Kind != KindMovie && item.Kind != KindSeries) || v.hidden[item.ID] || seen[item.ID] {
				continue
			}
			items = append(items, item)
			ids = append(ids, item.ID)
			seen[item.ID] = true
			if len(items) == maxTitles {
				break
			}
		}
		if len(items) == maxTitles {
			break
		}
	}
	states, err := s.userData.Get(ctx, user.ID, ids)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(item Item) bool { return states[item.ID].Played }), nil
}
