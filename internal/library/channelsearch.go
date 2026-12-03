package library

import (
	"context"

	"github.com/moodiness/polyfin/internal/accounts"
)

// SearchChannels lists the user's live TV channels, as Channels lists and
// numbers them, whose name, as administrators may have changed it, holds
// reports, the first limit of them, all of them when limit is negative. It
// describes and records the channels it finds, which apps open next, and
// no other: a search tests every channel's name but lists a few, and
// Channels records the others as it lists them.
func (s *Service) SearchChannels(ctx context.Context, user accounts.User, holds func(name string) bool, limit int) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	l := s.lineup(ctx, v)
	set := s.overridesNow()
	var found []int
	for i, e := range l.entries {
		if limit >= 0 && len(found) >= limit {
			break
		}
		name := l.name(e)
		if o, ok := set.fields[e.id]; ok && o.Name != nil {
			name = *o.Name
		}
		if holds(name) {
			found = append(found, i)
		}
	}
	items, records := l.describe(ctx, found)
	return s.overridden(items), s.save(ctx, records)
}
