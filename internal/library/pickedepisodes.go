package library

import (
	"context"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

// EpisodeOutline is what choosing among a series' episodes reads of each
// one, before its item is described: its identifier, where it shows in
// its series' order, whether it is out, when it aired, and when it counts
// as out by its date, as its item tells them (see Item.Outline). Next Up
// chooses one or two episodes of each series of thousands of episodes:
// describing them all to choose made tens of megabytes of items at each
// call.
type EpisodeOutline struct {
	ID           accounts.ID
	Place        Place
	Available    bool
	PremiereDate *time.Time
	// OutAt is when the episode counts as out by its date: its date, or
	// the end of its day for a date without a time (see releasedOn); nil
	// without a date. An addon may tell an episode out or not otherwise:
	// Available says which it is now.
	OutAt *time.Time
}

// Outline is what choosing among episodes reads of an episode (see
// EpisodeOutline). An item's PremiereDate tells no time of day: it counts
// as out at it.
func (i Item) Outline() EpisodeOutline {
	return EpisodeOutline{ID: i.ID, Place: i.ShownPlace(), Available: i.Available, PremiereDate: i.PremiereDate, OutAt: i.PremiereDate}
}

// Outlines are the outlines of episodes, in order.
func Outlines(episodes []Item) []EpisodeOutline {
	outlines := make([]EpisodeOutline, len(episodes))
	for i, episode := range episodes {
		outlines[i] = episode.Outline()
	}
	return outlines
}

// outlinedEpisodes is a series' episodes as orderedEpisodes lists them for a
// view, of no season in particular, before their items are described:
// what describes them, their videos in the order they aired, and where
// each listed episode comes among those, in the series' order, with its
// outline. Its records and items are made from it on demand, the same as
// orderedEpisodes makes them.
type outlinedEpisodes struct {
	series      Item
	shown, meta stremio.Meta
	posters     map[int]string
	layout      *episodeLayout
	words       words
	now         time.Time
	// recorded is what its records keep (see describedSeries).
	recorded seriesRecords
	// aired are the indexes of shown's videos, as aired; listed are the
	// places among aired of the episodes listed, in the series' order,
	// and outlines theirs.
	aired    []int
	listed   []int
	outlines []EpisodeOutline
}

// listedEpisodes lists a series' episodes for v as orderedEpisodes does,
// of no season in particular, with their outlines (see outlinedEpisodes).
func (s *Service) listedEpisodes(ctx context.Context, v view, seriesID accounts.ID) (*outlinedEpisodes, error) {
	series, shown, meta, recorded, err := s.describedSeries(ctx, v, seriesID)
	if err != nil {
		return nil, err
	}
	l := &outlinedEpisodes{series: series, shown: shown, meta: meta, posters: seasonPosters(meta), words: v.words, now: s.now(),
		recorded: recorded, aired: episodeOrder(shown, nil)}
	if !inAiredOrder(ctx) {
		l.layout = s.layoutOf(ctx, series.ID, meta, v.words)
	}
	if l.layout == nil {
		l.listed = make([]int, len(l.aired))
		for i := range l.listed {
			l.listed[i] = i
		}
	} else {
		l.listed, _ = l.layout.arrangement(len(l.aired), func(i int) string { return l.video(i).ID },
			func(i int) accounts.ID { return itemID(seasonKey(shown.ID, int(l.video(i).Season))) }, nil)
	}
	set := s.overridesNow()
	seasons := map[int]Place{}
	l.outlines = make([]EpisodeOutline, len(l.listed))
	for i, at := range l.listed {
		l.outlines[i] = l.outline(set, seasons, at)
	}
	return l, nil
}

// video is the video of the episode at place among aired.
func (l *outlinedEpisodes) video(place int) stremio.Video {
	return l.shown.Videos[l.aired[place]]
}

// outline is the outline of the episode at place among aired, as the item
// orderedEpisodes describes of it tells it, what administrators changed
// included (see overrideSet.outline), without describing it: an item
// takes a kilobyte, and every episode of the series is outlined. seasons
// holds the places of the seasons as aired, by number, made once each.
func (l *outlinedEpisodes) outline(set *overrideSet, seasons map[int]Place, place int) EpisodeOutline {
	video := l.video(place)
	number := int(video.Season)
	season, ok := seasons[number]
	if !ok {
		season = Place{SeasonID: itemID(seasonKey(l.shown.ID, number)), SeasonName: l.words.seasonName(number), Season: number}
		seasons[number] = season
	}
	date := parseDate(video.Released)
	o := EpisodeOutline{ID: itemID(episodeKey(video.ID)), Place: season, Available: releasedOn(video, date, l.now), PremiereDate: date,
		OutAt: outAt(video, date)}
	o.Place.Episode = video.EpisodeNumber()
	if l.layout != nil {
		if p, ok := l.layout.places[video.ID]; ok {
			o.Place = p
		}
	}
	set.outline(&o)
	// A date an administrator set is the day it counts as out.
	if o.PremiereDate != date {
		o.OutAt = o.PremiereDate
	}
	return o
}

// item describes the episode at place among aired, as orderedEpisodes
// lists it, before its length and what administrators changed.
func (l *outlinedEpisodes) item(place int) Item {
	item := episodeItem(l.series, l.shown, l.posters, l.words, l.now, l.video(place))
	if l.layout != nil {
		l.layout.place(&item)
	}
	return item
}

// listedItems describes the episodes of l listed at the given places of
// its outlines, in that order, as orderedEpisodes describes them, with
// what administrators changed.
func (s *Service) listedItems(ctx context.Context, l *outlinedEpisodes, places []int) []Item {
	if len(places) == 0 {
		return nil
	}
	items := make([]Item, len(places))
	for i, place := range places {
		items[i] = l.item(l.listed[place])
	}
	s.episodeLengthsOf(ctx, l.meta.ID, items)
	return s.overridden(items)
}

// records are the records orderedEpisodes makes of the list: of the
// series' seasons, of its episodes as aired, the hidden specials
// included, and of the seasons of its order. With keep set, those of
// the episodes it keeps only.
func (l *outlinedEpisodes) records(keep map[accounts.ID]bool) []record {
	numbers := seasonNumbers(l.meta)
	count := len(l.aired)
	if keep != nil {
		count = min(count, len(keep))
	}
	records := make([]record, 0, len(numbers)+count)
	for _, number := range numbers {
		records = append(records, record{ID: itemID(seasonKey(l.meta.ID, number)), Key: seasonKey(l.meta.ID, number), Kind: KindSeason,
			Addon: &l.recorded.addon, Parent: &l.series.ID, SeriesID: l.meta.ID, Season: number, Poster: l.posters[number],
			Confined: l.recorded.confined})
	}
	// The record of an episode keeps the description's video of the same
	// identifier, the last one of it as orderedEpisodes reads them.
	var videos map[string]int
	// A few selections need no index. A large selection, like a whole
	// series picked by Upcoming, must not scan the list for every video.
	if keep == nil || count > 16 {
		videos = make(map[string]int, len(l.meta.Videos))
		for i, video := range l.meta.Videos {
			videos[video.ID] = i
		}
	}
	described := func(id string) stremio.Video {
		if videos != nil {
			if i, ok := videos[id]; ok {
				return l.meta.Videos[i]
			}
			return stremio.Video{}
		}
		for i := len(l.meta.Videos) - 1; i >= 0; i-- {
			if l.meta.Videos[i].ID == id {
				return l.meta.Videos[i]
			}
		}
		return stremio.Video{}
	}
	for place := range l.aired {
		// In aired order, the outlines already hold every episode's ID.
		// An alternate order can move or omit episodes, including specials.
		var id accounts.ID
		if l.layout == nil {
			id = l.outlines[place].ID
		} else {
			id = itemID(episodeKey(l.video(place).ID))
		}
		if keep != nil && !keep[id] {
			continue
		}
		shown := l.video(place)
		video := described(shown.ID)
		season := itemID(seasonKey(l.shown.ID, int(shown.Season)))
		records = append(records, record{ID: id, Key: episodeKey(video.ID), Kind: KindEpisode, Addon: &l.recorded.addon, Parent: &season,
			SeriesID: l.meta.ID, Season: int(shown.Season), Video: &video, Confined: l.recorded.confined})
	}
	if l.layout != nil {
		records = append(records, l.layout.records(l.series.ID, l.meta.ID)...)
	}
	return records
}

// outAt is when an episode released on date, its Released as read (see
// parseDate), counts as out by that date, as releasedOn reads it: nil
// without a date.
func outAt(video stremio.Video, date *time.Time) *time.Time {
	switch {
	case date == nil:
		return nil
	case len(strings.TrimSpace(video.Released)) == len(time.DateOnly):
		return new(date.AddDate(0, 0, 1))
	}
	return date
}

// PickedEpisodes lists the episodes of each of series as Episodes does,
// those pick keeps of each, given the outlines of all of them in order and
// returning the places of those it keeps among them; a series it cannot
// list is left out. The episodes kept, described in the order pick gives,
// are recorded with the series' seasons before it returns, and the others
// after the request, once per list (see episodeRecording). A home row
// keeps one episode of each of its series, of thousands of episodes, and
// describes only those. It fails when the episodes kept could not be
// recorded.
func (s *Service) PickedEpisodes(ctx context.Context, user accounts.User, series []accounts.ID,
	pick func(series accounts.ID, episodes []EpisodeOutline) []int) (map[accounts.ID][]Item, error) {
	return s.pickedEpisodes(ctx, user, series, func(l *outlinedEpisodes) []int {
		return pick(l.series.ID, l.outlines)
	})
}

func (s *Service) pickedEpisodes(ctx context.Context, user accounts.User, series []accounts.ID,
	pick func(*outlinedEpisodes) []int) (map[accounts.ID][]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	if ctx, err = s.withPreloaded(ctx, series); err != nil {
		return nil, err
	}
	found := s.listAll(ctx, v, series)
	result := make(map[accounts.ID][]Item, len(series))
	for i, id := range series {
		if l := found[i]; l != nil {
			result[id] = s.listedItems(ctx, l, pick(l))
		}
	}
	return result, s.recordPicked(ctx, series, found, func(i int) []accounts.ID {
		ids := make([]accounts.ID, len(result[series[i]]))
		for j, item := range result[series[i]] {
			ids[j] = item.ID
		}
		return ids
	})
}

// listAll lists the episodes of each of series for v, as listedEpisodes
// does, a few at a time; nil for a series it cannot list.
func (s *Service) listAll(ctx context.Context, v view, series []accounts.ID) []*outlinedEpisodes {
	found := make([]*outlinedEpisodes, len(series))
	var g errgroup.Group
	g.SetLimit(6)
	for i, id := range series {
		g.Go(func() error {
			if l, err := s.listedEpisodes(ctx, v, id); err == nil {
				found[i] = l
			}
			return nil
		})
	}
	_ = g.Wait()
	return found
}

// recordPicked records the episodes kept of each of series, which kept
// tells by the series' place, with the series' seasons, and the others
// after ctx ends, once per list (see episodeRecording). found are the
// series' lists, nil for those not listed.
func (s *Service) recordPicked(ctx context.Context, series []accounts.ID, found []*outlinedEpisodes, kept func(i int) []accounts.ID) error {
	var records []record
	later := map[accounts.ID]*outlinedEpisodes{}
	for i, id := range series {
		l := found[i]
		if l == nil {
			continue
		}
		ids := kept(i)
		keep := make(map[accounts.ID]bool, len(ids))
		for _, id := range ids {
			keep[id] = true
		}
		records = append(records, l.records(keep)...)
		if len(keep) < len(l.outlines) {
			later[id] = l
		}
	}
	// The others are recorded after the request, as the series' listing
	// would (see episodeRecording).
	s.recordEpisodesLater(ctx, later)
	return s.save(ctx, records)
}

// SeriesEpisode names an episode of a series.
type SeriesEpisode struct {
	Series, Episode accounts.ID
}

// NextUpEpisodes describes the episodes of picks for user, as Episodes
// describes them, from the descriptions kept: it asks no addon and no
// IPTV provider (see describedOnly), and lists each series once. An episode
// whose series the user cannot reach, or that Polyfin cannot list from
// what it keeps, is missing. Next Up and Upcoming describe the episodes
// they answer this way, recorded once their rows were worked out (see
// nextup.go).
func (s *Service) NextUpEpisodes(ctx context.Context, user accounts.User, picks []SeriesEpisode) (map[accounts.ID]Item, error) {
	if len(picks) == 0 {
		return nil, nil
	}
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	wanted := map[accounts.ID][]accounts.ID{}
	var series []accounts.ID
	for _, p := range picks {
		if _, seen := wanted[p.Series]; !seen {
			series = append(series, p.Series)
		}
		wanted[p.Series] = append(wanted[p.Series], p.Episode)
	}
	ctx = describedOnly(ctx)
	if ctx, err = s.withPreloaded(ctx, series); err != nil {
		return nil, err
	}
	found := s.listAll(ctx, v, series)
	result := make(map[accounts.ID]Item, len(picks))
	for i, id := range series {
		l := found[i]
		if l == nil {
			continue
		}
		var places []int
		for place, outline := range l.outlines {
			if slices.Contains(wanted[id], outline.ID) {
				places = append(places, place)
			}
		}
		for _, item := range s.listedItems(ctx, l, places) {
			result[item.ID] = item
		}
	}
	return result, nil
}
