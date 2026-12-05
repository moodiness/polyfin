package library

import (
	"cmp"
	"context"
	"slices"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/stremio"
)

// The collections of the user's libraries of addons' collection catalogs,
// for the addon for Stremio apps (see the jellyfin package's
// stremiocollections.go). A library's collections are those its Jellyfin
// listing lists, read whole as jellyfin-web's page of a collection library
// reads it (see WholeListing), judged as that listing judges them (see
// containers.go). Each is followed by the collections within it, which
// Jellyfin apps only show merged into it, as deep as a collection's
// listing follows them (see collectionSources), those the user is not
// shown left out. The catalogs they group are mirrored (see AppMirrors),
// each listed as a collection that groups it alone lists it (see
// AppMirrorTitles).
//
// The collections' descriptions tell which collections each holds and
// which catalogs it groups. The library's collections and their
// descriptions are waited for as a whole listing waits for addons (see
// wholeListingWait): a library listed later lists no collection, a
// collection described later has no collection block nor sources, and a
// collection within another judged later is left out, until a later read
// finds them kept, the reads under way going on (see keptMeta). The
// descriptions of the collections followed are fetched metaFetches at a
// time for each library read (see withSlots); those of the collections
// below the deepest one followed, and a restricted user's judgements of
// the collections (see collectionShown), are fetched as a collection's
// listing fetches them.

// AppCollection is a collection of one of the user's collection libraries,
// as the addon for Stremio apps lists it.
type AppCollection struct {
	// Item is the collection as Jellyfin apps get it.
	Item Item
	// Parent is the collection it is within, zero for one its library
	// lists; Within are the collections within it the user is shown.
	Parent accounts.ID
	Within []Item
	// Addon is the addon whose collection it is.
	Addon accounts.ID
	// Collection is the collection block of its description, as its addon
	// gives it (see ownSources): nil for a collection not described.
	Collection *stremio.Collection
	// Sources are its own sources, then in turn those of each collection
	// within it the user is shown, as a metadata addon's export to Nuvio
	// merges a folder's subfolders into it.
	Sources []stremio.CollectionSource
}

// collectionLibrary reports whether l is a library of an addon's
// collection catalog.
func collectionLibrary(l library) bool {
	return l.catalog.Type == "collection" && !own(l.addon.addon)
}

// descriptionSlotsKey holds the slots of a read of a library's collections
// (see withSlots).
type descriptionSlotsKey struct{}

// withSlots returns ctx with slots of its own for a read of a library's
// collections: metaFetches descriptions fetched at once (see
// collectionMeta).
func withSlots(ctx context.Context) context.Context {
	return context.WithValue(ctx, descriptionSlotsKey{}, make(chan struct{}, metaFetches))
}

// collectionMeta describes the collection id of addon within one of the
// slots of ctx (see withSlots).
func (s *Service) collectionMeta(ctx context.Context, addon installed, id string) (stremio.Meta, error) {
	slots, _ := ctx.Value(descriptionSlotsKey{}).(chan struct{})
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return stremio.Meta{}, ctx.Err()
	}
	defer func() { <-slots }()
	return s.meta(ctx, addon, "collection", id)
}

// AppCollections lists the collections of catalog, one of the user's
// AppCatalogs of collections (see above), each followed by those within
// it, with the images their addon gives them: no generated image is drawn
// nor checked, as the metadata addon gives none. ErrNotFound reports any
// other catalog.
func (s *Service) AppCollections(ctx context.Context, user accounts.User, catalog accounts.ID) ([]AppCollection, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	l, ok := v.library(catalog)
	if !ok || !collectionLibrary(l) {
		return nil, ErrNotFound
	}
	return s.appCollections(context.WithValue(ctx, imagelessKey{}, true), v, l)
}

// collectionNode is a collection of a library, with its collection block,
// its sources and those within it merged (see AppCollection.Sources), and
// the collections within it.
type collectionNode struct {
	item    Item
	block   *stremio.Collection
	sources []stremio.CollectionSource
	within  []collectionNode
}

func (s *Service) appCollections(ctx context.Context, v view, l library) ([]AppCollection, error) {
	// The collections and their descriptions are waited for as a whole
	// listing waits for addons (see above).
	bounded, done := s.wholeBound(withSlots(ctx), wholeListingWait)
	defer done()
	page, err := s.libraryChildren(bounded, v, l, 0, WholeListing, "", false)
	if err != nil {
		// A library listed later lists no collection, until a later read
		// finds its page kept.
		if bounded.Err() != nil && ctx.Err() == nil {
			return nil, nil
		}
		return nil, err
	}
	s.translate(ctx, v, page.Items)
	tops := s.overridden(page.Items)
	nodes := make([]collectionNode, len(tops))
	var saved collectionRecords
	var group errgroup.Group
	group.SetLimit(metaFetches)
	for i, item := range tops {
		group.Go(func() error {
			meta, err := s.collectionMeta(bounded, l.addon, item.StremioID)
			nodes[i] = s.describeCollection(bounded, v, l, item, meta, err, 0, &saved)
			return nil
		})
	}
	_ = group.Wait()
	if err := s.save(ctx, saved.records); err != nil {
		return nil, err
	}
	var list []AppCollection
	seen := map[accounts.ID]bool{}
	var add func(n collectionNode, parent accounts.ID)
	add = func(n collectionNode, parent accounts.ID) {
		if seen[n.item.ID] {
			return
		}
		seen[n.item.ID] = true
		at := len(list)
		list = append(list, AppCollection{Item: n.item, Parent: parent, Addon: l.addon.addon.ID, Collection: n.block, Sources: n.sources})
		for _, child := range n.within {
			if !slices.ContainsFunc(list[at].Within, func(item Item) bool { return item.ID == child.item.ID }) {
				list[at].Within = append(list[at].Within, child.item)
			}
			add(child, n.item.ID)
		}
	}
	for _, n := range nodes {
		add(n, accounts.ID{})
	}
	return list, nil
}

// collectionRecords gathers the records of the collections within others
// that describeCollection found, which are saved together.
type collectionRecords struct {
	mu      sync.Mutex
	records []record
}

func (c *collectionRecords) add(r record) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.records = append(c.records, r)
}

// describeCollection describes item, a collection of l at depth depth
// within the library's, whose description is meta, or failed with err:
// its collection block, its sources merged with those of the collections
// within it the user is shown, which it describes in turn, adding their
// records to saved. A collection not described has neither. One followed
// no deeper has its own sources only, as far as its library's reach goes
// (see reachedCatalogs).
func (s *Service) describeCollection(ctx context.Context, v view, l library, item Item, meta stremio.Meta, err error, depth int, saved *collectionRecords) collectionNode {
	node := collectionNode{item: item}
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Debug("A collection could not be described", "collection", item.StremioID, "error", err)
		}
		return node
	}
	if meta.Collection == nil {
		return node
	}
	node.block = ownSources(l.addon, meta.Collection)
	node.sources = slices.Clone(node.block.Sources)
	if depth+1 >= maxNesting {
		return node
	}
	within := make([]*collectionNode, len(meta.Collection.Items))
	var group errgroup.Group
	group.SetLimit(metaFetches)
	for i, sub := range meta.Collection.Items {
		if sub.ID == "" || sub.ID == meta.ID || slices.ContainsFunc(meta.Collection.Items[:i], func(m stremio.Meta) bool { return m.ID == sub.ID }) {
			continue
		}
		group.Go(func() error {
			// Its description is fetched within the slots before it is
			// judged, which reads it kept.
			full, err := s.collectionMeta(ctx, l.addon, sub.ID)
			if shown, decided := s.collectionShown(ctx, v, l.addon, sub, l.maxItems); !shown || !decided {
				return nil
			}
			child, r := s.collectionItem(l.addon.addon.ID, sub, item.ID, l.addon.confined, v.country)
			saved.add(r)
			described := s.describeCollection(ctx, v, l, child, full, err, depth+1, saved)
			within[i] = &described
			return nil
		})
	}
	_ = group.Wait()
	var items []Item
	for _, n := range within {
		if n == nil {
			continue
		}
		node.within = append(node.within, *n)
		node.sources = append(node.sources, n.sources...)
		items = append(items, n.item)
	}
	s.translate(ctx, v, items)
	for i, shown := range s.overridden(items) {
		node.within[i].item = shown
	}
	return node
}

// ownSources is block, a collection block of addon's, with the sources of
// addon's own catalogs alone, those its manifest declares, named by no
// addon: Polyfin lists a collection's titles from its own addon's
// catalogs only (see collectionSources).
func ownSources(addon installed, block *stremio.Collection) *stremio.Collection {
	own := *block
	own.Sources = nil
	for _, src := range block.Sources {
		if src.AddonID != "" && src.AddonID != addon.addon.Manifest.ID {
			continue
		}
		if _, ok := addon.addon.Manifest.Catalog(src.Type, src.CatalogID); ok {
			src.AddonID = ""
			own.Sources = append(own.Sources, src)
		}
	}
	return &own
}

// AppCollection describes id, a collection of one of the user's
// collection libraries as AppCollections lists it, with that library. Its
// item takes from the collection's description what its listing lacks,
// as its artwork does (see Artwork): its background and logo, which
// collection catalogs rarely list, and its overview. ErrNotFound reports
// any other item.
func (s *Service) AppCollection(ctx context.Context, user accounts.User, id accounts.ID) (AppCollection, accounts.ID, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return AppCollection{}, accounts.ID{}, err
	}
	r, err := s.load(ctx, id)
	if err != nil {
		return AppCollection{}, accounts.ID{}, err
	}
	l, ok := s.collectionLibraryOf(ctx, v, r)
	if r.Kind != KindCollection || !ok {
		return AppCollection{}, accounts.ID{}, ErrNotFound
	}
	list, err := s.appCollections(ctx, v, l)
	if err != nil {
		return AppCollection{}, accounts.ID{}, err
	}
	at := slices.IndexFunc(list, func(c AppCollection) bool { return c.Item.ID == id })
	if at < 0 {
		return AppCollection{}, accounts.ID{}, ErrNotFound
	}
	c := list[at]
	// The listing described the collection just now: its description is
	// kept, unless the addon did not give it in time.
	if full, err := s.meta(describedOnly(ctx), l.addon, "collection", c.Item.StremioID); err == nil {
		described := Item{ID: c.Item.ID, Kind: KindCollection}
		s.fromMeta(&described, full, v.country)
		c.Item.Images = withLocal(described.Images, c.Item.Images)
		c.Item.Overview = cmp.Or(c.Item.Overview, described.Overview)
	}
	return c, l.item.ID, nil
}

// collectionLibraryOf finds the collection library of the user of v that
// the collection r was listed in, through the collections it was listed
// in.
func (s *Service) collectionLibraryOf(ctx context.Context, v view, r record) (library, bool) {
	parent := r.Parent
	for depth := 0; parent != nil && depth <= maxNesting; depth++ {
		if l, ok := v.library(*parent); ok {
			return l, collectionLibrary(l)
		}
		up, err := s.load(ctx, *parent)
		if err != nil || up.Kind != KindCollection {
			return library{}, false
		}
		parent = up.Parent
	}
	return library{}, false
}

// AppMirror is a metadata addon behind some of the user's collection
// libraries, as the addon for Stremio apps mirrors it (see the jellyfin
// package's stremiocollections.go).
type AppMirror struct {
	// Addon is the addon.
	Addon accounts.ID
	// Catalogs are those of its catalogs the user reaches through their
	// collection libraries, as its manifest declares them, in its order:
	// the libraries' collection catalogs and every catalog their
	// collections, and those within them, use as sources.
	Catalogs []stremio.Catalog
	// Libraries are the user's libraries of its collection catalogs, by
	// catalog identifier.
	Libraries map[string]accounts.ID
}

// AppMirrors lists the addons behind libraries, the user's libraries of
// collections among their AppCatalogs, in the order of their first
// library, each with the catalogs the user reaches through those
// libraries (see AppMirror). A library's collections and their
// descriptions, and those within them, are read as AppCollections reads
// them, the libraries at once, waiting wholeListingWait at most: the
// sources of a collection read later are reached in a later read. A
// library of another user, or hidden from the user, reaches nothing.
func (s *Service) AppMirrors(ctx context.Context, user accounts.User, libraries []accounts.ID) ([]AppMirror, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	var mirrors []AppMirror
	var reached []map[mirrorRef]bool
	var reads []library
	for _, id := range libraries {
		l, ok := v.library(id)
		if !ok || !collectionLibrary(l) {
			continue
		}
		at := slices.IndexFunc(mirrors, func(m AppMirror) bool { return m.Addon == l.addon.addon.ID })
		if at < 0 {
			at = len(mirrors)
			mirrors = append(mirrors, AppMirror{Addon: l.addon.addon.ID, Libraries: map[string]accounts.ID{}})
			reached = append(reached, map[mirrorRef]bool{})
		}
		mirrors[at].Libraries[l.catalog.ID] = l.item.ID
		reads = append(reads, l)
	}
	sources := make([][]mirrorRef, len(reads))
	var group errgroup.Group
	for i, l := range reads {
		group.Go(func() error {
			sources[i] = s.reachedCatalogs(ctx, v, l)
			return nil
		})
	}
	_ = group.Wait()
	for i, l := range reads {
		at := slices.IndexFunc(mirrors, func(m AppMirror) bool { return m.Addon == l.addon.addon.ID })
		reached[at][mirrorRef{l.catalog.Type, l.catalog.ID}] = true
		for _, ref := range sources[i] {
			reached[at][ref] = true
		}
	}
	for i, m := range mirrors {
		addon, _ := v.addon(m.Addon)
		for _, c := range addon.addon.Manifest.Catalogs {
			if reached[i][mirrorRef{c.Type, c.ID}] {
				mirrors[i].Catalogs = append(mirrors[i].Catalogs, c)
			}
		}
	}
	return mirrors, ctx.Err()
}

// mirrorRef names a catalog of an addon by its type and identifier.
type mirrorRef struct{ typ, id string }

// reachedCatalogs lists the catalogs of l's addon the collections of l,
// a collection library, use as sources, and those within them, as far
// as a collection's listing follows them (see collectionSources): its
// collections and their descriptions waited for as AppCollections waits,
// without their images, which the catalogs need not. A restricted user's
// collections are read as AppCollections reads them, judged at each
// level, so that a catalog only collections hidden from them use is not
// theirs.
func (s *Service) reachedCatalogs(ctx context.Context, v view, l library) []mirrorRef {
	if v.narrows() {
		// A restricted user reaches only the collections shown to them.
		list, err := s.appCollections(context.WithValue(ctx, imagelessKey{}, true), v, l)
		if err != nil {
			if ctx.Err() == nil {
				s.logger.Warn("The collections of a library could not be read", "library", l.item.ID, "error", err)
			}
			return nil
		}
		var refs []mirrorRef
		for _, c := range list {
			for _, src := range c.Sources {
				refs = append(refs, mirrorRef{src.Type, src.CatalogID})
			}
		}
		return refs
	}
	bounded, done := s.wholeBound(withSlots(context.WithValue(ctx, imagelessKey{}, true)), wholeListingWait)
	defer done()
	page, err := s.libraryChildren(bounded, v, l, 0, WholeListing, "", false)
	if err != nil {
		if ctx.Err() == nil && bounded.Err() == nil {
			s.logger.Warn("The collections of a library could not be read", "library", l.item.ID, "error", err)
		}
		return nil
	}
	found := make([][]source, len(page.Items))
	var group errgroup.Group
	group.SetLimit(metaFetches)
	for i, item := range page.Items {
		group.Go(func() error {
			if meta, err := s.collectionMeta(bounded, l.addon, item.StremioID); err == nil {
				found[i], _ = s.collectionSources(bounded, l.addon, meta, l.maxItems, false)
			}
			return nil
		})
	}
	_ = group.Wait()
	var refs []mirrorRef
	for _, list := range found {
		for _, src := range list {
			refs = append(refs, mirrorRef{src.catalog.Type, src.catalog.ID})
		}
	}
	return refs
}

// AppMirrored finds the catalog of addon of a type and an identifier
// among those the user reaches through libraries (see AppMirrors), with
// the library it is when it is one of the user's collection catalogs,
// zero otherwise. ErrNotFound reports any other catalog.
func (s *Service) AppMirrored(ctx context.Context, user accounts.User, libraries []accounts.ID, addon accounts.ID, catalogType, id string) (stremio.Catalog, accounts.ID, error) {
	mirrors, err := s.AppMirrors(ctx, user, libraries)
	if err != nil {
		return stremio.Catalog{}, accounts.ID{}, err
	}
	for _, m := range mirrors {
		if m.Addon != addon {
			continue
		}
		for _, c := range m.Catalogs {
			if c.Type == catalogType && c.ID == id {
				library := accounts.ID{}
				if c.Type == "collection" {
					library = m.Libraries[c.ID]
				}
				return c, library, nil
			}
		}
	}
	return stremio.Catalog{}, accounts.ID{}, ErrNotFound
}

// AppMirrorTitles lists count of the titles of catalog, a catalog of
// addon of titles the user reaches (see AppMirrored), from start,
// narrowed to genre or searching search when set, as a collection that
// groups that catalog alone lists them (see collectionChildren): within
// the user's rules, up to the maximum of the user's first library of
// addon's collections, its pages starting where the app asks. A page
// short only as its titles wait for their rating is read again, as
// addonPage reads one. Titles are recorded under that library, as its
// collections' are.
func (s *Service) AppMirrorTitles(ctx context.Context, user accounts.User, libraries []accounts.ID, addon accounts.ID, catalog stremio.Catalog, genre, search string,
	start, count int) (AppWindow, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return AppWindow{}, err
	}
	at := slices.IndexFunc(libraries, func(id accounts.ID) bool {
		l, ok := v.library(id)
		return ok && collectionLibrary(l) && l.addon.addon.ID == addon
	})
	if at < 0 {
		return AppWindow{}, ErrNotFound
	}
	l, _ := v.library(libraries[at])
	src := source{addon: l.addon, catalog: catalog, genre: genre, search: search, max: l.maxItems}
	if start > 0 {
		ctx = WithOpening(ctx)
	}
	page, err := s.awaitedPage(ctx, v, count, func(judged view) (Page, error) {
		return s.sourceChildren(ctx, judged, l, src, start, withinMax(start, count, l.maxItems))
	})
	if err != nil {
		return AppWindow{}, err
	}
	next := start + len(page.Items)
	s.translate(ctx, v, page.Items)
	return AppWindow{Items: s.overridden(page.Items), Next: next, End: !page.More}, nil
}

// sourceChildren lists src, a catalog of l's addon, as a collection of l
// that groups it alone lists its titles (see collectionChildren), under
// l.
func (s *Service) sourceChildren(ctx context.Context, v view, l library, src source, start, count int) (Page, error) {
	if count <= 0 {
		return Page{}, nil
	}
	titles, total, err := s.merged(ctx, v, []source{src}, start, count)
	if err != nil {
		return Page{}, err
	}
	var items []Item
	var records []record
	for _, title := range titles {
		item, r, err := title.title(s, l.item.ID, v.country)
		if err != nil {
			continue
		}
		items, records = append(items, item), append(records, r)
	}
	s.shapeOthers(ctx, v, items, records)
	result := page(items, start, totalWithinMax(total, l.maxItems))
	if result.More {
		s.prefetch(ctx, v, l.addon, func(ctx context.Context) { _, _, _ = s.merged(ctx, v, []source{src}, start+count, count) })
	}
	return result, s.save(ctx, records)
}
