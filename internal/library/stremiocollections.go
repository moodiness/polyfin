package library

import (
	"cmp"
	"context"
	"slices"
	"strconv"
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
// shown left out. A collection's titles of a kind are those its Jellyfin
// listing narrowed to that kind lists (see collectionChildren and
// WithKinds), read through the catalog pages Polyfin keeps.
//
// The collections' descriptions tell which collections each holds and
// which kinds of titles it lists. The library's collections and their
// descriptions are waited for as a whole listing waits for addons (see
// wholeListingWait): a library listed later lists no collection, a
// collection described later lists without kinds, and a collection within
// another judged later is left out, until a later read finds them kept,
// the reads under way going on (see keptMeta). The descriptions of the
// collections followed are fetched metaFetches at a time for each library
// read (see withSlots); those of the collections below the deepest one
// followed, and a restricted user's judgements of the collections (see
// collectionShown), are fetched as a collection's listing fetches them.

// AppCollection is a collection of one of the user's collection libraries,
// as the addon for Stremio apps lists it.
type AppCollection struct {
	// Item is the collection as Jellyfin apps get it.
	Item Item
	// Name names the collection among its library's, alone: Stremio apps
	// send it back to ask for its titles. A collection within another is
	// named after it, "Parent › Child", as two collections may each hold
	// one of a name; a name an earlier collection of the library took is
	// followed by its count, "Name (2)".
	Name string
	// Kinds are the kinds of titles its catalogs list, those of the
	// collections within it the user is shown included: KindMovie,
	// KindSeries, or both, in that order; none for a collection not
	// described.
	Kinds []Kind
	// Parent is the collection it is within, zero for one its library
	// lists; Within are the collections within it.
	Parent accounts.ID
	Within []Item
}

// collectionSeparator joins the name of a collection within another to
// the name of the other (see AppCollection.Name).
const collectionSeparator = " › "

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
// it. Without images, their generated images are neither drawn nor
// checked, as a read that shows none of them needs none. ErrNotFound
// reports any other catalog.
func (s *Service) AppCollections(ctx context.Context, user accounts.User, catalog accounts.ID, images bool) ([]AppCollection, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	l, ok := v.library(catalog)
	if !ok || !collectionLibrary(l) {
		return nil, ErrNotFound
	}
	if !images {
		ctx = context.WithValue(ctx, imagelessKey{}, true)
	}
	return s.appCollections(ctx, v, l)
}

// collectionNode is a collection of a library, with the kinds of its
// titles and the collections within it.
type collectionNode struct {
	item   Item
	kinds  []Kind
	within []collectionNode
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
	taken := map[string]bool{}
	var add func(n collectionNode, parent accounts.ID, prefix string)
	add = func(n collectionNode, parent accounts.ID, prefix string) {
		if seen[n.item.ID] {
			return
		}
		seen[n.item.ID] = true
		name := prefix + n.item.Name
		for count := 2; taken[name]; count++ {
			name = prefix + n.item.Name + " (" + strconv.Itoa(count) + ")"
		}
		taken[name] = true
		at := len(list)
		list = append(list, AppCollection{Item: n.item, Name: name, Kinds: n.kinds, Parent: parent})
		for _, child := range n.within {
			if !slices.ContainsFunc(list[at].Within, func(item Item) bool { return item.ID == child.item.ID }) {
				list[at].Within = append(list[at].Within, child.item)
			}
			add(child, n.item.ID, name+collectionSeparator)
		}
	}
	for _, n := range nodes {
		add(n, accounts.ID{}, "")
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
// the kinds of titles of its own catalogs and of the collections within it
// the user is shown, which it describes in turn, adding their records to
// saved. A collection not described has neither. The collections within
// one that is followed no deeper count as its listing reads them.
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
	movies, series := false, false
	count := func(catalogType string) {
		kind, told := listedKind(catalogType)
		movies = movies || !told || kind == KindMovie
		series = series || !told || kind == KindSeries
	}
	if depth+1 >= maxNesting {
		sources, _ := s.collectionSources(ctx, l.addon, meta, l.maxItems, false)
		for _, src := range sources {
			count(src.catalog.Type)
		}
		node.kinds = kindsOf(movies, series)
		return node
	}
	for _, ref := range meta.Collection.Sources {
		if catalog, ok := l.addon.addon.Manifest.Catalog(ref.Type, ref.CatalogID); ok {
			count(catalog.Type)
		}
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
		items = append(items, n.item)
		movies = movies || slices.Contains(n.kinds, KindMovie)
		series = series || slices.Contains(n.kinds, KindSeries)
	}
	node.kinds = kindsOf(movies, series)
	s.translate(ctx, v, items)
	for i, shown := range s.overridden(items) {
		node.within[i].item = shown
	}
	return node
}

// kindsOf lists the kinds of titles a collection lists, movies, series or
// both, in that order.
func kindsOf(movies, series bool) []Kind {
	var kinds []Kind
	if movies {
		kinds = append(kinds, KindMovie)
	}
	if series {
		kinds = append(kinds, KindSeries)
	}
	return kinds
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

// AppCollectionTitles lists count of the titles of kind, movies or series,
// of the collection of catalog, one of the user's AppCatalogs of
// collections, that AppCollections names name, from start, as the
// collection's Jellyfin listing narrowed to that kind lists them (see
// above): within the user's rules, its pages starting where the app asks.
// A page short only as its titles wait for their rating is read again, as
// addonPage reads one. No collection of that name, or none with titles
// of that kind, lists none.
func (s *Service) AppCollectionTitles(ctx context.Context, user accounts.User, catalog accounts.ID, name string, kind Kind, start, count int) (AppWindow, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return AppWindow{}, err
	}
	l, ok := v.library(catalog)
	if !ok || !collectionLibrary(l) {
		return AppWindow{}, ErrNotFound
	}
	list, err := s.appCollections(context.WithValue(ctx, imagelessKey{}, true), v, l)
	if err != nil {
		return AppWindow{}, err
	}
	at := slices.IndexFunc(list, func(c AppCollection) bool { return c.Name == name })
	if at < 0 || !slices.Contains(list[at].Kinds, kind) {
		return AppWindow{Next: start, End: true}, nil
	}
	r, err := s.load(ctx, list[at].Item.ID)
	if err != nil {
		return AppWindow{}, err
	}
	if start > 0 {
		ctx = WithOpening(ctx)
	}
	ctx = WithKinds(ctx, func(k Kind) bool { return k == kind })
	page, err := s.awaitedPage(ctx, v, count, func(judged view) (Page, error) {
		return s.collectionChildren(ctx, judged, r, start, count, false)
	})
	if err != nil {
		return AppWindow{}, err
	}
	next := start + len(page.Items)
	// A catalog whose type does not tell its titles' may list others.
	items := slices.DeleteFunc(page.Items, func(item Item) bool { return item.Kind != kind })
	s.translate(ctx, v, items)
	return AppWindow{Items: s.overridden(items), Next: next, End: !page.More}, nil
}
