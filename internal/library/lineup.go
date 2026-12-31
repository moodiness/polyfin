package library

import (
	"cmp"
	"context"

	"golang.org/x/sync/errgroup"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

// A view's channels are thousands for some IPTV sources, of which a
// request shows few: a page of the guide, the channels a search finds,
// the channel an app opens. lineup lists them as channels does, in order
// and numbered, but describes a channel as an item only once a request
// needs it, and makes the record that finds it again only for those it
// saves: an item and its record weigh about 1.5 KB, which every request
// otherwise made and dropped for each channel.

// manyChannels is the number of channels past which a read of what Polyfin
// keeps of some channels, their guide mappings or icons, reads that of
// their catalogs whole: planning an array of thousands of identifiers takes
// longer than reading every row of the catalogs.
const manyChannels = 64

// lineup is the channels of a view, in order (see channels).
type lineup struct {
	s *Service
	v view
	// lists are the entries of each of v.channels' catalogs, as read.
	lists   [][]stremio.Meta
	entries []lineupEntry
	// The sections required to ask for a day of Native EPG, by catalog.
	guideSections [][]guideSection
	// Optional section labels for visible channels, never access keys.
	sections map[accounts.ID][]string
}

// lineupEntry is a channel of a lineup: the entry at of the catalog of
// v.channels[src], or the channel Polyfin airs v.virtual[at] when src is
// -1, with its number and its group.
type lineupEntry struct {
	id        accounts.ID
	src, at   int
	number    int
	group     string
	stremioID string
}

// placedEntry is a channel of the catalogs as lineup orders them: out
// while the view leaves it out, which still takes its place, and its
// place among the channel groups' channels (see stremio.Meta.GroupRank).
type placedEntry struct {
	lineupEntry
	out  bool
	rank int
}

// lineup lists the channels of a view (see channels), describing none.
// The channels the channel groups place come first, in their order, then
// the others in their catalogs' order; a channel takes the number its
// group or its source gives it, else its place. A channel whose Show in
// apps is off is left out but keeps its place, as one the user's channel
// rule hides, unless the listing is a recording's (see ForRecordings).
func (s *Service) lineup(ctx context.Context, v view, withGenres bool) *lineup {
	l := &lineup{s: s, v: v, lists: make([][]stremio.Meta, len(v.channels)), guideSections: make([][]guideSection, len(v.channels))}
	var complete []bool
	if withGenres {
		complete = make([]bool, len(v.channels))
	}
	var group errgroup.Group
	group.SetLimit(catalogFetches)
	for i, src := range v.channels {
		group.Go(func() error {
			metas, all, err := s.liveChannelList(ctx, v, src, &l.guideSections[i])
			if all && err == nil && src.guides > 0 && !own(src.addon.addon) {
				s.checkGuideLineup(ctx, src, metas)
			}
			if withGenres {
				complete[i] = all
			}
			if err != nil && ctx.Err() == nil {
				s.logger.Warn("A live TV catalog could not be listed", "addon", src.addon.addon.LogName(), "catalog", src.catalog.ID, "error", err)
			}
			l.lists[i] = metas
			return nil
		})
	}
	_ = group.Wait()
	l.order(!forRecordings(ctx))
	if withGenres {
		l.readSectionGenres(ctx, complete)
	}
	return l
}

// order applies the viewer's channel rules, removes duplicates and
// numbers the channels, using only the supplied catalogs.
func (l *lineup) order(hiding bool) {
	v := l.v
	total := len(v.virtual)
	for _, metas := range l.lists {
		total += len(metas)
	}
	// Ranks are dense from 1 among the channels the groups place.
	maxRank := 0
	for _, metas := range l.lists {
		for at := range metas {
			maxRank = max(maxRank, metas[at].GroupRank)
		}
	}
	l.entries = make([]lineupEntry, 0, total)
	place := 0
	// add lists a channel of the catalogs, by its place, unless out.
	add := func(e lineupEntry, out bool) {
		place++
		if out {
			return
		}
		if e.number <= 0 {
			e.number = place
		}
		l.entries = append(l.entries, e)
	}
	var placed []placedEntry
	if maxRank > 0 {
		placed = make([]placedEntry, 0, total)
	}
	seen := make(map[string]bool, total)
	for i, metas := range l.lists {
		src := v.channels[i]
		for at := range metas {
			meta := &metas[at]
			if meta.ID == "" || seen[meta.ID] {
				continue
			}
			group, _ := channelGroup(src, *meta)
			out := !v.allowsChannel(src, group, meta.ID)
			if !out {
				seen[meta.ID] = true
			}
			e := lineupEntry{id: itemID(channelKey(meta.ID)), src: i, at: at, number: meta.ChannelNumber, group: group, stremioID: meta.ID}
			out = out || hiding && meta.Hidden
			if placed == nil {
				add(e, out)
			} else {
				placed = append(placed, placedEntry{lineupEntry: e, out: out, rank: meta.GroupRank})
			}
		}
	}
	if placed != nil {
		// The channels of the groups by their place among them, then the
		// others in their order. byRank holds each ranked entry's index
		// in placed, plus one. Two entries share a rank only when the
		// sources' lists were read across a change of the groups: the
		// one displaced follows the ranked ones, not left out.
		byRank := make([]int32, maxRank+1)
		var spilled []placedEntry
		for i, p := range placed {
			if p.rank > 0 {
				if j := byRank[p.rank]; j > 0 {
					spilled = append(spilled, placed[j-1])
				}
				byRank[p.rank] = int32(i + 1)
			}
		}
		for _, i := range byRank {
			if i > 0 {
				add(placed[i-1].lineupEntry, placed[i-1].out)
			}
		}
		for _, p := range spilled {
			add(p.lineupEntry, p.out)
		}
		for _, p := range placed {
			if p.rank == 0 {
				add(p.lineupEntry, p.out)
			}
		}
	}
	for at, c := range v.virtual {
		place++
		l.entries = append(l.entries, lineupEntry{id: itemID(channelKey(c.StremioID())), src: -1, at: at, number: place,
			stremioID: c.StremioID()})
	}
}

// recordingsKey marks the context of the recordings' listings and plays.
type recordingsKey struct{}

// ForRecordings marks ctx as the recordings': their listings and plays
// find the channels whose Show in apps is off, which still record.
func ForRecordings(ctx context.Context) context.Context {
	return context.WithValue(ctx, recordingsKey{}, true)
}

func forRecordings(ctx context.Context) bool {
	recording, _ := ctx.Value(recordingsKey{}).(bool)
	return recording
}

// describe describes the channels at indexes of l's entries, in that
// order, as items, with their records. A channel without a logo shows the
// icon of the guide channel it is mapped to (see guideIcons), read for
// those described only.
func (l *lineup) describe(ctx context.Context, indexes []int) ([]Item, []record) {
	icons := make([]map[accounts.ID]string, len(l.lists))
	bare := make([][]accounts.ID, len(l.lists))
	for _, i := range indexes {
		e := l.entries[i]
		if e.src >= 0 {
			if meta := &l.lists[e.src][e.at]; meta.Poster == "" && meta.Logo == "" {
				bare[e.src] = append(bare[e.src], e.id)
			}
		}
	}
	var group errgroup.Group
	group.SetLimit(catalogFetches)
	for i, ids := range bare {
		if len(ids) == 0 {
			continue
		}
		src := l.v.channels[i]
		group.Go(func() error {
			var err error
			if icons[i], err = l.s.guideIcons(ctx, src, ids); err != nil && ctx.Err() == nil {
				l.s.logger.Warn("A live TV catalog's guide icons could not be read", "addon", src.addon.addon.LogName(), "catalog", src.catalog.ID,
					"error", err)
			}
			return nil
		})
	}
	_ = group.Wait()
	items := make([]Item, 0, len(indexes))
	records := make([]record, 0, len(indexes))
	for _, i := range indexes {
		e := l.entries[i]
		if e.src < 0 {
			c := l.v.virtual[e.at]
			item := virtualChannelItem(c, e.number)
			items, records = append(items, item), append(records, virtualChannelRecord(c, item, e.number))
			continue
		}
		src := l.v.channels[e.src]
		meta := l.lists[e.src][e.at]
		if meta.Type == "" {
			meta.Type = src.catalog.Type
		}
		if meta.Poster == "" && meta.Logo == "" {
			meta.Logo = icons[e.src][e.id]
		}
		addon := src.addon.addon.ID
		item := l.s.channelItem(meta, e.number, l.v.country)
		if genres := l.sections[e.id]; genres != nil {
			item.Genres = genres
		}
		items = append(items, item)
		records = append(records, record{ID: item.ID, Key: channelKey(meta.ID), Kind: KindChannel, Addon: &addon,
			CatalogType: src.catalog.Type, CatalogID: src.catalog.ID, Meta: &meta, Number: e.number, GuideNumber: meta.GuideNumber,
			ChannelGroup: e.group, Confined: src.addon.confined})
	}
	return items, records
}

// all describes every channel of l.
func (l *lineup) all(ctx context.Context) ([]Item, []record) {
	indexes := make([]int, len(l.entries))
	for i := range indexes {
		indexes[i] = i
	}
	return l.describe(ctx, indexes)
}

// outline is the channel at index of l's entries as a listing of its
// programmes orders and keeps them, by its identifiers and number, until
// fill describes it whole.
func (l *lineup) outline(index int) Item {
	e := l.entries[index]
	if e.src < 0 {
		return virtualChannelItem(l.v.virtual[e.at], e.number)
	}
	meta := &l.lists[e.src][e.at]
	return Item{ID: e.id, Kind: KindChannel, Number: l.number(e), Available: true,
		StremioType: cmp.Or(meta.Type, l.v.channels[e.src].catalog.Type), StremioID: meta.ID, linked: meta.Linked}
}

// fill describes the channels of programs, outlined until then (see
// outline), in place: the programmes of a channel share its item, which
// nothing else holds. It returns the records of the channels.
func (l *lineup) fill(ctx context.Context, programs []Item) []record {
	at := make(map[string]int, len(l.entries))
	for i, e := range l.entries {
		at[e.stremioID] = i
	}
	described := map[string]int{}
	var indexes []int
	for n := range programs {
		id := programs[n].Channel.StremioID
		if _, ok := described[id]; ok {
			continue
		}
		if i, ok := at[id]; ok {
			described[id] = len(indexes)
			indexes = append(indexes, i)
		}
	}
	items, records := l.describe(ctx, indexes)
	filled := map[*Item]bool{}
	for i := range programs {
		channel := programs[i].Channel
		if filled[channel] {
			continue
		}
		if n, ok := described[channel.StremioID]; ok {
			filled[channel] = true
			*channel = items[n]
		}
	}
	return records
}

// name is the name of the channel of entry e, as its item gives it.
func (l *lineup) name(e lineupEntry) string {
	if e.src < 0 {
		return l.v.virtual[e.at].Name
	}
	return itemName(l.lists[e.src][e.at].Name)
}

// ChannelLineup is a user's channels, in the order and with the numbers
// Channels gives them, which it describes a part at a time (see
// ChannelLineup.Describe).
type ChannelLineup struct{ l *lineup }

// ChannelLineup lists the user's channels as Channels does, but describes
// and records none of them: a guide lists hundreds of channels a page at
// a time, out of thousands. Only a category picker or filter needs
// optional sections from an addon that omitted the channels' genres.
func (s *Service) ChannelLineup(ctx context.Context, user accounts.User, withGenres bool) (ChannelLineup, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return ChannelLineup{}, err
	}
	return ChannelLineup{s.lineup(ctx, v, withGenres)}, nil
}

// IDs lists the identifiers of the channels, in order.
func (c ChannelLineup) IDs() []accounts.ID {
	ids := make([]accounts.ID, len(c.l.entries))
	for i, e := range c.l.entries {
		ids[i] = e.id
	}
	return ids
}

// Describe describes the channels of ids, those of the lineup, in that
// order, as Channels describes them, and records them: apps find the
// channels an answer shows again by their identifiers.
func (c ChannelLineup) Describe(ctx context.Context, ids []accounts.ID) ([]Item, error) {
	at := make(map[accounts.ID]int, len(c.l.entries))
	for i, e := range c.l.entries {
		at[e.id] = i
	}
	indexes := make([]int, 0, len(ids))
	for _, id := range ids {
		if i, ok := at[id]; ok {
			indexes = append(indexes, i)
		}
	}
	items, records := c.l.describe(ctx, indexes)
	return c.l.s.overridden(items), c.l.s.save(ctx, records)
}
