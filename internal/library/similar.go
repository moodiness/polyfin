package library

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

// similarSources bounds the catalogs, hence the catalog requests, one list
// of similar titles reads. Apps ask for it each time a title's page opens.
const similarSources = 8

// Similar lists up to count titles of the same kind as a movie, a series or
// an album, closest first: a movie's are movies, a series' series and an
// album's albums (see similarAlbums), as Jellyfin's. Addons recommend
// nothing, so a movie's or series' candidates are the titles on the first
// page of catalogs narrowed to one of the title's genres through their
// genre filter, as on genre pages: each catalog once, with the first of the
// title's genres it offers, those of the user's libraries first, then the
// other catalogs of the user's addons. A catalog of the title's type may
// list titles of other types, a list addon's movies, series and channels:
// those are no candidates. They are ranked with Jellyfin's weights, a
// shared genre weighing more the rarer it is among them (see similarity);
// candidates that rank equal keep the catalogs' order. Other
// items, and titles without genres, have no similar titles.
func (s *Service) Similar(ctx context.Context, user accounts.User, id accounts.ID, count int) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	title, err := s.item(ctx, v, id)
	if err != nil {
		return nil, err
	}
	if title.Kind != KindMovie && title.Kind != KindSeries && title.Kind != KindAlbum || len(title.Genres) == 0 || count <= 0 {
		return nil, nil
	}
	if title.Kind == KindAlbum {
		return s.similarAlbums(ctx, user, title, count)
	}
	sources := similarSourcesOf(v, title)
	pages := make([][]stremio.Meta, len(sources))
	var group errgroup.Group
	group.SetLimit(catalogFetches)
	for i, src := range sources {
		group.Go(func() error {
			metas, err := s.page(ctx, src, 0)
			// An app that stops waiting cancels ctx: nothing failed.
			if err != nil && ctx.Err() == nil {
				s.logger.Warn("A catalog could not be listed for similar titles", "addon", src.addon.addon.LogName(), "catalog", src.catalog.ID, "error", err)
			}
			// Titles hidden from the user are no candidates.
			pages[i], _ = s.visibleMetas(ctx, v, src, metas)
			return nil
		})
	}
	_ = group.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	type candidate struct {
		item   Item
		record record
		score  float64
	}
	var candidates []candidate
	seen := map[accounts.ID]bool{}
	// One title of each catalog in turn, so that ties keep the catalogs
	// interleaved.
	for rank := 0; ; rank++ {
		added := false
		for i, metas := range pages {
			if rank >= len(metas) {
				continue
			}
			added = true
			item, r, err := listed{meta: metas[rank], src: sources[i]}.title(s, accounts.ID{}, v.country)
			if err != nil || item.Kind != title.Kind || seen[item.ID] || sameTitle(title, item) {
				continue
			}
			seen[item.ID] = true
			// A title already described compares with its credits too,
			// whichever addon described it.
			if full, _, ok := s.describedMeta(ctx, v, r, false, inMemory); ok {
				s.fromMeta(&item, full, v.country)
			}
			// Like a search result, the title keeps the folder it was last
			// listed in.
			r.Parent = nil
			candidates = append(candidates, candidate{item: item, record: r})
		}
		if !added {
			break
		}
	}
	genres := genreScores(title, len(candidates), func(i int) []string { return candidates[i].item.Genres })
	for i := range candidates {
		candidates[i].score = similarity(title, candidates[i].item, genres[i])
	}
	slices.SortStableFunc(candidates, func(a, b candidate) int { return cmp.Compare(b.score, a.score) })
	candidates = candidates[:min(count, len(candidates))]
	items := make([]Item, 0, len(candidates))
	records := make([]record, 0, len(candidates))
	for _, c := range candidates {
		items, records = append(items, c.item), append(records, c.record)
	}
	s.translate(ctx, v, items)
	return s.overridden(items), s.save(ctx, records)
}

// similarAlbums lists up to count albums of the user's music libraries that
// share a genre with album, closest first (see similarity), as Jellyfin
// lists an album's similar albums by its genres, a shared genre weighing
// more the rarer it is among those albums. Only local music folders'
// albums have genres, addons telling none. Only the libraries' rows are
// read, and the albums their items name, no album page (see
// MusicQuery.Shallow). Albums that rank equal keep the libraries' order.
func (s *Service) similarAlbums(ctx context.Context, user accounts.User, album Item, count int) ([]Item, error) {
	listed, err := s.Music(ctx, user, MusicQuery{Kinds: []Kind{KindAlbum}, Recursive: true, Shallow: true})
	if err != nil {
		return nil, err
	}
	type candidate struct {
		item  Item
		score float64
	}
	var candidates []candidate
	seen := map[accounts.ID]bool{album.ID: true}
	for _, item := range listed {
		if item.Kind != KindAlbum || seen[item.ID] || sharedGenres(album, item) == 0 {
			continue
		}
		seen[item.ID] = true
		candidates = append(candidates, candidate{item: item})
	}
	genres := genreScores(album, len(candidates), func(i int) []string { return candidates[i].item.Genres })
	for i := range candidates {
		candidates[i].score = similarity(album, candidates[i].item, genres[i])
	}
	slices.SortStableFunc(candidates, func(a, b candidate) int { return cmp.Compare(b.score, a.score) })
	items := make([]Item, 0, min(count, len(candidates)))
	for _, c := range candidates[:min(count, len(candidates))] {
		items = append(items, c.item)
	}
	return items, nil
}

// similarSourcesOf picks the catalogs similar titles are read from: up to
// similarSources catalogs of the title's kind that can be listed without
// user input and offer one of its genres, each narrowed to the first of
// its genres it offers. The catalogs of the user's libraries come first;
// the other catalogs of the user's addons follow, which also covers those
// that collection libraries group, without reading the collections. An
// addon given a language describes titles in it only: its catalogs list
// for its libraries, unless no addon without a language offers such a
// catalog (see languages.go).
func similarSourcesOf(v view, title Item) []source {
	var sources []source
	seen := map[catalogKey]bool{}
	plain := false
	add := func(addon installed, catalog stremio.Catalog) {
		key := catalogKey{addon.addon.ID, catalog.Type, catalog.ID, ""}
		if kind, _ := titleKind(catalog.Type); kind != title.Kind || seen[key] || !catalog.Browsable() || len(sources) >= similarSources {
			return
		}
		seen[key] = true
		for _, extra := range catalog.Extra {
			if extra.Name != "genre" {
				continue
			}
			for _, genre := range title.Genres {
				i := slices.IndexFunc(extra.Options, func(option string) bool {
					return strings.EqualFold(strings.TrimSpace(option), strings.TrimSpace(genre))
				})
				if i >= 0 {
					sources = append(sources, source{addon: addon, catalog: catalog, genre: extra.Options[i]})
					plain = plain || !translator(addon)
					return
				}
			}
			return
		}
	}
	for _, l := range v.libraries {
		add(l.addon, l.catalog)
	}
	for _, entry := range v.addons {
		if !translator(entry) {
			for _, catalog := range entry.addon.Manifest.Catalogs {
				add(entry, catalog)
			}
		}
	}
	if !plain {
		for _, entry := range v.addons {
			if translator(entry) {
				for _, catalog := range entry.addon.Manifest.Catalogs {
					add(entry, catalog)
				}
			}
		}
	}
	return sources
}

// sameTitle reports whether a candidate is the title itself, possibly
// listed under another Stremio identifier.
func sameTitle(title, candidate Item) bool {
	imdb := title.ProviderIDs["Imdb"]
	return candidate.ID == title.ID || imdb != "" && candidate.ProviderIDs["Imdb"] == imdb
}

// similarity scores how close a candidate is to a title, with the weights
// of Jellyfin's own similar titles: genres, the weight of the genres they
// share (see genreScores), 50 per shared director and 15 per shared actor.
// Release years five years apart or less add up to 5 more, the closer the
// more.
func similarity(title, candidate Item, genres float64) float64 {
	score := genres
	for _, person := range candidate.People {
		var weight float64
		switch person.Type {
		case "Director":
			weight = 50
		case "Actor":
			weight = 15
		default:
			continue
		}
		if slices.ContainsFunc(title.People, func(other Person) bool { return other.ID == person.ID && other.Type == person.Type }) {
			score += weight
		}
	}
	if title.ProductionYear > 0 && candidate.ProductionYear > 0 {
		gap := title.ProductionYear - candidate.ProductionYear
		score += float64(max(0, 5-max(gap, -gap)))
	}
	return score
}

// genreWeight is what a genre every candidate has weighs, Jellyfin's flat
// weight of a shared genre; maxGenreWeight bounds a rare genre's weight,
// below the 50 of a shared director.
const genreWeight, maxGenreWeight = 10.0, 30.0

// genreScores weighs, for each of n candidates whose genres genresOf
// gives, the genres it shares with title, whatever their case: each genre
// by its rarity among the candidates, as a search engine weighs a word by
// its inverse document frequency. A genre a fraction f of the candidates
// has weighs genreWeight × (1 + ln(1/f)), at most maxGenreWeight: one all
// of them share, as the genre their catalogs were narrowed to, weighs 10
// as in Jellyfin, one a third of them share 21, one a tenth of them share
// 33, held to 30. Sharing a niche genre thus counts more than sharing a
// common one. Only the title's first 64 genres count.
func genreScores(title Item, n int, genresOf func(i int) []string) []float64 {
	genres := title.Genres[:min(len(title.Genres), 64)]
	shared := make([]uint64, n)
	holders := make([]int, len(genres))
	for i := range n {
		candidate := genresOf(i)
		for j, genre := range genres {
			// A genre the title names twice counts once.
			if shared[i]&(1<<j) == 0 && !slices.ContainsFunc(genres[:j], func(earlier string) bool { return strings.EqualFold(earlier, genre) }) &&
				slices.ContainsFunc(candidate, func(other string) bool { return strings.EqualFold(other, genre) }) {
				shared[i] |= 1 << j
				holders[j]++
			}
		}
	}
	weights := make([]float64, len(genres))
	for j, held := range holders {
		if held > 0 {
			weights[j] = min(maxGenreWeight, genreWeight*(1+math.Log(float64(n)/float64(held))))
		}
	}
	scores := make([]float64, n)
	for i, bits := range shared {
		for j, weight := range weights {
			if bits&(1<<j) != 0 {
				scores[i] += weight
			}
		}
	}
	return scores
}

// sharedGenres counts the genres of candidate that title has too, whatever
// their case.
func sharedGenres(title, candidate Item) int {
	shared := 0
	for _, genre := range candidate.Genres {
		if slices.ContainsFunc(title.Genres, func(other string) bool { return strings.EqualFold(other, genre) }) {
			shared++
		}
	}
	return shared
}
