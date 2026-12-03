package library

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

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
// has pg_trgm. The read is planned for the term each time: a plan made once
// for any term cannot tell a rare one, and reads the whole guide. It finds
// the programmes alone, then their channels (see searchedProgrammes). The
// column is folded by Polyfin, not by PostgreSQL, whose lower case and
// accents differ from Go's: the programmes stored without it, before
// Polyfin kept it, and those an archive keeps, which are copied without,
// are folded by foldGuideTitles after each guide's download and before any
// search reads them, never at an idle guide check, which sends its checks
// only. The search's own test still decides which programmes are kept, as
// for the Native EPG's programmes and those of the channels Polyfin airs.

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

// searchedProgrammes reads the programmes of the current downloads of the
// guides $1 whose folded title holds $2, that overlap [$3, $4) and start
// at $5 or later, by start, $6 of them at most, all with NULL, of the
// guide channels $7, of every one with NULL. It names no channel:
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
	ORDER BY p.starts_at LIMIT $6`

// searchedPage is how many programmes a search with a limit reads at
// first for each programme it lists, searchedPageMin at the least.
const (
	searchedPage    = 4
	searchedPageMin = 256
)

// fewGuideChannels is how many guide channels a search names at most in
// its read: a user whose channel rule shows few channels reads their
// programmes alone, rather than every channel's matches to keep a few.
const fewGuideChannels = 512

// searchedRead reads, for guidePrograms, the programmes whose folded
// title holds named (see searchedProgrammes) that overlap [from, to): it
// gives add each programme found once for each channel mapped to its
// guide channel, channel i being mapped to guide channel xmltvIDs[i] of
// guide guideIDs[i], by start then channel, in the order before gives
// them, as guidePrograms reads the guide, until full reports that enough
// were kept.
//
// The guide has no index of the starts that a search could read a window
// of the guide by: each read finds every programme of the term through
// the trigram index, whatever its window. So the whole window is read at
// once, by start, page programmes at most, all with 0; a page that holds
// that many, not every one, is read on from the start of its last
// programme, whose others may come next, its programmes of earlier starts
// given, with a page twice as large: a filter that keeps few of the
// programmes read, a category or a channel rule, would otherwise read
// every match again for each page. A page of a single start is read again
// twice as large. The guide channels are named in the read when they are
// fewGuideChannels at most.
func (s *Service) searchedRead(ctx context.Context, guideIDs []accounts.ID, xmltvIDs []string, named string, from, to time.Time, page int,
	before func(a, b int) int, full func() bool, add func(rank int, guide accounts.ID, xmltvID string, p xmltv.Programme)) error {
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
	pattern := containsPattern(named)
	type found struct {
		rank int
		key  guideChannel
		p    xmltv.Programme
	}
	var all []found
	// after is the earliest start the next page reads.
	after := time.Time{}
	for {
		var limit *int
		if page > 0 {
			limit = &page
		}
		rows, err := s.db.Query(ctx, searchedProgrammes, pgx.QueryExecModeDescribeExec, guides, pattern, from, to, after, limit, listed)
		if err != nil {
			return err
		}
		all = all[:0]
		read := 0
		var first, last time.Time
		var p xmltv.Programme
		var key guideChannel
		_, err = pgx.ForEachRow(rows, []any{&key.guide, &key.xmltvID, &p.Start, &p.Stop, &p.Title, &p.SubTitle, &p.Description, &p.Categories,
			&p.Season, &p.Episode, &p.Icon, &p.New, &p.PreviouslyShown}, func() error {
			if read == 0 {
				first = p.Start
			}
			read, last = read+1, p.Start
			for _, rank := range ranks[key] {
				all = append(all, found{rank, key, p})
			}
			return nil
		})
		if err != nil {
			return err
		}
		more := page > 0 && read == page
		if more && first.Equal(last) {
			page *= 2
			continue
		}
		if more {
			// The programmes of the last start are read with the next page.
			all = slices.DeleteFunc(all, func(f found) bool { return f.p.Start.Equal(last) })
		}
		// Read by start, the programmes of one start come in their
		// channels' order.
		slices.SortStableFunc(all, func(a, b found) int { return cmp.Or(a.p.Start.Compare(b.p.Start), before(a.rank, b.rank)) })
		for _, f := range all {
			add(f.rank, f.key.guide, f.key.xmltvID, f.p)
		}
		if !more || full() {
			return nil
		}
		// A filter that keeps few of the programmes read, a category or a
		// channel rule, would read every match again for each page: the
		// next page is twice as large.
		after, page = last, page*2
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
