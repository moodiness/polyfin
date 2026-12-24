package jellyfin

import (
	"slices"
	"strings"
)

// Tags, and the streaming services they carry.
//
// Jellyfin has no field for the streaming services that offer a title. A
// movie or series carries those TMDB names in the server's rating country
// as its tags, unless an administrator edited its tags (see
// library.Service.TagsShown). Jellyfin apps show a title's tags, and
// narrow listings by them:
//   - jellyfin-web links each tag of a title's page to a listing of the
//     titles of that tag, with no folder, asking for tags and
//     IncludeItemTypes=tag, a type Jellyfin ignores (see itemTypeFilter).
//     That listing is the service's page (see narrowedListing and
//     library.Service.ServiceTitles), as a studio's is;
//   - a library's filter menu offers the tags of its titles
//     (/Items/Filters and /Items/Filters2), and a listing of the library
//     asking for tags its catalog does not offer as a genre option keeps
//     those of its first titles that have one of them, as for genres (see
//     titleNameListing).
//
// A tag is preferred over a studio-like item for a service: Jellyfin's
// studios are who made the title, which apps show as such, and narrowing
// by a studio would mix the two.

// tagsOnly reports whether the listing is narrowed to tags alone: neither
// genres, studios nor years.
func (f nameFilter) tagsOnly() bool {
	return len(f.tags) > 0 && len(f.genres) == 0 && len(f.genreIDs) == 0 && len(f.studios) == 0 && len(f.studioIDs) == 0 &&
		len(f.years) == 0
}

func (f nameFilter) hasTag(tags []string) bool {
	return slices.ContainsFunc(tags, func(tag string) bool {
		return slices.ContainsFunc(f.tags, func(name string) bool { return strings.EqualFold(strings.TrimSpace(tag), name) })
	})
}
