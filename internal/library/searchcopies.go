package library

import "slices"

// A search lists each title once, however many of its sources found it:
// the catalogs of the user's addons, local folders and IPTV sources, and
// the titles Polyfin keeps (see storedTitles). Two results are copies of
// one title when they are the same item or share an identifier (see
// titleKeys). Names and years never merge: two copies sharing no
// identifier are asked for their versions by different identifiers, or
// are different titles. An IPTV source's or a local folder's copy is one
// title with another only as the same item: its files play by its own
// identifier only. The copy kept is the one of the source first in the
// user's order, the kept titles counting as one more source, last; it
// ranks as the best matching of the copies, at the place of the first.
// Its item, and so its identifier, are those of that copy.

// titleKeys are the keys a title is known by in a search: its item, its
// IMDb identifier, and its kind with its TMDB identifier or another
// database's, as the identifiers of one title may differ among addons.
func titleKeys(item Item) []string {
	keys := append(listedKeys(item), item.ID.String())
	if tvdb := item.ProviderIDs["Tvdb"]; tvdb != "" {
		keys = append(keys, string(item.Kind)+"|tvdb|"+tvdb)
	}
	return keys
}

// oneEach keeps one copy of each title among the items a search found,
// in order, with the match of each, places telling the place of each
// item's source in the user's order, and owned whether an IPTV source or
// a local folder listed it (see the comment above).
func oneEach(items []Item, matches []match, places []int, owned []bool) ([]Item, []match) {
	result := make([]Item, 0, len(items))
	best := make([]match, 0, len(items))
	first := make([]int, 0, len(items))
	slots := make(map[string]int, 4*len(items))
	var extra map[string][]int
	identities := make([]titleIdentity, 0, len(items))
	for i, item := range items {
		identity := identify(item)
		var keys []string
		// An IPTV source's or a local folder's copy plays its own files
		// only: it is one title with another copy only as the same item.
		if owned[i] {
			keys = []string{item.ID.String()}
		} else {
			keys = titleKeys(item)
		}
		slot := -1
		for _, key := range keys {
			at, ok := slots[key]
			if !ok {
				continue
			}
			if result[at].ID == item.ID || identities[at].join(identity) {
				slot = at
				break
			}
			for _, other := range extra[key] {
				if identities[other].join(identity) {
					slot = other
					break
				}
			}
			if slot >= 0 {
				break
			}
		}
		switch {
		case slot < 0:
			slot = len(result)
			identities = append(identities, identity)
			result, best, first = append(result, item), append(best, matches[i]), append(first, places[i])
		default:
			best[slot] = min(best[slot], matches[i])
			if places[i] < first[slot] {
				result[slot], first[slot] = item, places[i]
			}
		}
		for _, key := range keys {
			if at, ok := slots[key]; !ok {
				slots[key] = slot
			} else if slot != at && !slices.Contains(extra[key], slot) {
				if extra == nil {
					extra = make(map[string][]int)
				}
				extra[key] = append(extra[key], slot)
			}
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

func identify(item Item) titleIdentity {
	return titleIdentity{item.Kind, item.ProductionYear, [3]string{item.ProviderIDs["Imdb"], item.ProviderIDs["Tmdb"], item.ProviderIDs["Tvdb"]}}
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

// CatalogGroups gives the first slot of each movie or series on a small
// availability page, keeping the IDs of all copies independently playable.
func CatalogGroups(items []Item) []int {
	groups := make([]int, len(items))
	identities := make([]titleIdentity, len(items))
	for i, item := range items {
		identities[i], groups[i] = identify(item), i
		for j := range i {
			if groups[j] == j && identities[j].join(identities[i]) {
				groups[i] = j
				break
			}
		}
	}
	return groups
}
