package library

import (
	"slices"
	"strconv"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

// A search lists a title once, in the first position of any of its
// copies. Keep the item from the user's preferred source (stored titles
// come last) and the best match, even if they came from different copies.
// Only the same item can stand for a local folder or IPTV result, since
// its files play by its own identifier.
func oneEach(items []Item, matches []match, places []int, owned []bool) ([]Item, []match) {
	groups := itemGroups(items, owned)
	preferred := make([]int, 0, len(items))
	result := make([]Item, 0, len(items))
	best := make([]match, 0, len(items))
	for i, first := range groups {
		if first == i {
			groups[i] = len(result)
			preferred = append(preferred, places[i])
			result = append(result, items[i])
			best = append(best, matches[i])
			continue
		}
		slot := groups[first]
		best[slot] = min(best[slot], matches[i])
		if places[i] < preferred[slot] {
			result[slot], preferred[slot] = items[i], places[i]
		}
	}
	return result, best
}

// Keep all the evidence, even if a preferred copy lacks one of the
// identifiers. An incomplete third copy must not bridge two remakes.
type titleIdentity struct {
	kind Kind
	year int
	ids  [3]string
}

func identify(item *Item) titleIdentity {
	return titleIDs(item.Kind, item.ProductionYear, item.ProviderIDs)
}

func titleIDs(kind Kind, year int, ids map[string]string) titleIdentity {
	// Ignore malformed values and placeholder zeroes. Only IMDb uses
	// leading zeroes. TMDB and TVDB use canonical positive integers.
	keys := [3]string{ids["Imdb"], ids["Tmdb"], ids["Tvdb"]}
	if !validTitleIMDb(keys[0]) {
		keys[0] = ""
	}
	for i := 1; i < len(keys); i++ {
		if id := keys[i]; id != "" && (id[0] == '0' || !validTitleNumber(id)) {
			keys[i] = ""
		}
	}
	return titleIdentity{kind, year, keys}
}

func validTitleIMDb(id string) bool {
	n, ok := strings.CutPrefix(id, "tt")
	return ok && validTitleNumber(n)
}

func validTitleNumber(id string) bool {
	n, err := strconv.ParseUint(id, 10, 31)
	return err == nil && n > 0
}

func (a titleIdentity) paired() bool {
	return a.ids[0] != "" && a.ids[1] != ""
}

// A name or year alone is not a match. A conflicting provider ID, kind
// or year outweighs a shared provider ID.
func (a *titleIdentity) join(b titleIdentity) bool {
	if a.kind != b.kind || a.year > 0 && b.year > 0 && a.year != b.year {
		return false
	}
	shared := false
	for i, id := range a.ids {
		if id == "" || b.ids[i] == "" {
			continue
		}
		if id != b.ids[i] {
			return false
		}
		shared = true
	}
	if !shared {
		return false
	}
	if a.year == 0 {
		a.year = b.year
	}
	for i, id := range b.ids {
		if id != "" {
			a.ids[i] = id
		}
	}
	return true
}

type providerKey struct {
	provider int
	id       string
}

// A title may turn up under IMDb, then TMDB, and only then with both
// identifiers. Match all compatible groups, not just the first one.
// Group links always point back to the earliest position. Resolve them
// before paging so every copy points directly to its representative.
func titleGroups(titles []titleIdentity) []int {
	groups := make([]int, len(titles))
	// A short page (including the eight titles in an availability
	// check) is cheaper to scan directly. Both paths try providers
	// in the same order.
	var supplied [24][3]string
	var first map[providerKey]int
	if len(titles) > len(supplied) {
		first = make(map[providerKey]int, len(titles))
	}
	var conflicts map[providerKey][]int
	root := func(i int) int {
		for groups[i] != i {
			i = groups[i]
		}
		return i
	}
	for i, title := range titles {
		groups[i] = i
		at := i
		join := func(j int) bool {
			j = root(j)
			if j == at {
				return true
			}
			a, b := min(at, j), max(at, j)
			if !titles[a].join(titles[b]) {
				return false
			}
			groups[b], at = a, a
			return true
		}
		for provider, id := range title.ids {
			if id == "" {
				continue
			}
			if first == nil {
				// Look up the IDs as originally supplied. A group can
				// gain another ID on the very first join of this row.
				supplied[i][provider] = id
				for j := range i {
					if supplied[j][provider] == id && join(j) {
						break
					}
				}
				continue
			}
			k := providerKey{provider, id}
			if j, ok := first[k]; !ok {
				first[k] = i
			} else if !join(j) && !slices.ContainsFunc(conflicts[k], join) {
				if conflicts == nil {
					conflicts = make(map[providerKey][]int)
				}
				conflicts[k] = append(conflicts[k], i)
			}
		}
	}
	for i, j := range groups {
		groups[i] = groups[j]
	}
	return groups
}

// itemGroups also matches exact item IDs, even without external IDs.
// Owned items can only join by that exact ID.
func itemGroups(items []Item, owned []bool) []int {
	identities := make([]titleIdentity, len(items))
	first := make(map[accounts.ID]int, len(items))
	for i := range items {
		id := items[i].ID
		if _, ok := first[id]; !ok {
			first[id] = i
		}
		if !owned[i] {
			at := first[id]
			if identities[at].kind == "" {
				identities[at] = identify(&items[i])
			} else {
				identities[at].join(identify(&items[i]))
			}
		}
	}
	groups := titleGroups(identities)
	for i := range items {
		groups[i] = groups[first[items[i].ID]]
	}
	return groups
}

// CatalogGroups gives the first slot of each movie or series on a small
// availability page, keeping the IDs of all copies independently playable.
func CatalogGroups(items []Item) []int {
	titles := make([]titleIdentity, len(items))
	for i := range items {
		titles[i] = identify(&items[i])
	}
	return titleGroups(titles)
}

// Merge positions before allocating full titles. The same identifier can
// appear in several catalogs. Keep its first slot and check later previews
// for a missing IMDb/TMDB link before dropping them.
type catalogPosition struct {
	source, rank int
	link         *record
	disputed     bool
}

func (s *Service) catalogPositions(sources []source, lists [][]stremio.Meta, titlesOnly bool) []catalogPosition {
	var order []catalogPosition
	seen := map[listedKey]int{}
	for rank := 0; ; rank++ {
		added := false
		for i, list := range lists {
			if rank >= len(list) {
				continue
			}
			added = true
			key := sources[i].listedKey(&list[rank])
			title := key.kind == KindMovie || key.kind == KindSeries
			if titlesOnly && (!title || key.id == "") {
				continue
			}
			if j, ok := seen[key]; ok {
				p := &order[j]
				if title && !p.disputed {
					link := s.repeatedLink(key.kind, &sources[p.source], &lists[p.source][p.rank], &sources[i], &list[rank])
					if link != nil && p.link == nil {
						p.link = link
					} else if link != nil {
						current := s.linkIdentity(p.link)
						if !current.join(s.linkIdentity(link)) {
							p.link, p.disputed = nil, true
						}
					}
				}
				continue
			}
			seen[key] = len(order)
			order = append(order, catalogPosition{source: i, rank: rank})
		}
		if !added {
			return order
		}
	}
}

// A repeated ID has just one row in items. Never replace a shared
// preview with a private one or change which accounts may read it.
func (s *Service) repeatedLink(kind Kind, src *source, first *stremio.Meta, other *source, next *stremio.Meta) *record {
	a, b := &src.addon, &other.addon
	if next.ImdbID == "" && next.TmdbID == "" || !a.addon.Stremio() || !b.addon.Stremio() ||
		a.owner != b.owner || a.shared != b.shared ||
		a.addon.ID != b.addon.ID && (a.addon.UsedBy.Listed || b.addon.UsedBy.Listed) {
		return nil
	}
	original := listed{src: *src, meta: *first}
	repeated := listed{src: *other, meta: *next}
	id := s.listedIdentity(&original)
	if id.paired() {
		return nil
	}
	link := s.listedIdentity(&repeated)
	if !link.paired() || !id.join(link) {
		return nil
	}
	_, r, err := repeated.title(s, accounts.ID{}, "")
	if err != nil || r.Kind != kind {
		return nil
	}
	r.Parent = nil
	return &r
}

func (s *Service) linkIdentity(r *record) titleIdentity {
	year, _ := releaseYears(*r.Meta)
	return titleIDs(r.Kind, year, s.providerIDs(r.ID, *r.Meta))
}

func (s *Service) listedIdentity(l *listed) titleIdentity {
	if !l.src.addon.addon.Stremio() {
		return titleIdentity{}
	}
	key := l.src.listedKey(&l.meta)
	if key.kind != KindMovie && key.kind != KindSeries {
		return titleIdentity{}
	}
	s.correctMeta(&l.meta, l.src.catalog.Type)
	year, _ := releaseYears(l.meta)
	id := titleIDs(key.kind, year, s.ProviderIDs(key.kind, l.meta))
	if l.link != nil {
		id.join(s.linkIdentity(l.link))
	}
	return id
}

// searchWindow keeps the first limit distinct titles and their matches
// within the already fetched search page. Only those titles need to be
// shaped, saved and translated. No extra page is requested.
func (s *Service) searchWindow(titles []listed, order []int, ranks []match, limit int) ([]int, []match) {
	identities := make([]titleIdentity, min(len(order), searchLimit))
	for i := range identities {
		identities[i] = s.listedIdentity(&titles[order[i]])
	}
	end, n := len(identities), 0
	for i, first := range titleGroups(identities) {
		if first == i {
			if limit == 0 {
				end = min(i, end)
			} else {
				limit--
			}
		}
		if first < end {
			order[n], ranks[n] = order[i], ranks[i]
			n++
		}
	}
	return order[:n], ranks[:n]
}

// mergedTitles groups across catalogs before counting or slicing a page.
// A single catalog keeps its own offsets. Search has its own source order
// and also saves the other records, so it groups later, in oneEach.
func (s *Service) mergedTitles(sources []source, lists [][]stremio.Meta) []listed {
	results := s.interleave(sources, lists)
	if len(sources) < 2 || len(results) < 2 {
		return results
	}
	identities := make([]titleIdentity, len(results))
	for i := range results {
		identities[i] = s.listedIdentity(&results[i])
	}
	return compactTitles(results, identities, func(first, other int) {
		_, r, err := results[other].title(s, accounts.ID{}, "")
		if err == nil {
			r.Parent = nil
			results[first].link = &r
		}
	})
}

// Save each link as a separate record under its own addon. Never copy a
// private catalog's metadata into another catalog's shared title.
func withLinks(records []record, titles []listed) []record {
	for i := range titles {
		if link := titles[i].link; link != nil && link.Meta.ID != titles[i].meta.ID {
			records = append(records, *link)
		}
	}
	return records
}

// compactTitles keeps the first item, including its watch state. Retain
// a catalog's explicit IMDb/TMDB link when the first item lacks it.
func compactTitles[T any](items []T, identities []titleIdentity, link func(int, int)) []T {
	paired := make([]bool, len(items))
	for i, t := range identities {
		paired[i] = t.paired()
	}
	groups := titleGroups(identities)
	for i, first := range groups {
		if paired[i] && !paired[first] {
			link(first, i)
			paired[first] = true
		}
	}
	out := items[:0]
	for i, first := range groups {
		if i == first {
			out = append(out, items[i])
		}
	}
	clear(items[len(out):])
	return out
}
