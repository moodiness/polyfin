package jellyfin

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// Apps find titles by the identifiers other services give them with
// AnyProviderIdEquals on /Items, as Emby takes it (Jellyfin 12.4 has no
// such parameter): comma-separated "<provider>.<id>" values, the provider
// matched without regard to case.
//
//   - "imdb.tt…" and "tmdb.<n>" name a movie or a series; "tvdb.<n>" a
//     series, as Polyfin keeps no TVDB identifier of movies. TMDB numbers
//     movies and series apart: IncludeItemTypes tells which, else both
//     are tried.
//   - "<provider>.<series>:<season>:<episode>" names an episode of the
//     series the value names: by TMDB's numbers for TMDB (as its pages
//     give them), by the addons' for the others.
//   - With IncludeItemTypes naming Episode, "imdb.tt…" and "tvdb.<n>"
//     without numbers name an episode by its own identifier too.
//
// Values that do not parse are skipped; more than maxProviderIDs answer a
// validation problem. The answer lists the titles the user reaches (see
// library.Service.LookUp) of the types asked, as a listing describes them.

// maxProviderIDs bounds the values of AnyProviderIdEquals.
const maxProviderIDs = 50

var (
	providerIMDb = regexp.MustCompile(`^tt\d+$`)
	// providerEpisode is "<series>:<season>:<episode>".
	providerEpisode = regexp.MustCompile(`^(.+):(\d{1,4}):(\d{1,5})$`)
)

// providerValue is a value of AnyProviderIdEquals: the identifiers of
// title, and an episode's numbers when numbered.
type providerValue struct {
	title          library.TitleRef
	numbered       bool
	season, number int
}

// providerValues reads AnyProviderIdEquals, the values that parse; asked
// is false when the request has no such parameter. Too many values are an
// error in b.
func providerValues(r *http.Request, b bindErrors) (values []providerValue, asked bool) {
	if _, asked = queryParam(r, "anyProviderIdEquals"); !asked {
		return nil, false
	}
	raw := listQuery(r, "anyProviderIdEquals")
	if len(raw) > maxProviderIDs {
		b.add("AnyProviderIdEquals", "At most "+strconv.Itoa(maxProviderIDs)+" identifiers are taken.")
		return nil, true
	}
	for _, value := range raw {
		provider, id, ok := strings.Cut(value, ".")
		if !ok {
			continue
		}
		var v providerValue
		if parts := providerEpisode.FindStringSubmatch(id); parts != nil {
			id, v.numbered = parts[1], true
			v.season, _ = strconv.Atoi(parts[2])
			v.number, _ = strconv.Atoi(parts[3])
			if v.number <= 0 {
				continue
			}
		}
		switch strings.ToLower(strings.TrimSpace(provider)) {
		case "imdb":
			if !providerIMDb.MatchString(id) {
				continue
			}
			v.title.IMDb = id
		case "tmdb":
			// Identifiers are 32-bit, as Polyfin keeps them.
			n, err := strconv.ParseInt(id, 10, 32)
			if err != nil || n <= 0 {
				continue
			}
			v.title.TMDB, v.title.TMDBNumbered = int(n), v.numbered
		case "tvdb":
			n, err := strconv.ParseInt(id, 10, 32)
			if err != nil || n <= 0 {
				continue
			}
			v.title.TVDB = int(n)
		default:
			continue
		}
		values = append(values, v)
	}
	return values, true
}

// providerKinds are the kinds of items a lookup looks for: those keep
// keeps, and episodes by their own identifier only when the request names
// them, as TVDB numbers series and episodes apart.
type providerKinds struct {
	movies, series, episodes, ownEpisodes bool
}

func providerKindsOf(r *http.Request, keep func(library.Item) bool) providerKinds {
	k := providerKinds{movies: keep(library.Item{Kind: library.KindMovie}), series: keep(library.Item{Kind: library.KindSeries}),
		episodes: keep(library.Item{Kind: library.KindEpisode})}
	k.ownEpisodes = k.episodes && slices.ContainsFunc(listQuery(r, "includeItemTypes"), func(t string) bool { return strings.EqualFold(t, "Episode") })
	return k
}

// refs are the refs values name of kinds.
func (k providerKinds) refs(values []providerValue) []library.LookupRef {
	var refs []library.LookupRef
	for _, v := range values {
		title := v.title
		if v.numbered {
			if k.episodes {
				title.Episode, title.Season, title.Number = true, v.season, v.number
				refs = append(refs, library.LookupRef{Title: title})
			}
			continue
		}
		if k.movies && title.TVDB == 0 {
			refs = append(refs, library.LookupRef{Title: title})
		}
		if k.series {
			title.Series = true
			refs = append(refs, library.LookupRef{Title: title})
		}
		if k.ownEpisodes && v.title.TMDB == 0 {
			refs = append(refs, library.LookupRef{EpisodeIMDb: v.title.IMDb, EpisodeTVDB: v.title.TVDB})
		}
	}
	return refs
}

// providerListing answers the titles values name that user reaches, of
// the types keep keeps, as a page of a listing. Finding them waits for
// the addons and TMDB library.LookupWait in all; the titles found are
// then described as item details describe them.
func (h *Handler) providerListing(w http.ResponseWriter, r *http.Request, user accounts.User, values []providerValue, fields fieldSet,
	keep func(library.Item) bool, start, limit int) {
	ctx := library.WithLookupDeadline(r.Context(), time.Now().Add(library.LookupWait))
	var found []library.Item
	if refs := providerKindsOf(r, keep).refs(values); len(refs) > 0 {
		ids, err := h.Library.LookUp(ctx, user, refs)
		if err == nil {
			found, err = h.Library.Items(r.Context(), user, ids)
		}
		if err == nil {
			found, err = h.Library.RatingFiltered(r.Context(), user, found)
		}
		if err != nil {
			h.browseError(w, r, err)
			return
		}
	}
	items, err := h.dtos(r, user, found, fields, keep)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageOf(items, start, limit, len(items)))
}
