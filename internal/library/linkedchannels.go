package library

import (
	"context"
	"errors"
	"slices"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/stremio"
)

// Linked channels (see iptv's links.go): a channel of an IPTV source that
// leads a link plays its own streams, then those of the channels linked
// to it, in order, which apps do not list. Each of those plays for a user
// as it would on its own: from one of their live TV catalogs, shown by
// their channel rule, and reached as its source is for them. One their
// rule hides neither plays nor gives its guide.

// linkedServing lists the sources of the channels of linked that play a
// channel for the view's user, in order (see Linked channels above).
func (s *Service) linkedServing(ctx context.Context, v view, linked []string) []streamSource {
	var serving []streamSource
	for _, id := range linked {
		if src, key, ok := s.linkedShown(ctx, v, id); ok {
			serving = append(serving, streamSource{src.addon, key.CatalogType, id})
		}
	}
	return serving
}

// linkedShown returns the live TV catalog of the view's user that lists
// the linked channel id, with its key, when their channel rule shows it.
func (s *Service) linkedShown(ctx context.Context, v view, id string) (source, addons.LibraryKey, bool) {
	key, ok := iptv.LinkedCatalog(id)
	if !ok {
		return source{}, key, false
	}
	i := slices.IndexFunc(v.channels, func(src source) bool { return linkedCatalog(src, key) })
	if i < 0 {
		return source{}, key, false
	}
	src := v.channels[i]
	meta, err := s.fetchMeta(ctx, src.addon, key.CatalogType, id)
	if err != nil {
		if !errors.Is(err, stremio.ErrNotFound) && ctx.Err() == nil {
			s.logger.Warn("A linked channel could not be read", "addon", src.addon.addon.LogName(), "error", err)
		}
		return source{}, key, false
	}
	group, _ := channelGroup(src, meta)
	return src, key, v.allowsChannel(src, group, id)
}

// linkedCatalog reports whether src is the live TV catalog of key.
func linkedCatalog(src source, key addons.LibraryKey) bool {
	return src.addon.addon.ID == key.AddonID && src.catalog.Type == key.CatalogType && src.catalog.ID == key.CatalogID
}

// linkedGuides gives each channel of byID that leads a link and has no
// guide mapping in mapped the mapping of the first channel linked to it
// that has one and that the view's user's channel rule shows, among the
// view's catalogs with a guide (order, their mappings in catalogs).
func (s *Service) linkedGuides(ctx context.Context, v view, byID map[accounts.ID]*Item, mapped map[accounts.ID]guideMapping,
	order map[addons.LibraryKey]int, catalogs map[addons.LibraryKey]map[accounts.ID]guideTarget) {
	for id, item := range byID {
		if _, ok := mapped[id]; ok || len(item.linked) == 0 {
			continue
		}
		for _, other := range item.linked {
			key, ok := iptv.LinkedCatalog(other)
			if !ok {
				continue
			}
			index, ok := order[key]
			if !ok {
				continue
			}
			target, ok := catalogs[key][itemID(channelKey(other))]
			if !ok {
				continue
			}
			if _, _, shown := s.linkedShown(ctx, v, other); !shown {
				continue
			}
			mapped[id] = guideMapping{channel: itemID(channelKey(other)), guide: target.guide, xmltvID: target.xmltvID, catalog: index}
			break
		}
	}
}
