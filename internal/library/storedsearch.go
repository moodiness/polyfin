package library

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/unicode/norm"
)

// Searches find the movies and series Polyfin keeps too, asking no addon:
// those the catalogs of the user's addons listed, in their libraries,
// home rows or searches, as Polyfin recorded them (see record), read
// through the indexes of their names (see migrations 0220 and 0299).
// They answer at once, while the addons search: a title a library listed
// lately that no search catalog finds, or that an addon too slow for the
// search would have found, is found still. A local folder's and an IPTV
// source's titles are left to their own search catalogs, which read their
// stored lists. What the user does not reach, hid, may not see, or waits
// for the digital release of is left out, as from every listing; the kept
// titles are judged by what is known of them, starting no lookup, so that
// the addons' titles of the same request keep every lookup they need.

// storedSearchBound bounds a search of the stored titles: one past it
// finds none, and the search answers with what the addons found.
const storedSearchBound = 500 * time.Millisecond

// storedNearBound bounds the second read of a search of the stored
// titles (see storedTitles): for a word of five letters, of nine or
// more, or for several words, it reads every stored title, which a
// search whose addons answered would wait for. The database stops the
// read at it (statement_timeout), keeping the connection, which a
// context's deadline would close with the read still running.
const storedNearBound = 150 * time.Millisecond

// storedSearchReads is how many titles holding the words of the term a
// search of the stored titles reads at most, before picking those named
// most like it: a word as common as "the" matches thousands, each read
// from its row. A title named as the term is read apart, always.
const storedSearchReads = 1000

// maxIndexedName is the longest name, in bytes, the index of the stored
// titles' names by their bytes holds (see migration 0299): names are cut
// at that length as Polyfin keeps them, but those kept before may be
// longer.
const maxIndexedName = 1 << 10

// minStoredWord is the fewest characters a word of the term has for the
// stored titles to be searched by it: the index of the names' trigrams
// serves words of three characters or more. A term without such a word
// finds the stored titles whose name starts with it, or one of its words.
const minStoredWord = 3

// maxStoredWords bounds the words a search of the stored titles matches,
// the longest ones.
const maxStoredWords = 6

// storedTerm is a term as the stored names are searched by it: in its
// compatibility form (NFKC), such as full-width letters as letters, in
// lower case, as the index holds names, accents kept.
func storedTerm(term string) string {
	return strings.ToLower(strings.TrimSpace(norm.NFKC.String(term)))
}

// storedWords are the words of a stored term (see storedTerm) the stored
// titles are searched by, apart where the ranking parts them (see
// iptv.FoldName), the longest first (see minStoredWord, maxStoredWords).
func storedWords(term string) []string {
	words := strings.FieldsFunc(term, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
	words = slices.DeleteFunc(words, func(word string) bool { return utf8.RuneCountInString(word) < minStoredWord })
	slices.SortFunc(words, func(a, b string) int {
		return cmp.Or(cmp.Compare(utf8.RuneCountInString(b), utf8.RuneCountInString(a)), strings.Compare(a, b))
	})
	words = slices.Compact(words)
	return words[:min(len(words), maxStoredWords)]
}

// letterOrDigit reports whether r is a letter or a digit, of any script.
func letterOrDigit(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// storedTitles returns up to count of the stored movies and series of the
// given kinds that the term finds: named as it, holding every word it is
// searched by (see storedWords), or, without such a word, with a word
// starting with it, without regard to case. The term is read in its
// compatibility form and as typed, so that both a full-width "ＶＥＬＭＯＲ"
// and a "9½" a name holds find it. Those named as the term come first,
// then those starting with it, those with the most words starting a word
// of their name, then those listed last; those matching no word of it
// (see searchTerm) are left out, but, when within is set, as for the
// share search, those holding a long word of it within one of theirs
// (see holdsWithin): a compound in the share search, mostly another word
// in a search ("Mother" for "other"). A term without a letter or a digit
// finds none: the index of names could not serve it. Those the user does
// not reach, has hidden, may not see, or waits for the digital release of
// are left out, as far as it is known: a title whose rating, genres or
// release is not known yet is left out, without a lookup.
//
// A term that finds none this way is searched once more, without the
// article it starts with (see withoutArticle), its words of minNearWord
// letters or more held nearly too (see nearPatterns): a name holding each
// word as typed or misspelt (see holdsNearly), within storedNearBound.
// Only then: a search that finds titles costs no second read, and a word
// some name holds as typed is a word, whose near misses are mostly other
// words ("velmor" and "velmar"). So once the article is left out, the
// names holding the words as typed leave out the near misses. Those found
// so match the term less than any holding its words as typed would (see
// match).
func (s *Service) storedTitles(ctx context.Context, v view, term string, kinds []Kind, count int, within bool) ([]record, error) {
	var stored []string
	for _, kind := range kinds {
		if kind == KindMovie || kind == KindSeries {
			stored = append(stored, string(kind))
		}
	}
	name := storedTerm(term)
	// A record keeps its addon as JSON (see record).
	var addonIDs []string
	for _, entry := range v.addons {
		if own(entry.addon) {
			continue
		}
		data, err := json.Marshal(entry.addon.ID)
		if err != nil {
			return nil, err
		}
		addonIDs = append(addonIDs, string(data))
	}
	if count <= 0 || len(stored) == 0 || !strings.ContainsFunc(name, letterOrDigit) || len(addonIDs) == 0 {
		return nil, nil
	}
	forms := []string{name}
	if typed := strings.ToLower(strings.TrimSpace(term)); typed != name && strings.ContainsFunc(typed, letterOrDigit) {
		forms = append(forms, typed)
	}
	bounded, cancel := context.WithTimeout(ctx, storedSearchBound)
	defer cancel()
	records, err := s.storedRead(bounded, s.db, stored, addonIDs, forms, count, false)
	if err != nil {
		return nil, s.storedFailed(ctx, bounded, storedSearchBound, err)
	}
	t := newSearchTerm(term)
	records = s.storedFound(ctx, v, records, func(name string) bool {
		return t.match(name) != matchNone || within && t.holdsWithin(name)
	})
	if len(records) > 0 {
		return records[:min(count, len(records))], nil
	}
	bare := make([]string, len(forms))
	again := false
	for i, form := range forms {
		bare[i] = withoutArticle(form)
		again = again || bare[i] != form || slices.ContainsFunc(storedWords(form), nearable)
	}
	if !again {
		return nil, nil
	}
	err = pgx.BeginFunc(bounded, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(bounded, "SET LOCAL statement_timeout = "+strconv.FormatInt(s.storedNear.Milliseconds(), 10)); err != nil {
			return err
		}
		records, err = s.storedRead(bounded, tx, stored, addonIDs, bare, count, true)
		return err
	})
	// 57014, query_canceled: the bound stopped the read.
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "57014" {
		s.logger.Debug("A search of the stored titles ran past its bound", "bound", s.storedNear)
		return nil, nil
	}
	if err != nil {
		return nil, s.storedFailed(ctx, bounded, storedSearchBound, err)
	}
	t = newSearchTerm(bare[0])
	records = s.storedFound(ctx, v, records, t.holdsNearly)
	// A word a stored name holds as typed is a word: its near misses
	// are other words, as for a term without an article.
	if slices.ContainsFunc(records, func(r record) bool { return t.match(r.Meta.Name) <= matchAllWords }) {
		records = slices.DeleteFunc(records, func(r record) bool { return t.match(r.Meta.Name) > matchAllWords })
	}
	return records[:min(count, len(records))], nil
}

// storedFailed is the error a read of the stored titles ended on, nil
// when it ran past bounded, whose bound is bound: the search answers
// with what the addons found.
func (s *Service) storedFailed(ctx, bounded context.Context, bound time.Duration, err error) error {
	if ctx.Err() == nil && errors.Is(bounded.Err(), context.DeadlineExceeded) {
		s.logger.Debug("A search of the stored titles ran past its bound", "bound", bound)
		return nil
	}
	return err
}

// storedRead reads through q up to twice count of the stored titles of
// the kinds stored, of the addons whose identifiers addonIDs are as
// records keep them, that forms of a term find (see storedTitles), the
// first form ordering them; nearly holds their long words nearly too
// (see nearPatterns).
func (s *Service) storedRead(ctx context.Context, q interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, stored, addonIDs, forms []string, count int, nearly bool) ([]record, error) {
	name := forms[0]
	// Twice as many as wanted leaves room for those the user cannot reach.
	args := []any{stored, addonIDs, name, storedSearchReads, 2 * count}
	column := `lower(data->'meta'->>'name')`
	exact := column + ` = $3`
	var held []string
	for i, form := range forms {
		if i > 0 {
			args = append(args, form)
			exact += ` OR ` + column + ` = $` + strconv.Itoa(len(args))
		}
		words := storedWords(form)
		if len(words) == 0 {
			args = append(args, startingWith(form), "% "+startingWith(form))
			held = append(held, column+` LIKE $`+strconv.Itoa(len(args)-1)+` OR `+column+` LIKE $`+strconv.Itoa(len(args)))
			continue
		}
		var all []string
		for _, word := range words {
			if nearly && nearable(word) {
				args = append(args, nearPatterns(word))
				all = append(all, column+` LIKE ANY ($`+strconv.Itoa(len(args))+`::text[])`)
				continue
			}
			args = append(args, containing(word))
			all = append(all, column+` LIKE $`+strconv.Itoa(len(args)))
		}
		held = append(held, strings.Join(all, " AND "))
	}
	// Those named as the term, then starting with it, then those with the
	// most words starting a word of their name.
	order := `found.name = $3 DESC, starts_with(found.name, $3) DESC, `
	if words := storedWords(name); len(words) > 0 {
		starts := make([]string, 0, len(words))
		for _, word := range words {
			args = append(args, "% "+likeEscaper.Replace(word)+"%")
			starts = append(starts, `(' ' || regexp_replace(found.name, '[^[:alnum:]]+', ' ', 'g') LIKE $`+strconv.Itoa(len(args))+`)::int`)
		}
		order += `(` + strings.Join(starts, " + ") + `) DESC, `
	}
	// The kinds are written out, for prepared plans to use the indexes of
	// the titles' names: the one of their trigrams for the words and the
	// start of a short term, the one of their bytes for the exact name,
	// which holds the names of maxIndexedName bytes at most. Names past
	// that are not read as the exact name; they are still found by their
	// words.
	where := `FROM items WHERE kind IN ('movie', 'series') AND kind = ANY($1::text[]) AND data->'addon' = ANY($2::text[]::jsonb[])`
	query := `SELECT item.id, item.key, item.data FROM (
		SELECT id, ` + column + ` AS name, updated_at ` + where + ` AND octet_length(data->'meta'->>'name') <= ` + strconv.Itoa(maxIndexedName) + ` AND (` + exact + `)
		UNION (SELECT id, ` + column + `, updated_at ` + where + ` AND ((` + strings.Join(held, ") OR (") + `)) LIMIT $4)) AS found
		JOIN items AS item ON item.id = found.id
		ORDER BY ` + order + `found.updated_at DESC, found.id LIMIT $5`
	// Each read is planned for its own words and patterns, as the
	// programme search is (see guidesearch.go): a prepared statement
	// comes to a generic plan after five runs on its connection, which
	// may read every stored title for a rare word or for any patterns.
	return loadRowsOf(ctx, q, query, append([]any{pgx.QueryExecModeCacheDescribe}, args...)...)
}

// storedFound are the stored titles among records whose names keep
// tells, but those the user does not reach, hid, or may not see, or waits
// for the digital release of. The kept titles are judged by what is
// known of them: they start no lookup and wait for none, which the
// addons' titles of the same request need (see lookUpTraits and held),
// nor ask again about the releases known lately (see releasesLater).
func (s *Service) storedFound(ctx context.Context, v view, records []record, keep func(name string) bool) []record {
	records = slices.DeleteFunc(records, func(r record) bool {
		return r.Meta == nil || v.hidden[r.ID] || !v.reaches(r) || !keep(r.Meta.Name)
	})
	judged := v.withoutWait()
	judged.lookups, judged.held = new(atomic.Int32), new(atomic.Bool)
	judged.lookups.Store(maxRatingLookups)
	known := withKeptOnly(ctx)
	records, _ = s.visible(known, judged, records)
	records, _ = s.released(known, judged, records)
	return records
}

// leadingArticles are the articles a title may start with, in English,
// French, German, Spanish, Italian and Portuguese, each with what follows
// it: a space, or the apostrophe of an elided one.
var leadingArticles = []string{
	"the ", "a ", "an ",
	"le ", "la ", "les ", "l'", "l’", "un ", "une ", "des ",
	"der ", "die ", "das ", "ein ", "eine ",
	"el ", "los ", "las ", "una ", "unos ", "unas ",
	"il ", "lo ", "i ", "gli ", "uno ", "un'", "un’",
	"o ", "os ", "as ", "um ", "uma ", "uns ", "umas ",
}

// withoutArticle is a lower-case term without the article it starts with
// (see leadingArticles), or the term when it starts with none, or holds
// no letter or digit past it.
func withoutArticle(term string) string {
	for _, article := range leadingArticles {
		if rest, ok := strings.CutPrefix(term, article); ok {
			if rest = strings.TrimSpace(rest); strings.ContainsFunc(rest, letterOrDigit) {
				return rest
			}
		}
	}
	return term
}

// nearPatterns are LIKE patterns matching every name holding a word that
// is word misspelt (see near), lower-case, as the stored names are read.
// A letter changed, left out, or added before it, leaves the word as
// typed around that letter: a pattern per letter but the first, the
// letter matching anything, finds those. Two letters swapped make a word
// of their own, a pattern too. A long word may be misspelt twice: a
// pattern per pair of letters, per letter of each swap, and per pair of
// swaps. Every pattern holds three letters in a row, so that the index of
// the names' trigrams can serve it, though the planner reads every name
// instead when the patterns are many or common; but the one of the middle
// letter of a word of five: that one finds the names holding a word
// starting with its first two letters, at the start of the name or after
// a space. The names they find hold the word nearly or not (see
// holdsNearly).
func nearPatterns(word string) []string {
	letters := []rune(word)
	n := len(letters)
	part := func(letters []rune, from, to int) string { return likeEscaper.Replace(string(letters[from:to])) }
	// around matches what holds letters, but the one at i.
	around := func(letters []rune, i int) string {
		return "%" + part(letters, 0, i) + "%" + part(letters, i+1, n) + "%"
	}
	swapped := func(letters []rune, i int) []rune {
		swap := slices.Clone(letters)
		swap[i], swap[i+1] = swap[i+1], swap[i]
		return swap
	}
	var patterns []string
	if n < 2*minNearWord-1 {
		for i := 1; i < n; i++ {
			if i < 3 && n-i-1 < 3 {
				start := part(letters, 0, i) + "%" + part(letters, i+1, n) + "%"
				patterns = append(patterns, start, "% "+start)
			} else {
				patterns = append(patterns, around(letters, i))
			}
			if i < n-1 {
				patterns = append(patterns, containing(string(swapped(letters, i))))
			}
		}
	} else {
		for i := 1; i < n; i++ {
			for j := i + 1; j < n; j++ {
				patterns = append(patterns, "%"+part(letters, 0, i)+"%"+part(letters, i+1, j)+"%"+part(letters, j+1, n)+"%")
			}
			if i == n-1 {
				continue
			}
			swap := swapped(letters, i)
			for j := 1; j < n; j++ {
				patterns = append(patterns, around(swap, j))
			}
			for j := i + 2; j < n-1; j++ {
				patterns = append(patterns, containing(string(swapped(swap, j))))
			}
		}
	}
	slices.Sort(patterns)
	return slices.Compact(patterns)
}
