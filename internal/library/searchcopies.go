package library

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
	for i, item := range items {
		keys := titleKeys(item)
		// An IPTV source's or a local folder's copy plays its own files
		// only: it is one title with another copy only as the same item.
		if owned[i] {
			keys = []string{item.ID.String()}
		}
		slot := -1
		for _, key := range keys {
			if at, ok := slots[key]; ok {
				slot = at
				break
			}
		}
		switch {
		case slot < 0:
			slot = len(result)
			result, best, first = append(result, item), append(best, matches[i]), append(first, places[i])
		default:
			best[slot] = min(best[slot], matches[i])
			if places[i] < first[slot] {
				result[slot], first[slot] = item, places[i]
			}
		}
		for _, key := range keys {
			if _, ok := slots[key]; !ok {
				slots[key] = slot
			}
		}
	}
	return result, best
}
