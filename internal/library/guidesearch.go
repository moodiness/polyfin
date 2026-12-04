package library

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/xmltv"
)

// Programme searches.
//
// A search for programmes keeps those whose name, folded as searches fold
// text (iptv.Fold: lower case, without accents), holds the folded term. The
// programmes of XMLTV guides are many, a week of every channel: rather than
// reading them all and testing each name, the guide's programmes keep their
// folded title (live_guide_programmes.search), written as a guide is stored,
// which the read tests with LIKE, served by a trigram index where the server
// has pg_trgm. The read is planned for the term each time, as an unnamed
// statement whose description alone is kept (QueryExecModeCacheDescribe),
// in one round trip: a plan made once for any term cannot tell a rare one,
// and reads the whole guide. It finds the programmes alone, then their
// channels (see searchedProgrammes). The column is folded by Polyfin, not
// by PostgreSQL, whose lower case and accents differ from Go's: the
// programmes stored without it, before Polyfin kept it, and those an
// archive keeps, which are copied without, are folded by foldGuideTitles
// after each guide's download and before any search reads them, never at
// an idle guide check, which sends its checks only. The search's own test
// still decides which programmes are kept, as for the Native EPG's
// programmes and those of the channels Polyfin airs.

// programmeNamesKey marks the context of a listing of programmes that keeps
// only those whose folded name holds a text (see WithProgrammeNames).
type programmeNamesKey struct{}

// WithProgrammeNames marks a listing of programmes (see Guide) whose Keep
// keeps no programme but those whose name, folded (see iptv.Fold), holds
// folded: the XMLTV guides are then read for those alone. An empty text
// marks nothing.
func WithProgrammeNames(ctx context.Context, folded string) context.Context {
	if folded == "" {
		return ctx
	}
	return context.WithValue(ctx, programmeNamesKey{}, folded)
}

// programmeNames returns the folded text a listing's programmes' names
// hold, if WithProgrammeNames marked it.
func programmeNames(ctx context.Context) (string, bool) {
	folded, ok := ctx.Value(programmeNamesKey{}).(string)
	return folded, ok && folded != ""
}

// containsPattern is the LIKE pattern of the texts that hold text.
func containsPattern(text string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(text) + "%"
}

// categoriesPattern is the regular expression, PostgreSQL's, of the texts
// that hold one of words whatever their case, nil without words: each
// letter matches every letter Go folds as it (unicode.SimpleFold), the
// Kelvin sign as a k, and the letters strings.ToLower lowers to it, İ for
// i, which the database's own case folding, its collation's, may not.
func categoriesPattern(words []string) *string {
	if len(words) == 0 {
		return nil
	}
	var b strings.Builder
	for i, word := range words {
		if i > 0 {
			b.WriteByte('|')
		}
		for _, r := range word {
			switch {
			case unicode.SimpleFold(r) != r:
				b.WriteByte('[')
				for f := r; ; {
					b.WriteRune(f)
					if f = unicode.SimpleFold(f); f == r {
						break
					}
				}
				// strings.ToLower lowers İ (U+0130) to i, outside i's
				// fold orbit: the only letter it lowers so.
				if unicode.ToLower(r) == 'i' {
					b.WriteRune('İ')
				}
				b.WriteByte(']')
			case unicode.IsLetter(r) || unicode.IsDigit(r):
				b.WriteRune(r)
			default:
				b.WriteByte('\\')
				b.WriteRune(r)
			}
		}
	}
	pattern := b.String()
	return &pattern
}

// searchedProgrammes reads the programmes of the current downloads of the
// guides $1 whose folded title holds $2, that overlap [$3, $4) and start
// at $5 or later, by start, $6 of them at most, all with NULL, of the
// guide channels $7, of every one with NULL, one of whose categories
// matches $8, any with NULL (see categoriesPattern): the categories are
// matched joined by a character no category name holds, in one test per
// programme, which keeps the plan of a read without categories, where a
// test of each category was a subplan per programme that moved a short
// word's read to the whole trigram index. It names no channel:
// guidePrograms finds the channels of the programmes it reads (see
// searchedRead). Planned with the channels, the read misjudged how many
// channels the guides hold, and for some of the planner's samples of the
// guide (ANALYZE) probed each channel's programmes rather than the
// trigram index; and planning thousands of channels took 2 to 3 ms,
// longer than the read itself.
const searchedProgrammes = `SELECT p.guide_id, p.xmltv_id, p.starts_at, p.ends_at, p.title, p.subtitle, p.description,
	p.categories, coalesce(p.season, 0), coalesce(p.episode, 0), p.icon, p.is_new, p.previously_shown
	FROM live_guide_programmes p JOIN live_guides g ON g.id = p.guide_id AND g.generation = p.generation
	WHERE p.guide_id = ANY($1::uuid[]) AND p.search LIKE $2 AND p.ends_at > $3 AND p.starts_at < $4 AND p.starts_at >= $5
		AND ($7::text[] IS NULL OR p.xmltv_id = ANY($7::text[]))
		AND ($8::text IS NULL OR array_to_string(p.categories, E'\x01') ~ $8::text)
	ORDER BY p.starts_at LIMIT $6`

// searchedPage is how many programmes a search with a limit reads at
// first for each programme it lists, searchedPageMin at the least.
const (
	searchedPage    = 4
	searchedPageMin = 256
)

// searchedMargin is how many more programmes than its filter's share of
// those read promise a search reads with its next page.
const searchedMargin = 2

// fewGuideChannels is how many guide channels a search names at most in
// its read: a user whose channel rule shows few channels reads their
// programmes alone, rather than every channel's matches to keep a few.
const fewGuideChannels = 512

// searchedRead reads, for guidePrograms, the programmes whose folded
// title holds named (see searchedProgrammes) that overlap [q.From, q.To)
// and have one of q.Categories: it gives add each programme found once
// for each channel mapped to its guide channel, channel i being mapped to
// guide channel xmltvIDs[i] of guide guideIDs[i], by start then channel,
// in the order before gives them, as guidePrograms reads the guide, until
// kept reports that q.Limit were kept, all of them without a limit.
//
// The guide has no index of the starts that a search could read a window
// of the guide by: each read finds every programme of the term through
// the trigram index, whatever its window. So the whole window is read at
// once, by start, a page at a time (see searchedPage); a page that holds
// that many, not every one, is read on from the start of its last
// programme, whose others may come next, its programmes of earlier starts
// given. The next page is as large as the share of the programmes read
// that the filter kept, a category or a channel rule, promises for those
// still to find, searchedMargin times over, twice the last page at the
// least; a filter that kept none of them reads the rest whole: each page
// reads every match again, and a selective filter would otherwise read
// many. A page of a single start is read again twice as large. The guide
// channels are named in the read when they are fewGuideChannels at most.
//
// A search with categories reads its first page as one without, and
// sends its categories (see categoriesPattern) with the next pages only:
// on a guide whose programmes carry categories, the first page mostly
// holds those wanted, and the categories' test, on every match, costs
// more than the programmes it spares. A guide whose full first page
// held no category is kept as bare (see bareGuides): the next searches
// of bare guides send their categories from the first page, which then
// reads the few programmes that have them, or none, in one read. So do
// searches without a limit, which read every match.
func (s *Service) searchedRead(ctx context.Context, guideIDs []accounts.ID, xmltvIDs []string, named string, q GuideQuery,
	before func(a, b int) int, kept func() int, add func(rank int, guide accounts.ID, xmltvID string, p xmltv.Programme)) error {
	type guideChannel struct {
		guide   accounts.ID
		xmltvID string
	}
	ranks := make(map[guideChannel][]int, len(guideIDs))
	var guides []accounts.ID
	var listed []string
	inList := map[string]bool{}
	for i, guide := range guideIDs {
		key := guideChannel{guide, xmltvIDs[i]}
		if len(listed) <= fewGuideChannels && !inList[xmltvIDs[i]] {
			inList[xmltvIDs[i]] = true
			listed = append(listed, xmltvIDs[i])
		}
		ranks[key] = append(ranks[key], i)
		if !slices.Contains(guides, guide) {
			guides = append(guides, guide)
		}
	}
	if len(listed) > fewGuideChannels {
		listed = nil
	}
	stored := s.guidesStored.Load()
	pattern, categories, limit := containsPattern(named), categoriesPattern(q.Categories), max(q.Limit, 0)
	page := 0
	if limit > 0 {
		page = max(searchedPage*limit, searchedPageMin)
	}
	// filter is the categories the read sends.
	var filter *string
	if categories != nil && (page == 0 || s.bareGuidesHold(stored, guides)) {
		filter = categories
	}
	type found struct {
		rank int
		key  guideChannel
		p    xmltv.Programme
	}
	// start holds the programmes of one start, as read: a page is read by
	// start, and only the programmes of a start come in their channels'
	// order.
	var start []found
	give := func() {
		slices.SortStableFunc(start, func(a, b found) int { return before(a.rank, b.rank) })
		for _, f := range start {
			add(f.rank, f.key.guide, f.key.xmltvID, f.p)
		}
		start = start[:0]
	}
	// after is the earliest start the next page reads; given, how many
	// programmes the pages before gave; categorised, whether one of the
	// programmes read had a category.
	after, given, categorised := time.Time{}, 0, false
	for {
		var pageLimit *int
		if page > 0 {
			pageLimit = &page
		}
		rows, err := s.db.Query(ctx, searchedProgrammes, pgx.QueryExecModeCacheDescribe, guides, pattern, q.From, q.To, after, pageLimit, listed,
			filter)
		if err != nil {
			return err
		}
		start = start[:0]
		read := 0
		var first, last time.Time
		var p xmltv.Programme
		var key guideChannel
		_, err = pgx.ForEachRow(rows, []any{&key.guide, &key.xmltvID, &p.Start, &p.Stop, &p.Title, &p.SubTitle, &p.Description, &p.Categories,
			&p.Season, &p.Episode, &p.Icon, &p.New, &p.PreviouslyShown}, func() error {
			switch {
			case read == 0:
				first = p.Start
			case !p.Start.Equal(last):
				given += len(start)
				give()
			}
			read, last, categorised = read+1, p.Start, categorised || len(p.Categories) > 0
			for _, rank := range ranks[key] {
				start = append(start, found{rank, key, p})
			}
			return nil
		})
		if err != nil {
			return err
		}
		if page == 0 || read < page {
			give()
			return nil
		}
		if first.Equal(last) {
			page *= 2
			continue
		}
		// The programmes of the last start are read with the next page.
		k := kept()
		if k >= limit {
			return nil
		}
		if filter == nil && categories != nil {
			if !categorised {
				s.keepBareGuides(stored, guides)
			}
			filter = categories
		}
		if k == 0 {
			page = 0
		} else {
			page = max(page*2, (limit-k)*given/k*searchedMargin)
		}
		after = last
	}
}

// bareGuides keeps the guides a search found bare, the full first page it
// read of their programmes holding no category, while guidesStored
// counted stored (see searchedRead). A guide found bare is only read
// differently, never answered differently: a download stored by another
// server, which guidesStored does not count, only has a search read its
// first page with its categories' test.
type bareGuides struct {
	mu     sync.Mutex
	stored uint64
	ids    map[accounts.ID]bool
}

// bareGuidesHold reports whether every one of guides was found bare
// while guidesStored counted stored.
func (s *Service) bareGuidesHold(stored uint64, guides []accounts.ID) bool {
	bare := &s.bareGuides
	bare.mu.Lock()
	defer bare.mu.Unlock()
	return bare.stored == stored && bare.ids != nil && !slices.ContainsFunc(guides, func(id accounts.ID) bool { return !bare.ids[id] })
}

// keepBareGuides keeps guides, found bare while guidesStored counted
// stored, unless it moved since.
func (s *Service) keepBareGuides(stored uint64, guides []accounts.ID) {
	bare := &s.bareGuides
	bare.mu.Lock()
	defer bare.mu.Unlock()
	if s.guidesStored.Load() != stored {
		return
	}
	if bare.stored != stored || bare.ids == nil {
		bare.stored, bare.ids = stored, map[accounts.ID]bool{}
	}
	for _, id := range guides {
		bare.ids[id] = true
	}
}

// foldTitlesBatch bounds the titles each step of foldGuideTitles folds.
const foldTitlesBatch = 5000

// foldGuideTitles writes the folded title of the guides' programmes that
// have none yet (see above), a batch of titles at a time; with none, it
// reads only the index of those (live_guide_programmes_unfolded). Once it
// found none, it reads nothing until a guide download stores programmes
// again (see guideWrites).
func (s *Service) foldGuideTitles(ctx context.Context) error {
	if s.guidesFolded.Load() == s.guideWrites.Load()+1 {
		return nil
	}
	_, err, _ := s.flight.Do("fold guide titles", func() (any, error) {
		writes := s.guideWrites.Load()
		for {
			rows, err := s.db.Query(ctx, `SELECT DISTINCT title FROM live_guide_programmes WHERE search IS NULL LIMIT $1`, foldTitlesBatch)
			if err != nil {
				return nil, err
			}
			titles, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return nil, err
			}
			if len(titles) == 0 {
				s.guidesFolded.Store(writes + 1)
				return nil, nil
			}
			folded := make([]string, len(titles))
			for i, title := range titles {
				folded[i] = iptv.Fold(title)
			}
			if _, err := s.db.Exec(ctx, `UPDATE live_guide_programmes p SET search = f.search
				FROM unnest($1::text[], $2::text[]) AS f (title, search) WHERE p.search IS NULL AND p.title = f.title`, titles, folded); err != nil {
				return nil, err
			}
		}
	})
	return err
}
