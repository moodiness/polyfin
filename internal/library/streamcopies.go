package library

import (
	"context"
	"slices"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/stremio"
)

// A search keeps the item from the preferred catalog. Another catalog
// may be the only one that gave both its IMDb and TMDB identifiers.
// Recover that pair only when an addon needs the missing identifier.
// Keep the original item and its watch state, and never write one user's
// mapping back to a shared record.
type streamCopies struct {
	user accounts.ID
	byID map[string][]titleIdentity
}

type streamCopiesKey struct{}

func (a installed) offersMovieCopies() bool {
	return a.addon.IPTV() && a.addon.Manifest.Serves("stream", "movie", iptv.CopyIDPrefix)
}

func (v view) movieCopies() bool {
	return slices.ContainsFunc(v.addons, installed.offersMovieCopies)
}

// A provider that accepts the original identifier is already asked once.
// Only look for the other identifier when a provider requires it.
func (v view) needsCopy(kind Kind, id string, hasIMDb, hasTMDB bool) bool {
	var other string
	switch {
	case !hasTMDB && validTitleIMDb(id):
		other = "tmdb:"
	case !hasIMDb && strings.HasPrefix(id, "tmdb:"):
		if n := strings.TrimPrefix(id, "tmdb:"); n == "" || n[0] == '0' || !validTitleNumber(n) {
			return false
		}
		other = "tt"
	default:
		return false
	}
	for i := range v.addons {
		if kind == KindMovie && other == "tmdb:" && v.addons[i].offersMovieCopies() {
			return true
		}
		a := &v.addons[i].addon
		if a.Stremio() && a.Manifest.Serves("stream", string(kind), other) && !a.Manifest.Serves("stream", string(kind), id) {
			return true
		}
	}
	return false
}

// A full description can omit an ID the catalog itself supplied. Keep it
// only if the two still describe the same movie. An administrator's
// edit applies to both descriptions.
func (s *Service) movieIDs(r record, meta *stremio.Meta) map[string]string {
	ids := s.providerIDs(r.ID, *meta)
	if r.Kind != KindMovie || r.Meta == nil || meta == r.Meta || ids["Imdb"] != "" && ids["Tmdb"] != "" {
		return ids
	}
	if r.Meta.ImdbID == "" && r.Meta.TmdbID == "" {
		return ids
	}
	preview := s.providerIDs(r.ID, *r.Meta)
	year, _ := releaseYears(*meta)
	listed, _ := releaseYears(*r.Meta)
	title := titleIDs(KindMovie, year, ids)
	if title.join(titleIDs(KindMovie, listed, preview)) && title.paired() {
		return withMissing(ids, preview)
	}
	return ids
}

func (s *Service) copiesAhead(ctx context.Context, v view, records []record) context.Context {
	var ids []string
	set := s.overridesNow()
	for i := range records {
		r := &records[i]
		if r.Meta == nil || r.Kind != KindMovie && r.Kind != KindSeries {
			continue
		}
		hasTMDB := r.Meta.TmdbID != "" || set.fields[r.ID].TmdbID != nil
		if v.needsCopy(r.Kind, r.Meta.ID, r.Meta.ImdbID != "", hasTMDB) {
			ids = append(ids, r.Meta.ID)
		}
	}
	if len(ids) == 0 {
		return ctx
	}
	return context.WithValue(ctx, streamCopiesKey{}, s.streamCopies(ctx, v, ids))
}

// Use the expression indexes on items. Omit empty arrays, which can
// make PostgreSQL scan a whole partial index (see knownTitlesQuery).
func (s *Service) streamCopies(ctx context.Context, v view, ids []string) streamCopies {
	out := streamCopies{user: v.user, byID: make(map[string][]titleIdentity, len(ids))}
	var imdb, tmdb []string
	for _, id := range ids {
		if _, ok := out.byID[id]; ok {
			continue
		}
		out.byID[id] = nil
		if n, ok := strings.CutPrefix(id, "tmdb:"); ok {
			tmdb = append(tmdb, n)
		} else {
			imdb = append(imdb, id)
		}
	}
	// The catalog's stored number need not be the one the administrator
	// chose. Include edited items and recheck their current IDs below.
	var edited []accounts.ID
	if len(tmdb) > 0 {
		set := s.overridesNow()
		for _, id := range tmdb {
			edited = append(edited, set.identified["Tmdb:"+id]...)
		}
	}
	condition, args := titleCondition(nil, imdb, tmdb, nil, edited)
	records, err := s.loadWhere(ctx, condition, args...)
	if err != nil {
		return out
	}
	records = slices.DeleteFunc(records, func(r record) bool {
		if r.Addon == nil || r.Meta == nil || v.hidden[r.ID] {
			return true
		}
		a, ok := v.addon(*r.Addon)
		return !ok || !a.addon.Stremio()
	})
	records, _ = s.visible(ctx, v.withoutWait(), records)
	records, _ = s.released(ctx, v.withoutWait(), records)
	for _, r := range records {
		meta := *r.Meta
		s.correctMeta(&meta, meta.Type)
		ids := s.providerIDs(r.ID, meta)
		year, _ := releaseYears(meta)
		identity := titleIDs(r.Kind, year, ids)
		if !identity.paired() {
			continue
		}
		for _, id := range []string{ids["Imdb"], "tmdb:" + ids["Tmdb"]} {
			if _, ok := out.byID[id]; ok {
				out.byID[id] = append(out.byID[id], identity)
			}
		}
	}
	if len(imdb) > 0 && v.movieCopies() {
		s.addMoviePairs(ctx, out, imdb)
	}
	return out
}

func (s *Service) matchingStreamIDs(ctx context.Context, v view, t target, ids map[string]string) (string, string) {
	kind, id, year := t.kind, t.id, t.year
	if t.kind == KindEpisode && t.holder != nil && t.holder.Meta != nil {
		kind, id = KindSeries, t.holder.Meta.ID
		year, _ = releaseYears(*t.holder.Meta)
	}
	imdb, tmdb := ids["Imdb"], ids["Tmdb"]
	if kind == KindMovie && (s.overridesNow().fields[t.item].TmdbID != nil || validTitleIMDb(id) && imdb != id) {
		return imdb, tmdb
	}
	if (kind != KindMovie && kind != KindSeries) || !v.needsCopy(kind, id, imdb != "", tmdb != "") {
		return imdb, tmdb
	}
	copies, _ := ctx.Value(streamCopiesKey{}).(streamCopies)
	if _, ok := copies.byID[id]; !ok || copies.user != v.user {
		copies = s.streamCopies(ctx, v, []string{id})
	}
	found := copies.resolve(id, titleIDs(kind, year, ids))
	return found.ids[0], found.ids[1]
}

func (copies streamCopies) resolve(id string, original titleIdentity) titleIdentity {
	found := original
	for _, candidate := range copies.byID[id] {
		check := original
		if check.join(candidate) && !found.join(candidate) {
			// The catalogs disagree. There is no unique other ID.
			return original
		}
	}
	return found
}
