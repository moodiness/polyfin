package library

import (
	"slices"
	"strconv"
)

// titleLookup indexes one batch in the order knownTitles read it. A
// title may have several names and any one name may match several titles.
type titleLookup struct {
	titles []knownTitle
	byID   map[string][]int
}

// add appends titles found by later requests, keeping the first record
// for each (kind, Stremio ID).
func (l *titleLookup) add(more []knownTitle) {
	if len(more) == 0 {
		return
	}
	seen := make(map[askedTitle]bool, len(l.titles)+len(more))
	for _, t := range l.titles {
		seen[askedTitle{t.kind, t.stremioID}] = true
	}
	for _, t := range more {
		key := askedTitle{t.kind, t.stremioID}
		if !seen[key] {
			seen[key] = true
			l.titles = append(l.titles, t)
			l.byID = nil
		}
	}
}

// candidates narrows a large batch before the usual checks for kind,
// conflicting IMDb IDs and anime numbering. Small batches need no index.
func (l *titleLookup) candidates(ref TitleRef, animeIDs []string) []knownTitle {
	if len(l.titles) < 16 {
		return l.titles
	}
	if l.byID == nil {
		l.byID = make(map[string][]int, 2*len(l.titles))
		for i, t := range l.titles {
			l.byID[t.stremioID] = append(l.byID[t.stremioID], i)
			if t.imdb != "" && t.imdb != t.stremioID {
				l.byID[t.imdb] = append(l.byID[t.imdb], i)
			}
			if t.tmdb != "" {
				id := "tmdb:" + t.tmdb
				l.byID[id] = append(l.byID[id], i)
			}
			if t.tvdb != "" && t.kind == KindSeries {
				id := "tvdb:" + t.tvdb
				l.byID[id] = append(l.byID[id], i)
			}
		}
	}
	positions := make([]int, 0, 8)
	if ref.IMDb != "" {
		positions = append(positions, l.byID[ref.IMDb]...)
	}
	if ref.TMDB > 0 {
		positions = append(positions, l.byID["tmdb:"+strconv.Itoa(ref.TMDB)]...)
	}
	if ref.TVDB > 0 && ref.kind() == KindSeries {
		positions = append(positions, l.byID["tvdb:"+strconv.Itoa(ref.TVDB)]...)
	}
	for _, id := range animeIDs {
		positions = append(positions, l.byID[id]...)
	}
	if len(positions) == 0 {
		return nil
	}
	if len(positions) > 1 {
		slices.Sort(positions)
		positions = slices.Compact(positions)
	}
	if len(positions) == 1 {
		i := positions[0]
		return l.titles[i : i+1 : i+1]
	}
	found := make([]knownTitle, len(positions))
	for i, at := range positions {
		found[i] = l.titles[at]
	}
	return found
}
