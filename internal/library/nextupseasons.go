package library

import (
	"context"
	"hash/fnv"
	"iter"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/userdata"
)

// A season may be listed twice, once in the original series and once as
// a series of its own. Use the addon's titles before translation, so the
// viewer's language and the availability of translations don't change
// the result. Changes of display order never move a play to another ID.
type nextUpSeason struct {
	series   accounts.ID
	episodes []EpisodeOutline
	names    []string
}

// seasons yields regular seasons with consecutive numbers, dates and
// distinct titles. A list made up of labels like "Episode 1", "Folge 2"
// or "S01E03" is too weak to identify a season, even on the same day.
func (l *outlinedEpisodes) seasons() iter.Seq2[int64, nextUpSeason] {
	return func(yield func(int64, nextUpSeason) bool) {
		if l == nil || l.layout != nil && l.layout.group != "" {
			return
		}
		for start := 0; start < len(l.outlines); {
			end := start + 1
			for end < len(l.outlines) && l.outlines[end].Place.Season == l.outlines[start].Place.Season {
				end++
			}
			if end-start >= 2 && l.outlines[start].Place.Season > 0 {
				if key, season, ok := l.nextUpSeason(start, end); ok && !yield(key, season) {
					return
				}
			}
			start = end
		}
	}
}

func (l *outlinedEpisodes) nextUpSeason(start, end int) (int64, nextUpSeason, bool) {
	season := nextUpSeason{series: l.series.ID, episodes: l.outlines[start:end]}
	h := fnv.New64a()
	seen := make(map[string]bool)
	var first string
	distinctive := false
	for i, ep := range season.episodes {
		v := &l.meta.Videos[l.aired[l.listed[start+i]]]
		if ep.Place.Episode != i+1 || ep.PremiereDate == nil || len(strings.TrimSpace(v.Released)) < len(time.DateOnly) || v.ID == "" {
			return 0, nextUpSeason{}, false
		}
		title := v.DisplayName()
		name := airedName(title)
		if name == "" || seen[name] {
			return 0, nextUpSeason{}, false
		}
		seen[name] = true
		if !distinctive && descriptiveTitle(title) {
			// A repeated label with a different number is still one
			// title, including forms like "第1話" or "Episode 1 (HD)".
			words := strings.Map(func(r rune) rune {
				if unicode.IsDigit(r) {
					return -1
				}
				return r
			}, name)
			distinctive = first != "" && words != first
			first = words
		}
		season.names = append(season.names, name)
		h.Write([]byte(name))
		h.Write([]byte{0})
	}
	return int64(h.Sum64()), season, distinctive
}

func descriptiveTitle(title string) bool {
	// Numbered placeholders usually have just one word or repeat
	// the season and episode numbers. This also covers non-Latin labels.
	words, numbers := 0, 0
	var letter, digit bool
	for _, r := range title {
		if unicode.IsLetter(r) && !letter {
			words++
		}
		if unicode.IsDigit(r) && !digit {
			numbers++
		}
		letter, digit = unicode.IsLetter(r), unicode.IsDigit(r)
	}
	return words > 0 && numbers == 0 || words > 1 && numbers == 1
}

func (l *outlinedEpisodes) seasonKeys() []int64 {
	var keys []int64
	for key := range l.seasons() {
		keys = append(keys, key)
	}
	return keys
}

// A title key is only a way to avoid loading unrelated series. Verify
// every title and every UTC calendar day before using any of the plays.
func (a nextUpSeason) matches(b nextUpSeason) bool {
	if a.series == b.series || !slices.Equal(a.names, b.names) {
		return false
	}
	for i, x := range a.episodes {
		y := b.episodes[i]
		d := x.PremiereDate.UTC().Truncate(24 * time.Hour).Sub(y.PremiereDate.UTC().Truncate(24 * time.Hour))
		if d < -24*time.Hour || d > 24*time.Hour {
			return false
		}
	}
	return true
}

// nextUpPairs maps episodes in each direction. Three possible listings,
// even two under the same series, leave the match ambiguous.
func nextUpPairs(lists []*outlinedEpisodes, known map[int64]int) map[accounts.ID]accounts.ID {
	seasons := map[int64][]nextUpSeason{}
	counts := map[accounts.ID]int{}
	for _, l := range lists {
		if l == nil {
			continue
		}
		for _, ep := range l.outlines {
			counts[ep.ID]++
		}
		for key, season := range l.seasons() {
			// A third listing may not have qualified for loading on
			// the home row. Count it even when the other two series
			// were loaded for a different season.
			if known != nil && known[key] != 2 {
				continue
			}
			seasons[key] = append(seasons[key], season)
		}
	}
	pairs := map[accounts.ID]accounts.ID{}
	ambiguous := func(e EpisodeOutline) bool { return counts[e.ID] != 1 }
	for _, pair := range seasons {
		if len(pair) != 2 || !pair[0].matches(pair[1]) ||
			slices.ContainsFunc(pair[0].episodes, ambiguous) || slices.ContainsFunc(pair[1].episodes, ambiguous) {
			continue
		}
		for i, x := range pair[0].episodes {
			y := pair[1].episodes[i]
			pairs[x.ID], pairs[y.ID] = y.ID, x.ID
		}
	}
	return pairs
}

// nextUpPlays lasts for one read. In particular undoing a play under
// either series takes effect without invalidating the other series' row.
type nextUpPlays struct {
	other map[accounts.ID]accounts.ID
	data  map[accounts.ID]userdata.Data
}

// advance only skips a consecutive run of confirmed plays. A later play
// in the other series cannot jump over a gap or a resume point here.
// When it advances, the last play on the other listing dates the pick.
func (p nextUpPlays) advance(episodes []EpisodeOutline, place int) (int, *time.Time, bool) {
	var previous *time.Time
	for i := place; i < len(episodes); i++ {
		e := episodes[i]
		if e.Place.Season == 0 {
			continue
		}
		if !e.Available {
			break
		}
		other, ok := p.other[e.ID]
		if !ok || !p.data[other].Played || p.data[e.ID].Position > 0 {
			return i, previous, true
		}
		previous = p.data[other].LastPlayed
	}
	return 0, nil, false
}

// compareNextUp loads only possible matches, in the viewer's own view,
// from kept descriptions. A missing description, lookup failure or an
// excessive number of candidates leaves the original suggestions intact.
func (s *Service) compareNextUp(ctx context.Context, user accounts.User, ids []accounts.ID, one *outlinedEpisodes, known map[int64]int) ([]*outlinedEpisodes, nextUpPlays) {
	if len(ids) == 0 || len(ids) > nextUpInline {
		return nil, nextUpPlays{}
	}
	ctx = InAiredOrder(describedOnly(ctx))
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, nextUpPlays{}
	}
	ctx, err = s.withPreloaded(ctx, ids)
	if err != nil {
		return nil, nextUpPlays{}
	}
	// Comparing base metadata needs neither a translation nor a TMDB
	// episode group. Ignore a series switched to a custom group since
	// its row was prepared.
	v.translators = nil
	lists := s.listAll(ctx, v, ids)
	for i, id := range ids {
		if _, custom := displayOrders[valueOf(s.Overrides(id).DisplayOrder)]; custom {
			lists[i] = nil
		}
	}
	if one != nil {
		lists = append(lists, one)
	}
	other := nextUpPairs(lists, known)
	if len(other) == 0 {
		return nil, nextUpPlays{}
	}
	items := make([]accounts.ID, 0, len(other))
	for id := range other {
		items = append(items, id)
	}
	data, err := s.userData.Get(ctx, user.ID, items)
	if err != nil {
		return nil, nextUpPlays{}
	}
	return lists, nextUpPlays{other, data}
}

// NextUpChoices applies cross-series plays only to Next Up. Upcoming,
// rewatch picks, actual played marks and the saved rows are unchanged.
// With byPlayDate the combined row also follows the other listing's
// last consecutive play. Standalone Next Up keeps its original ranking.
func (s *Service) NextUpChoices(ctx context.Context, user accounts.User, byPlayDate bool) ([]NextUpSeries, error) {
	states, err := s.NextUp(ctx, user)
	if err != nil {
		return nil, err
	}
	counts := map[int64]int{}
	for _, n := range states {
		for _, key := range n.seasonKeys {
			counts[key]++
		}
	}
	var ids []accounts.ID
	var indices []int
	for i, n := range states {
		if slices.ContainsFunc(n.seasonKeys, func(key int64) bool { return counts[key] == 2 }) {
			ids = append(ids, n.Series)
			indices = append(indices, i)
		}
	}
	lists, plays := s.compareNextUp(ctx, user, ids, nil, counts)
	for i, l := range lists {
		n := &states[indices[i]]
		if l == nil || n.Next == nil {
			continue
		}
		at := slices.IndexFunc(l.outlines, func(ep EpisodeOutline) bool { return ep.ID == *n.Next })
		if at < 0 {
			continue
		}
		if j, previous, ok := plays.advance(l.outlines, at); ok {
			if byPlayDate && j > at {
				n.NextDate = previous
			}
			n.Next = &l.outlines[j].ID
			n.Alternate = plays.other[*n.Next]
		} else {
			n.Next = nil
		}
	}
	return states, nil
}

// seriesPlays checks the series page's pick. The page can open before
// the first read of the home row, so include newly changed rows too.
func (s *Service) seriesPlays(ctx context.Context, user accounts.User, l *outlinedEpisodes) nextUpPlays {
	keys := l.seasonKeys()
	if len(keys) == 0 {
		return nextUpPlays{}
	}
	rows, err := s.db.Query(ctx, `SELECT series_id FROM next_up_series
		WHERE user_id = $1 AND series_id <> $2 AND (season_keys && $3::bigint[] OR (stale AND check_at IS NULL))
		LIMIT $4`, user.ID, l.series.ID, keys, nextUpInline+1)
	if err != nil {
		return nextUpPlays{}
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[accounts.ID])
	if err != nil {
		return nextUpPlays{}
	}
	_, plays := s.compareNextUp(ctx, user, ids, l, nil)
	return plays
}

// SeriesNextUp lists a series page's picks by play date, checking
// alternate listings only for its next unplayed episode. A rewatch
// always follows the plays recorded under this series.
func (s *Service) SeriesNextUp(ctx context.Context, user accounts.User, id accounts.ID, data map[accounts.ID]userdata.Data, resumable, rewatching bool) ([]Item, error) {
	listed, err := s.pickedEpisodes(ctx, user, []accounts.ID{id}, func(l *outlinedEpisodes) []int {
		var picked []int
		place, date, ok := NextEpisode(l.outlines, data, resumable)
		if ok {
			plays := s.seriesPlays(ctx, user, l)
			if next, _, found := plays.advance(l.outlines, place); found && (resumable || data[l.outlines[next].ID].Position == 0) {
				picked = append(picked, next)
			}
		}
		if rewatching {
			if next, at, found := RewatchEpisode(l.outlines, data); found {
				picked = append(picked, next)
				if len(picked) == 2 && at != nil && (date == nil || at.After(*date)) {
					picked[0], picked[1] = picked[1], picked[0]
				}
			}
		}
		return picked
	})
	return listed[id], err
}
