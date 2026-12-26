package library

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/cache"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/localization"
	"github.com/moodiness/polyfin/internal/ratings"
	"github.com/moodiness/polyfin/internal/smartlists"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/userdata"
)

// Smart lists (see package smartlists) draw from catalogs of the addons a
// user reaches, of their IPTV sources' movies and series, and of their
// local folders and network shares, and keep the titles that match their
// rules. Each addon's catalog is read up to its maximum, the library's own
// when it is one of the user's libraries, else the catalog limit, from the
// pages kept and refreshed as any library's; a single genre the rules
// require, which the catalog offers in its genre filter, is asked of the
// addon instead of reading the whole catalog. Polyfin's own sources store
// their titles: each of their catalogs is read whole in one query (see
// smartStored). The rules are applied when the list is listed, those on
// what the user did with the titles at each listing.
//
// What a catalog page gives of a title (genres, year, IMDb rating,
// runtime, content rating, people, release date) is completed by its
// description, when one is kept: the language, the countries, and the
// episodes of a series a list sorts by its latest episode, come only with
// it. A local folder's title is described by the addons that describe its
// identifier, an IPTV source's by those that describe its IMDb identifier;
// one of neither has its listing alone. Descriptions missing are read in
// the background, a few at a time, so that the list grows as they come;
// until then, a title whose rules depend on them is left out, and a series
// sorted by its episodes comes last. The votes of a title's IMDb rating
// and its critics' and Metacritic scores come from MDBList (see
// ratings.go), and its studios from TMDB (see studios.go), the same way.
// Its tags are an administrator's, and whether a local folder holds a file
// of it is asked of the folders in one query (see smartLocalFiles), as its
// date added is of the titles first seen (see smartAdded). A series'
// status comes with its listing when the listing gives one, else with its
// description, and its seasons are counted in the descriptions kept.

const (
	// smartWait bounds how long a listing of a list waits for the pages it
	// needs: past it, the list is judged from the pages kept, and the
	// others are read in the background for the next listing.
	smartWait = 3 * time.Second
	// smartReadTime bounds a background read of a catalog for a list.
	smartReadTime = 5 * time.Minute
	// smartBytes bounds what the titles kept for lists take (see
	// smartEntry), as the catalog pages kept are bounded: the titles of a
	// list larger than that on their own are read again from the pages at
	// each listing.
	smartBytes = 128 << 20
	// smartLookups bounds the descriptions one listing of a list asks
	// for, and smartFetches the descriptions asked for at once, across
	// lists.
	smartLookups = 50
	smartFetches = 4
	// SmartPreviewTitles bounds the titles a preview lists.
	SmartPreviewTitles = 200
)

// SmartListItemID is the item of a smart list in Jellyfin apps.
func SmartListItemID(id accounts.ID) accounts.ID { return itemID("smartlist|" + id.String()) }

// smartList is a smart list a user sees, with its item: a library, or a
// collection. search is set for the collection of a search in plain words
// (see plainsearch.go), which is neither in the Collections view nor given
// an image.
type smartList struct {
	item   Item
	list   smartlists.List
	search bool
}

func (v view) smartList(id accounts.ID) (smartList, bool) {
	for _, l := range v.smart {
		if l.item.ID == id {
			return l, true
		}
	}
	return smartList{}, false
}

// smartItem describes a list as apps see it: a collection, or a library of
// movies or series when every catalog it draws from holds them, else a
// library without type, which apps give a home row.
func smartItem(l smartlists.List) Item {
	item := Item{ID: SmartListItemID(l.ID), Name: l.Name}
	if l.ShownAs == smartlists.ShownAsCollection {
		item.Kind = KindCollection
		return item
	}
	item.Kind = KindLibrary
	types := map[string]bool{}
	for _, c := range l.Catalogs {
		types[collectionType(c.Type)] = true
	}
	for t := range types {
		if len(types) == 1 && (t == "movies" || t == "tvshows") {
			item.CollectionType = t
		}
	}
	return item
}

// smartLists adds to v the lists user sees of lists, those Seen gives for
// the view's scopes: the server's when the view holds the server's
// addons, but those the user may not see, as the server's libraries; the
// user's own when it holds theirs.
func (s *Service) smartLists(v *view, user accounts.User, lists []smartlists.List) {
	for _, l := range lists {
		item := smartItem(l)
		if l.Owner == nil && slices.Contains(user.HiddenLibraries, item.ID) {
			continue
		}
		v.smart = append(v.smart, smartList{item: item, list: l})
	}
}

// SmartCollections lists the smart lists user sees as collections, in
// order.
func (s *Service) SmartCollections(ctx context.Context, user accounts.User) ([]Item, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, l := range v.smart {
		if l.item.Kind == KindCollection && !l.search {
			items = append(items, l.item)
		}
	}
	s.smartCollectionImages(ctx, v, items)
	return s.overridden(items), nil
}

// IsSmartList reports whether id is one of the smart lists user sees.
func (s *Service) IsSmartList(ctx context.Context, user accounts.User, id accounts.ID) (bool, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return false, err
	}
	_, ok := v.smartList(id)
	return ok, nil
}

// smartTitle is a title a list read from its catalogs: its item, the
// record that finds it again, and what is known of it, but what the user
// did with it. described is set once its description was read; genre is
// the genre its catalog was narrowed to, if any; episodes are the dates of
// a series' episodes its description gives, when a sort needs them; held
// is set for a movie the wait for its digital release holds back.
type smartTitle struct {
	item      Item
	record    record
	title     smartlists.Title
	described bool
	genre     string
	episodes  episodeDates
	held      bool
}

// smartKey identifies the titles read for a list, as it was saved, by the
// catalogs that read them (see smartReader): users who reach the same
// catalogs the same way share them, what each did with the titles being
// applied at each listing (see smartStates).
type smartKey struct {
	list    accounts.ID
	updated time.Time
	reader  string
}

// smartReader tells apart the ways sources are read: by which addon, at
// which address and how far, narrowed to which genre. A listing that
// leaves titles out by their rating or genres reads them apart (see
// visibleMetas): a user whose parental control or blocked genres hide
// titles, as the titles they are shown differ, and a listing narrowed by
// its titles' ratings, by its rating filter. The titles a user hid tell no
// reader apart: they are read for every user, and left out at each
// listing (see smartMatches).
func smartReader(v view, sources []source) string {
	var b strings.Builder
	if v.restricted() {
		b.WriteString("user " + v.user.String() + "\n")
	}
	if v.query.active {
		b.WriteString("rating " + v.query.signature() + "\n")
	}
	for _, src := range sources {
		fmt.Fprintf(&b, "%s %s %t %q %q %q %d\n", src.addon.addon.ID, configOf(src.addon.addon), src.addon.confined,
			src.catalog.Type, src.catalog.ID, src.genre, v.limit(src))
	}
	return b.String()
}

// signature tells apart the rating filters that keep different titles,
// for smartReader.
func (q ratingQuery) signature() string {
	score := func(s *localization.Score) string {
		if s == nil {
			return "-"
		}
		return fmt.Sprintf("%d.%d", s.Score, subScore(*s))
	}
	has := "-"
	if q.hasOfficial != nil {
		has = fmt.Sprint(*q.hasOfficial)
	}
	return fmt.Sprintf("%s %s %t %s %q", score(q.min), score(q.max), q.unratedOnly, has, q.officials)
}

// smartResult is a list as it stands for a user: the titles it lists, in
// order and within its maximum, how many matched before the maximum, how
// many may match once their description is read, and whether every
// catalog was read to its maximum, without waiting past smartWait.
type smartResult struct {
	// Each listing builds its own candidates. Keep and reorder references
	// to them, so sorting does not move whole records and their metadata.
	titles   []*smartTitle
	matched  int
	unknown  int
	complete bool
}

// smartChildren lists a smart list's titles from start. A listing that
// keeps only some kinds of items (see WithKinds) lists those alone, out of
// those alone.
func (s *Service) smartChildren(ctx context.Context, v view, l smartList, start, count int) (Page, error) {
	p, records, err := s.smartPage(ctx, v, l, start, count)
	if err != nil {
		return Page{}, err
	}
	return p, s.save(ctx, records)
}

// smartPage resolves membership before paging. A filter menu needs the
// same records as a listing, but need not store every title it examines.
func (s *Service) smartPage(ctx context.Context, v view, l smartList, start, count int) (Page, []record, error) {
	result, err := s.smartMatches(ctx, v, l.list)
	if err != nil {
		return Page{}, nil, err
	}
	titles := slices.DeleteFunc(result.titles, func(t *smartTitle) bool { return !keepsKind(ctx, t.item.Kind) })
	if start >= len(titles) {
		return Page{Total: len(titles)}, nil, nil
	}
	window := titles[start:min(start+count, len(titles))]
	items := make([]Item, 0, len(window))
	records := make([]record, 0, len(window))
	parent := l.item.ID
	now := s.now()
	for _, t := range window {
		item, r := t.item, t.record
		item.ParentID, r.Parent = parent, &parent
		// A movie to come shows when it is out at home.
		if out := t.title.HomeRelease; !t.title.Series && t.title.HomeReleaseKnown && out.After(now) {
			item.PremiereDate = &out
			homeReleaseNote(&item, v.words, out)
		}
		items, records = append(items, item), append(records, r)
	}
	return page(items, start, len(titles)), records, nil
}

// smartMatches judges the titles a list reads for the user of v, sorts
// those it keeps and cuts them to its maximum. Titles whose rules depend on
// a description not read yet are left out, and their descriptions read in
// the background. Movies waiting for their digital release are left out
// but by lists of upcoming titles (see smartlists.Rule.Upcoming).
func (s *Service) smartMatches(ctx context.Context, v view, list smartlists.List) (smartResult, error) {
	// Judging and describing an IPTV source's titles reads its state for
	// each of them: once for the whole listing (see iptv.CheckOnce).
	ctx = iptv.CheckOnce(ctx)
	candidates, complete, err := s.smartCandidates(ctx, v, list)
	if err != nil {
		return smartResult{}, err
	}
	states, err := s.smartStates(ctx, v, list, candidates)
	if err != nil {
		return smartResult{}, err
	}
	if err := s.smartElsewhere(ctx, list, candidates); err != nil {
		return smartResult{}, err
	}
	if err := s.smartReleases(ctx, v, list, candidates); err != nil {
		return smartResult{}, err
	}
	if err := s.smartLocalFiles(ctx, v, list, candidates); err != nil {
		return smartResult{}, err
	}
	if err := s.smartAdded(ctx, v, list, candidates); err != nil {
		return smartResult{}, err
	}
	upcoming := list.Rules.Upcoming()
	result := smartResult{complete: complete}
	var undescribed []record
	today := s.now()
	for i := range candidates {
		c := &candidates[i]
		// The titles read for a list are those of every user who reads its
		// catalogs the same way (see smartCandidates): the caller's hidden
		// ones leave at each listing, as their played titles do.
		if v.hidden.Hides(c.item) || c.held && !upcoming {
			continue
		}
		c.title.State, c.title.Today = states[c.item.ID], today
		switch list.Keeps(c.title) {
		case smartlists.Yes:
			result.titles = append(result.titles, c)
			// A series sorted by its episodes waits for them, listed last.
			if !c.described && c.title.Series && sortsByEpisodes(list.Sort) {
				undescribed = append(undescribed, v.describedAs(c.record))
			}
		case smartlists.Unknown:
			result.unknown++
			if !c.described {
				undescribed = append(undescribed, v.describedAs(c.record))
			}
		}
	}
	s.describeLater(ctx, v, list.Owner == nil, undescribed)
	sortSmart(result.titles, list, v.user, today)
	result.matched = len(result.titles)
	if list.MaxItems > 0 && len(result.titles) > list.MaxItems {
		result.titles = result.titles[:list.MaxItems]
	}
	return result, nil
}

// smartEntry is what a list's catalogs gave, kept for its next listings
// (see smartCandidates): each catalog's titles as read, at which version
// of its pages (see catalogVersions), and whether pages it lacked left it
// short; at is when every catalog was last read. lookups, set for a
// catalog whose read stopped at titles whose rating or genres it looked up,
// counts those lookups (see readLookups). The titles are merged from them
// again at each listing, which takes a fraction of reading them, and keeps
// an administrator's edits current.
type smartEntry struct {
	lists    [][]stremio.Meta
	versions []uint64
	missing  []bool
	lookups  []*readLookups
	at       time.Time
}

// smartEntrySize is the memory entry holds, a size for the cache's bound
// (see cache.MemorySize), its strings included: they outlive the pages
// they were read from.
func smartEntrySize(entry smartEntry) int {
	size := 0
	for _, metas := range entry.lists {
		size += cache.MemorySize(metas)
	}
	return size
}

// newSmartCache returns the cache of the titles read for lists, bounded
// to maxBytes. Its entries last as long as the pages kept: what reads
// them again is a change of their catalogs (see smartCandidates).
func (s *Service) newSmartCache(maxBytes int) *cache.Cache[smartKey, smartEntry] {
	return cache.NewLasting[smartKey, smartEntry](200, s.keptCatalogLife, func() time.Time { return s.now() }).Sized(maxBytes, smartEntrySize)
}

// smartCandidates returns the titles a list's catalogs list, one of each
// catalog in turn, each once, with what is known of them, the titles the
// user hid included: they are left out at each listing (see smartMatches),
// so that a title hidden or shown again changes the list at once.
//
// Those read for a saved list serve its next listings, for every user who
// reads its catalogs the same way (see smartKey), as long as its catalogs'
// pages stay as they were read (see catalogVersions), at most until they
// are past their refresh age: the list's rules edited, or a catalog
// added, removed or read to another maximum, make another key. A catalog
// whose pages changed since, or which lacked pages, is read again alone,
// and the titles merged again; so is one whose read stopped at titles
// whose rating was looked up, once those lookups ended, so that a list a
// user under parental control opens fills in as ratings are learned.
// Past the refresh age, every catalog is read again, which refreshes their
// pages in the background. A list whose catalogs lacked pages is not
// complete. A read that takes kept pages
// only (see withKeptOnly) takes the titles kept whatever their age, and
// keeps none; one that refreshes neither takes nor keeps any. The
// descriptions of the titles not described then are looked for again at
// each listing, as they come in the background.
//
// The listings of a saved list that read it at once for the same reader,
// the same way (see smartMode), share one read (see smartShared): Home
// lists a list several times at once, and apps retry.
func (s *Service) smartCandidates(ctx context.Context, v view, list smartlists.List) ([]smartTitle, bool, error) {
	sources := s.smartSources(v, list)
	key := smartKey{list.ID, list.UpdatedAt, smartReader(v, sources)}
	saved := list.ID != (accounts.ID{}) && !refreshing(ctx)
	entry, found, read, _ := s.smartKept(ctx, v, sources, key, saved)
	if !found || slices.Contains(read, true) {
		var err error
		if entry, err = s.smartShared(ctx, v, sources, key, saved); err != nil {
			return nil, false, err
		}
	}
	titles := s.smartFacts(sources, entry.lists, v.country)
	return titles, !slices.Contains(entry.missing, true), s.smartDescribed(ctx, v, list, titles)
}

// smartKept returns the titles kept for a list's key, if found, which of
// its catalogs a listing reads again (see smartCandidates), and whether
// it reads every one, the titles kept being past their refresh age; a
// read that takes kept pages only reads none of a list found.
func (s *Service) smartKept(ctx context.Context, v view, sources []source, key smartKey, saved bool) (kept smartEntry, found bool, read []bool,
	whole bool) {
	if saved {
		kept, found = s.smartCache.Get(key)
	}
	read = make([]bool, len(sources))
	if found && keptOnly(ctx) {
		return kept, true, read, false
	}
	whole = !found || s.now().Sub(kept.at) >= s.catalogLife()
	for i, src := range sources {
		// A catalog whose read stopped at titles being looked up is read
		// again once that helps: the lookups taught something, and this
		// listing may start more.
		read[i] = whole || kept.missing[i] || kept.versions[i] != s.smartVersion(src) || kept.lookups[i].due() && v.lookups.Load() < maxRatingLookups
	}
	return kept, found, read, whole
}

// smartMode is how a read of a list's catalogs goes (see smartShared):
// from the pages kept only (see keptOnly), those in memory only (see
// readyOnly), behind the pages requests wait for (see yielding), and
// paced as background work's (see Background).
type smartMode struct{ keptOnly, keptOrLater, readyOnly, yielding, background bool }

func smartModeOf(ctx context.Context) smartMode {
	return smartMode{keptOnly(ctx), keptOrLater(ctx), readyOnly(ctx), yielding(ctx), markOf(ctx).background}
}

// smartShared reads the catalogs of a list that smartKept tells, and keeps
// what they gave for the next listings. A saved list's read is shared by
// the listings of key that read it the same way at once, each waiting for
// it as long as its own request lasts; the read goes on once they gave
// up, and keeps what it read, for an app that retries. The shared read is
// the first listing's: it reads as that one does, with its deadline for
// the ratings looked up and its share of lookups (see lookUpTraits). A
// listing that joins it later waits for it no longer than the first, its
// own deadline being later, and keeps its own share for its request's
// other listings; waiting for the latest deadline instead would have the
// first listing wait for every later one, and an app that retries keep a
// read going. The catalogs to read are told again once the read starts, as
// one that ended meanwhile may have kept them.
func (s *Service) smartShared(ctx context.Context, v view, sources []source, key smartKey, saved bool) (smartEntry, error) {
	if !saved {
		return s.smartReadAll(ctx, v, sources, key, false)
	}
	shared, err := s.shared(ctx, fmt.Sprintf("smart read %v %d %+v %q", key.list, key.updated.UnixNano(), smartModeOf(ctx), key.reader),
		func(ctx context.Context) (any, error) { return s.smartReadAll(ctx, v, sources, key, true) })
	if err != nil {
		return smartEntry{}, err
	}
	return shared.(smartEntry), nil
}

// smartReadAll reads the catalogs of a list that smartKept tells, with the
// titles kept of the others, and keeps them for a saved list, but for a
// read that takes kept pages only.
func (s *Service) smartReadAll(ctx context.Context, v view, sources []source, key smartKey, saved bool) (smartEntry, error) {
	kept, found, read, whole := s.smartKept(ctx, v, sources, key, saved)
	if found && !slices.Contains(read, true) {
		return kept, nil
	}
	reader := v
	reader.hidden = nil
	// Movies waiting for their digital release are read too: each listing
	// tells whether the list keeps them (see smartMatches).
	reader.upcoming = true
	lists, versions, missing, lookups := s.smartRead(ctx, reader, sources, read)
	if ctx.Err() != nil {
		return smartEntry{}, ctx.Err()
	}
	entry := smartEntry{lists: lists, versions: versions, missing: missing, lookups: lookups, at: s.now()}
	if !whole {
		entry.at = kept.at
		for i := range sources {
			if !read[i] {
				lists[i], versions[i], lookups[i] = kept.lists[i], kept.versions[i], kept.lookups[i]
			}
		}
	}
	if saved && !keptOnly(ctx) {
		s.smartCache.Put(key, entry)
	}
	return entry, nil
}

// smartSources returns the catalogs a list draws from that the user of v
// reaches: catalogs of titles, not of collections, channels or music. Each
// is read up to the maximum of the user's library of it, if it has one,
// else to the catalog limit, and narrowed to a genre the rules require
// when its genre filter offers it.
func (s *Service) smartSources(v view, list smartlists.List) []source {
	genres := list.Rules.Genres()
	var sources []source
	for _, c := range list.Catalogs {
		addon, ok := v.addon(c.AddonID)
		if !ok || addon.addon.HasMusic() {
			continue
		}
		catalog, ok := addon.addon.Manifest.Catalog(c.Type, c.ID)
		if !ok || !smartCatalog(catalog) {
			continue
		}
		src := source{addon: addon, catalog: catalog}
		for _, l := range v.libraries {
			if l.addon.addon.ID == addon.addon.ID && l.catalog.Type == catalog.Type && l.catalog.ID == catalog.ID && l.maxItems > 0 {
				src.max = l.maxItems
				break
			}
		}
		offered := addons.GenreChoices(catalog)
		for _, genre := range genres {
			if i := slices.IndexFunc(offered, func(o string) bool { return strings.EqualFold(o, genre) }); i >= 0 {
				src.genre = offered[i]
				break
			}
		}
		sources = append(sources, src)
	}
	return sources
}

// smartCatalog reports whether a list may draw from catalog: a catalog of
// titles that can be read without a search, not of collections, channels
// or home videos.
func smartCatalog(catalog stremio.Catalog) bool {
	return !LiveCatalog(catalog.Type) && catalog.Type != "collection" && catalog.Type != VideoType && catalog.Browsable()
}

// smartVersion is the version of a source's titles a list reads (see
// smartCandidates): its catalog's pages' (see catalogVersions), or for
// Polyfin's own sources, which keep no pages, the count of the changes to
// what they store, so that a list follows a scan or a refresh at once.
func (s *Service) smartVersion(src source) uint64 {
	switch {
	case src.addon.addon.IPTV():
		return s.storedChanges.Load()
	case src.addon.addon.Local() && s.local != nil:
		return s.local.Changes()
	}
	return s.catalogVersions.of(src)
}

// smartStored reads a catalog of Polyfin's own sources up to its maximum,
// as stored, in one query: an IPTV source's movies or series, or a local
// folder's titles. ok is false for an addon's catalog. A view that
// narrows its listings (see view.narrows) judges what is read afterwards
// (see smartRead).
func (s *Service) smartStored(ctx context.Context, v view, src source) (metas []stremio.Meta, ok bool, err error) {
	switch a := src.addon.addon; {
	case src.date != "" || src.search != "":
		return nil, false, nil
	case a.IPTV() && s.iptv != nil && !LiveCatalog(src.catalog.Type):
		metas, _, err = s.iptv.CatalogWindow(ctx, a.ID, src.catalog.Type, src.catalog.ID, src.genre, "", 0, v.limit(src))
	case a.Local() && s.local != nil:
		metas, err = s.local.CatalogWindow(ctx, a.ID, src.catalog.Type, src.catalog.ID, 0, v.limit(src), "")
	default:
		return nil, false, nil
	}
	return metas, true, err
}

// smartRead reads each source that read marks up to its maximum, a few at
// a time, and tells the version of its titles once read (see
// smartVersion): a page its read fetched counts in it, and one that
// changes later has the next listing read it again. The others' lists
// stay nil. A listing waits smartWait at most, then takes the pages kept
// of the catalogs that did not answer in time, and reads them on in the
// background: missing marks them. lookups marks, with its lookups (see
// readLookups), a catalog whose read stopped at titles whose rating or
// genres it looked up (see lookUpTraits). A read that refreshes (see
// ReadCollections) waits for every page. Polyfin's own sources are read
// in one query each (see smartStored), their version taken before the
// read, as smartVersion tells it; for a view that narrows its listings,
// their titles are then judged in one pass, as a catalog's pages are one
// by one (see visibleMetas). The pass goes through the whole catalog: the
// titles whose rating or genres are looked up, or wait for a lookup the
// request's share leaves no room for, are left out, as a read page by
// page leaves out those of the page it stops at, but the titles after
// them are judged too.
func (s *Service) smartRead(ctx context.Context, v view, sources []source, read []bool) (lists [][]stremio.Meta, versions []uint64, missing []bool,
	lookups []*readLookups) {
	lists = make([][]stremio.Meta, len(sources))
	versions = make([]uint64, len(sources))
	missing = make([]bool, len(sources))
	lookups = make([]*readLookups, len(sources))
	waiting, cancel := ctx, context.CancelFunc(func() {})
	if !keptOnly(ctx) && !refreshing(ctx) {
		waiting, cancel = context.WithTimeout(ctx, s.smartWait)
	}
	defer cancel()
	var group errgroup.Group
	group.SetLimit(catalogFetches)
	for i, src := range sources {
		if !read[i] {
			continue
		}
		group.Go(func() error {
			// The version is taken before the read: a change while it
			// reads has the next listing read again.
			version := s.smartVersion(src)
			metas, stored, err := s.smartStored(waiting, v, src)
			if stored {
				switch {
				case err != nil:
					if ctx.Err() == nil {
						s.logger.Debug("A stored catalog of a smart list could not be read", "catalog", src.catalog.ID, "error", err)
						missing[i] = true
					}
				case v.narrows():
					judged := v
					judged.lookingUp = new(readLookups)
					var held bool
					if metas, held = s.visibleMetas(waiting, judged, src, metas); held {
						lookups[i] = judged.lookingUp
					}
					// As for a catalog read page by page, a read that did
					// not end in time is read again by the next listing.
					missing[i] = waiting.Err() != nil && ctx.Err() == nil
				}
				lists[i], versions[i] = metas, version
				return nil
			}
			limit := v.limit(src)
			judged := v
			judged.held, judged.lookingUp = new(atomic.Bool), new(readLookups)
			metas, _, err = s.window(waiting, judged, src, 0, limit)
			if err != nil || waiting.Err() != nil {
				if ctx.Err() != nil {
					return nil
				}
				if err != nil && waiting.Err() == nil {
					s.logger.Debug("A catalog of a smart list could not be read", "catalog", src.catalog.ID, "error", err)
				}
				metas, _, _ = s.window(withKeptOnly(ctx), v, src, 0, limit)
				missing[i] = true
				s.smartReadLater(ctx, v, src)
			} else if judged.held.Load() {
				lookups[i] = judged.lookingUp
			}
			// Polyfin's own sources keep no pages: their version is that of
			// what they store, taken before the read.
			if !own(src.addon.addon) {
				version = s.catalogVersions.of(src)
			}
			lists[i], versions[i] = metas, version
			return nil
		})
	}
	_ = group.Wait()
	return lists, versions, missing, lookups
}

// smartReadLater reads a catalog of a list up to its maximum in the
// background, once at a time, so that the next listing finds its pages
// kept.
func (s *Service) smartReadLater(ctx context.Context, v view, src source) {
	if keptOnly(ctx) {
		return
	}
	s.background(ctx, fmt.Sprintf("smart read %v", src.key(0)), func() bool { return true }, func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, smartReadTime)
		defer cancel()
		_, _, err := s.window(ctx, v.withoutWait(), src, 0, v.limit(src))
		return err
	})
}

// smartFacts merges the titles of the sources' lists, one of each in turn
// without duplicates, as an addon's collection does, each at its best place
// in a catalog, and tells what their listing gives of them, with
// administrators' edits, their tags among them, rated as country rates
// them; a local folder's titles have a local file. Movies and series only
// are kept.
func (s *Service) smartFacts(sources []source, lists [][]stremio.Meta, country string) []smartTitle {
	// Merge positions first. Growing a slice of full titles copies every
	// item's metadata repeatedly. Reserving one slot per input instead
	// would count a film in several catalogs several times.
	type position struct{ source, rank int }
	var order []position
	seen := map[string]bool{}
	for rank := 0; ; rank++ {
		added := false
		for i, metas := range lists {
			if rank >= len(metas) {
				continue
			}
			added = true
			meta := &metas[rank]
			if meta.ID == "" || seen[meta.ID] {
				continue
			}
			seen[meta.ID] = true
			// Don't reserve full records for a catalog of other videos.
			src := &sources[i]
			kind, _ := catalogTitleKind(src.addon, src.catalog, cmp.Or(meta.Type, src.catalog.Type))
			if kind == KindMovie || kind == KindSeries {
				order = append(order, position{i, rank})
			}
		}
		if !added {
			break
		}
	}
	titles := make([]smartTitle, 0, len(order))
	items := make([]Item, 0, len(order))
	for _, p := range order {
		src := &sources[p.source]
		item, r, err := s.titleItem(src.addon, src.catalog, lists[p.source][p.rank], accounts.ID{}, country)
		if err != nil {
			continue
		}
		r.Parent = nil
		items = append(items, item)
		titles = append(titles, smartTitle{record: r, genre: src.genre,
			title: smartlists.Title{Rank: p.rank + 1, RatingCountry: country, LocalFile: src.addon.addon.Local()}})
	}
	items = s.overridden(items)
	for i := range titles {
		t := &titles[i]
		t.item = items[i]
		t.title.Series = t.item.Kind == KindSeries
		t.title.Genres, t.title.GenresKnown = t.item.Genres, len(t.item.Genres) > 0
		t.title.Year = t.item.ProductionYear
		t.title.Rating, t.title.Rated = t.item.CommunityRating, t.item.CommunityRating > 0
		t.title.Runtime = int(t.item.Runtime / time.Minute)
		t.title.ContentRating = t.item.OfficialRating
		t.title.People = creditedPeople(t.item.People)
		t.title.Released = releasedDay(t.item, t.record.Meta)
		t.title.Tags = t.item.Tags
		// Only a status the listing gives counts before the description:
		// a run it leaves open, "2019-", or closes, "2014-2024", waits for
		// the description, which may say otherwise.
		if t.record.Meta != nil && t.record.Meta.Status != "" {
			t.title.Status = seriesStatus(t.item, "")
		}
		t.narrow()
	}
	return titles
}

// creditedPeople lists the names of the actors and directors of people,
// whom person rules look for.
func creditedPeople(people []Person) []string {
	var names []string
	for _, p := range people {
		if p.Type == "Actor" || p.Type == "Director" {
			names = append(names, p.Name)
		}
	}
	return names
}

// releasedDay is the day a title was released, zero when only its year
// is known: its premiere date, an administrator's or its listing's, but
// the first of January its year alone stands for (see fromMeta).
func releasedDay(item Item, meta *stremio.Meta) time.Time {
	if item.PremiereDate == nil {
		return time.Time{}
	}
	date := *item.PremiereDate
	if meta != nil && exactDay(meta.Released) == nil && date.Month() == time.January && date.Day() == 1 &&
		date.Equal(date.Truncate(24*time.Hour)) {
		return time.Time{}
	}
	return date
}

// openRun matches a release that names its first year alone, "2019-",
// that of a series still running, with a hyphen or the en dash addons
// also write (U+2013).
var openRun = regexp.MustCompile(`^\s*\d{4}\s*[-\x{2013}]\s*$`)

// seriesStatus is a series' status as status rules judge it (see
// smartlists.FieldStatus): the one its metadata gives (see withFacts),
// ended when its release closes ("2001-2004"), else continuing when
// releaseInfo stays open ("2019-"); empty for a movie, or when none of
// these tells it.
func seriesStatus(item Item, releaseInfo stremio.Text) string {
	switch {
	case item.Kind != KindSeries:
		return ""
	case item.Status == "Ended":
		return smartlists.StatusEnded
	case item.Status == "Continuing", openRun.MatchString(string(releaseInfo)):
		return smartlists.StatusContinuing
	}
	return ""
}

// listedRelease is the releaseInfo a title's listing gives.
func (t *smartTitle) listedRelease() stremio.Text {
	if t.record.Meta == nil {
		return ""
	}
	return t.record.Meta.ReleaseInfo
}

// exactDay reads a release date given to the day, nil for none or a year
// alone.
func exactDay(text string) *time.Time {
	text = strings.TrimSpace(text)
	for _, layout := range []string{time.RFC3339Nano, time.DateOnly} {
		if parsed, err := time.Parse(layout, text); err == nil {
			return new(parsed.UTC())
		}
	}
	return nil
}

// sortsByEpisodes reports whether a sort orders series by their episodes.
func sortsByEpisodes(sort string) bool {
	return sort == smartlists.SortLatestEpisode || sort == smartlists.SortSeasonPremiere
}

// narrow adds to a title read from a catalog narrowed to a genre that
// genre, which the catalog lists.
func (t *smartTitle) narrow() {
	if t.genre != "" && !slices.ContainsFunc(t.title.Genres, func(g string) bool { return strings.EqualFold(g, t.genre) }) {
		t.title.Genres = append(slices.Clip(t.title.Genres), t.genre)
	}
}

// descriptionTest checks the rules and exclusions once for the whole
// listing. Only fields still missing from each title need a description.
func descriptionTest(list smartlists.List) func(*smartlists.Title) bool {
	always := list.Uses(smartlists.FieldLanguage) || list.Uses(smartlists.FieldCountry)
	series := sortsByEpisodes(list.Sort) || list.Uses(smartlists.FieldSeasons)
	genre, year := list.Uses(smartlists.FieldGenre), list.Uses(smartlists.FieldYear)
	rating, runtime := list.Uses(smartlists.FieldRating), list.Uses(smartlists.FieldRuntime)
	content, person := list.Uses(smartlists.FieldContentRating), list.Uses(smartlists.FieldPerson)
	released, home := list.Uses(smartlists.FieldReleased), list.Uses(smartlists.FieldHomeRelease)
	status := list.Uses(smartlists.FieldStatus)
	return func(t *smartlists.Title) bool {
		return always || t.Series && (series || status && t.Status == "") ||
			genre && !t.GenresKnown || year && t.Year == 0 || rating && !t.Rated ||
			runtime && t.Runtime == 0 || content && t.ContentRating == "" || person && len(t.People) == 0 ||
			(released || t.Series && home) && t.Released.IsZero()
	}
}

// smartDescribed completes the titles whose description the rules need,
// not described yet, with the descriptions kept since. A title no addon
// describes (see view.describable) is described by its listing alone.
func (s *Service) smartDescribed(ctx context.Context, v view, list smartlists.List, titles []smartTitle) error {
	var wanted []record
	var indexes []int
	needsDescription := descriptionTest(list)
	for i := range titles {
		t := &titles[i]
		if t.described || !needsDescription(&t.title) {
			continue
		}
		if !v.describable(t.record) {
			t.described, t.title.Described = true, true
			if t.title.Status == "" {
				t.title.Status = seriesStatus(t.item, t.listedRelease())
			}
			continue
		}
		wanted, indexes = append(wanted, v.describedAs(t.record)), append(indexes, i)
	}
	descriptions, err := s.keptDescriptions(ctx, v, list.Owner == nil, wanted, sortsByEpisodes(list.Sort), list.Uses(smartlists.FieldSeasons))
	if err != nil {
		return err
	}
	now := s.now()
	for n, i := range indexes {
		t := &titles[i]
		meta, ok := descriptions[metaKey{*wanted[n].Addon, wanted[n].Meta.Type, wanted[n].Meta.ID}]
		if !ok {
			continue
		}
		t.described, t.title.Described = true, true
		full := Item{ID: t.record.ID, Kind: t.record.Kind}
		s.fromMeta(&full, meta.Meta, v.country)
		if !t.title.GenresKnown {
			t.title.Genres, t.title.GenresKnown = full.Genres, len(full.Genres) > 0
			t.narrow()
		}
		if t.title.Year == 0 {
			t.title.Year = full.ProductionYear
		}
		if !t.title.Rated {
			t.title.Rating, t.title.Rated = full.CommunityRating, full.CommunityRating > 0
		}
		if t.title.Runtime == 0 {
			t.title.Runtime = int(full.Runtime / time.Minute)
		}
		if t.title.ContentRating == "" {
			t.title.ContentRating = full.OfficialRating
		}
		if len(t.title.People) == 0 {
			t.title.People = creditedPeople(full.People)
		}
		if t.title.Released.IsZero() {
			t.title.Released = releasedDay(full, &meta.Meta)
		}
		if t.title.Status == "" {
			// The description's status, else its run, else the listing's.
			t.title.Status = cmp.Or(seriesStatus(full, cmp.Or(meta.ReleaseInfo, t.listedRelease())), seriesStatus(t.item, t.listedRelease()))
		}
		t.title.Languages = localization.LanguageCodes(meta.Language)
		t.title.Countries = countryCodes(meta.Country)
		t.episodes = episodeDatesOf(meta.Videos, now)
		t.title.Seasons = meta.Seasons
	}
	return nil
}

// smartElsewhere completes the titles a list judges with what neither
// their listing nor their description gives, when its rules look at it:
// the votes of their IMDb rating and their critics' and Metacritic
// scores, from MDBList, and their studios and streaming services, from
// TMDB. Those not known yet are asked about in the background.
func (s *Service) smartElsewhere(ctx context.Context, list smartlists.List, titles []smartTitle) error {
	votes, studios := list.Uses(smartlists.FieldVotes), list.Uses(smartlists.FieldStudio)
	critics := list.Uses(smartlists.FieldCritics) || list.Uses(smartlists.FieldMetacritic)
	services := list.Uses(smartlists.FieldService)
	if !votes && !critics && !studios && !services {
		return nil
	}
	items := make([]Item, len(titles))
	for i := range titles {
		items[i] = titles[i].item
	}
	if votes || critics {
		scores := s.keptScores(items)
		// Without MDBList, or once it answered without a score, a title
		// has none; it is unknown while waiting for MDBList.
		answered := func(item Item) bool {
			r, ok := ratingsTitle(item)
			return !ok || !s.ratings.Enabled() || !s.ratings.Pending(r)
		}
		for i := range titles {
			t := &titles[i]
			var score ratings.Scores
			if scores != nil {
				score = scores[i]
			}
			if votes {
				t.title.Votes, t.title.VotesKnown = 0, score.IMDbVotes != nil || answered(t.item)
				if score.IMDbVotes != nil {
					t.title.Votes = *score.IMDbVotes
				}
			}
			if critics {
				t.title.CriticsKnown = score.Critics != nil || score.Metacritic != nil || answered(t.item)
				t.title.Critics, t.title.Metacritic = scoreOf(score.Critics), scoreOf(score.Metacritic)
			}
		}
	}
	if studios {
		names, known, err := s.keptStudios(ctx, items)
		if err != nil {
			return err
		}
		for i := range titles {
			titles[i].title.Studios, titles[i].title.StudiosKnown = names[i], known[i]
		}
	}
	if services {
		names, known, err := s.keptServices(ctx, items)
		if err != nil {
			return err
		}
		for i := range titles {
			titles[i].title.Services, titles[i].title.ServicesKnown = names[i], known[i]
		}
	}
	return nil
}

// scoreOf is a score MDBList gives, 0 for none.
func scoreOf(score *float64) float64 {
	if score == nil {
		return 0
	}
	return *score
}

// smartReleases completes the movies a list judges with the day they are
// out at home, from TMDB, when its rules look at it, and marks those the
// wait for their digital release holds back for the user of v (see
// releases.go). Those not known, or known for too long, are asked about in
// the background: a movie not known yet is held back, and unknown to the
// rules. Without TMDB key or identifier, a movie's home release cannot be
// known: it has none.
func (s *Service) smartReleases(ctx context.Context, v view, list smartlists.List, titles []smartTitle) error {
	rule := list.Uses(smartlists.FieldHomeRelease)
	if !rule && !v.waitRelease {
		return nil
	}
	enabled := s.tmdb.Enabled()
	keys := make([][]releaseKey, len(titles))
	var all []releaseKey
	for i := range titles {
		t := &titles[i]
		if t.item.Kind == KindMovie && t.record.Meta != nil && enabled {
			keys[i] = releaseKeys(s.providerIDs(t.record.ID, *t.record.Meta))
			all = append(all, keys[i]...)
		}
	}
	kept, err := s.keptReleases(ctx, all)
	if err != nil {
		return err
	}
	now := s.now()
	var due []releaseKey
	for i := range titles {
		t := &titles[i]
		if t.item.Kind != KindMovie {
			continue
		}
		known, ok := keptRelease(kept, keys[i])
		waits := len(keys[i]) > 0 && s.waits(v, t.record)
		if len(keys[i]) > 0 && (rule || waits) && (!ok || known.due(now)) {
			due = append(due, keys[i][0])
		}
		if rule && (len(keys[i]) == 0 || ok) {
			t.title.HomeRelease, t.title.HomeReleaseKnown = known.available, true
		}
		t.held = waits && (!ok || known.found && known.waiting(now))
	}
	s.releasesLater(ctx, due, smartLookups)
	return nil
}

// keptDescription is what keptDescriptions gives of a title's
// description: the facts smart lists look at, and Seasons, the seasons
// with an episode aired, specials aside, when asked for.
type keptDescription struct {
	stremio.Meta
	Seasons int `json:"seasonsAired,omitempty"`
}

// keptDescriptions returns what the descriptions kept in the database of
// titles give of them that smart lists look at, by the addon that listed
// them: that addon's description, else one of another of the view's
// addons, the server's only when shared. The dates of a series' episodes
// come only when videos is set, and its seasons aired, counted by the
// database rather than reading every episode, only when seasons is.
// Polyfin's own sources keep no description: their titles are found by
// the identifier other addons describe them by (see view.describedAs).
func (s *Service) keptDescriptions(ctx context.Context, v view, shared bool, titles []record, videos, seasons bool) (map[metaKey]keptDescription,
	error) {
	if len(titles) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(titles))
	for _, t := range titles {
		ids = append(ids, t.Meta.ID)
	}
	describers := make([]accounts.ID, 0, len(v.addons))
	for _, entry := range v.addons {
		// Smart lists judge the facts the addons without a language give,
		// else those given one that stand in for them (see standIn).
		if !own(entry.addon) && (!shared || entry.shared) {
			describers = append(describers, entry.addon.ID)
		}
	}
	rows, err := s.db.Query(ctx, `SELECT addon_id, meta_type, meta_id, config,
		jsonb_strip_nulls(jsonb_build_object('genres', meta->'genres', 'releaseInfo', meta->'releaseInfo', 'year', meta->'year',
			'released', meta->'released', 'imdbRating', meta->'imdbRating', 'language', meta->'language', 'country', meta->'country',
			'status', meta->'status',
			'runtime', meta->'runtime', 'director', meta->'director', 'cast', meta->'cast',
			'app_extras', jsonb_build_object('cast', meta->'app_extras'->'cast', 'certification', meta->'app_extras'->'certification',
				'certificationLocal', meta->'app_extras'->'certificationLocal', 'certifications', meta->'app_extras'->'certifications'),
			'videos', CASE WHEN $4 AND jsonb_typeof(meta->'videos') = 'array' THEN (SELECT jsonb_agg(jsonb_strip_nulls(
				jsonb_build_object('id', v->'id', 'season', v->'season', 'episode', v->'episode', 'released', v->'released')))
				FROM jsonb_array_elements(meta->'videos') v) END,
			'seasonsAired', CASE WHEN $5 AND jsonb_typeof(meta->'videos') = 'array' THEN (SELECT count(DISTINCT (v->>'season')::numeric)
				FROM jsonb_array_elements(meta->'videos') v WHERE v->>'season' ~ '^[0-9]+$' AND (v->>'season')::numeric > 0
					AND v->>'released' ~ '^\d{4}-\d{2}-\d{2}' AND v->>'released' <= $6) END))
		FROM metas WHERE addon_id = ANY($1) AND meta_id = ANY($2) AND fetched_at > $3`, describers, ids, s.now().Add(-metaKept), videos,
		seasons, s.now().UTC().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type kept struct {
		addon accounts.ID
		meta  keptDescription
	}
	found := map[[2]string][]kept{}
	for rows.Next() {
		var addon accounts.ID
		var metaType, metaID, config string
		var data []byte
		if err := rows.Scan(&addon, &metaType, &metaID, &config, &data); err != nil {
			return nil, err
		}
		entry, ok := v.addon(addon)
		if !ok || configOf(entry.addon) != config || !v.factual(entry, metaType, metaID, shared) {
			continue
		}
		var meta keptDescription
		if json.Unmarshal(data, &meta) != nil {
			continue
		}
		meta.Type, meta.ID = metaType, metaID
		found[[2]string{metaType, metaID}] = append(found[[2]string{metaType, metaID}], kept{addon, meta})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := make(map[metaKey]keptDescription, len(found))
	for _, t := range titles {
		candidates := found[[2]string{t.Meta.Type, t.Meta.ID}]
		if len(candidates) == 0 {
			continue
		}
		best := candidates[0]
		for _, c := range candidates {
			if c.addon == *t.Addon {
				best = c
			}
		}
		result[metaKey{*t.Addon, t.Meta.Type, t.Meta.ID}] = best.meta
	}
	return result, nil
}

// describedAs is the record of a title that the descriptions of addons
// are looked for by: its own, but for an IPTV source's title, the record
// of its IMDb identifier, of none for a title without one.
func (v view) describedAs(r record) record {
	if entry, ok := v.addon(*r.Addon); ok && entry.addon.IPTV() {
		r.Meta = &stremio.Meta{Type: r.Meta.Type, ID: r.Meta.ImdbID}
	}
	return r
}

// describable reports whether an addon may describe a title: an IPTV
// source's title without IMDb identifier, and a local folder's plain
// video, are described by their listing alone.
func (v view) describable(r record) bool {
	entry, ok := v.addon(*r.Addon)
	switch {
	case !ok:
		return true
	case entry.addon.IPTV():
		return r.Meta.ImdbID != ""
	case entry.addon.Local():
		return !strings.HasPrefix(r.Meta.ID, PlainIDPrefix)
	}
	return true
}

// countryAliases are the names descriptions give countries that are not
// their English short names (see localization.Countries), in lower case.
var countryAliases = map[string]string{
	"usa": "US", "united states of america": "US", "uk": "GB", "great britain": "GB", "england": "GB",
	"czech republic": "CZ", "hong kong": "HK", "macau": "MO", "macao": "MO", "south korea": "KR", "korea": "KR",
	"republic of korea": "KR", "korea, republic of": "KR", "russian federation": "RU", "turkey": "TR", "west germany": "DE",
	"iran, islamic republic of": "IR", "viet nam": "VN", "ivory coast": "CI", "the netherlands": "NL", "holland": "NL",
	"taiwan, province of china": "TW", "palestine": "PS",
}

// countryCodes reads the countries a description names, by their English
// names, their usual other names or their ISO 3166-1 codes, as their
// alpha-2 codes, each once; those it does not know are left out.
func countryCodes(names []string) []string {
	var codes []string
	for _, name := range names {
		name = strings.TrimSpace(name)
		code, ok := countryAliases[strings.ToLower(name)]
		if !ok {
			for _, c := range localization.Countries() {
				if strings.EqualFold(c.Name, name) || strings.EqualFold(c.Alpha2, name) || strings.EqualFold(c.Alpha3, name) {
					code, ok = c.Alpha2, true
					break
				}
			}
		}
		if ok && !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	return codes
}

// describeLater reads in the background the descriptions of titles, at
// most smartLookups of them, in their order, after those asked for before
// (see describeQueue), smartFetches at a time across lists: the next
// listings know them. The server's lists, shared, ask the server's
// addons. A title of Polyfin's own sources, by the identifier addons
// describe it by (see view.describedAs), is described by the other
// addons that describe it (see describeElsewhere).
func (s *Service) describeLater(ctx context.Context, v view, shared bool, records []record) {
	if keptOnly(ctx) {
		return
	}
	asked := 0
	until := time.Now().Add(ratingLookupTime)
	for _, r := range records {
		if asked >= smartLookups {
			return
		}
		entry, ok := v.addon(*r.Addon)
		if !ok || r.Meta.ID == "" {
			continue
		}
		asked++
		if s.describing.add(queuedDescription{key: fmt.Sprintf("smart describe %s %s", r.Meta.Type, r.Meta.ID), ctx: ctx, until: until,
			read: func(ctx context.Context) {
				if own(entry.addon) {
					s.describeElsewhere(ctx, v.withoutWait(), r, shared)
					return
				}
				s.describe(ctx, v.withoutWait(), r, shared)
			}}) {
			go s.describeQueued()
		}
	}
}

// describeQueue holds the descriptions describeLater reads, across lists,
// in the order they were asked for, each title once while it waits or is
// read, and counts the readers reading them, smartFetches at most (see
// describeQueued). A title takes its place when it is asked for, not when
// the goroutine reading it first runs: a series a later listing asked for
// would otherwise go before a top one whose goroutine had not run yet.
type describeQueue struct {
	mu      sync.Mutex
	waiting []queuedDescription
	queued  map[string]bool
	readers int
}

// queuedDescription is a description describeLater asked for, of the
// title key names, which read reads on ctx's values until until: one that
// waited until then is left for a later listing to ask for again.
type queuedDescription struct {
	key   string
	ctx   context.Context
	until time.Time
	read  func(ctx context.Context)
}

// add queues d, unless its title is read already, or waits: then d takes
// its place. It reports whether a reader is to start for it, fewer than
// smartFetches reading.
func (q *describeQueue) add(d queuedDescription) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.queued[d.key] {
		// One still waiting takes the newer ask, its bound, view and read,
		// at its place: the older may have waited past its bound.
		if i := slices.IndexFunc(q.waiting, func(w queuedDescription) bool { return w.key == d.key }); i >= 0 {
			q.waiting[i] = d
		}
		return false
	}
	if q.queued == nil {
		q.queued = map[string]bool{}
	}
	q.queued[d.key] = true
	q.waiting = append(q.waiting, d)
	if q.readers >= smartFetches {
		return false
	}
	q.readers++
	return true
}

// next takes the first description waiting, once the one a reader read,
// of the title done names, ended; false once none waits, when the reader
// stops.
func (q *describeQueue) next(done string) (queuedDescription, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.queued, done)
	if len(q.waiting) == 0 {
		q.readers--
		return queuedDescription{}, false
	}
	d := q.waiting[0]
	q.waiting[0] = queuedDescription{}
	q.waiting = q.waiting[1:]
	return d, true
}

// describeQueued reads the descriptions queued, the first first, one
// after the other until none waits, each in the background (see
// background): detached from its listing, paced as background work.
func (s *Service) describeQueued() {
	done := ""
	for {
		d, ok := s.describing.next(done)
		if !ok {
			return
		}
		done = d.key
		if !time.Now().Before(d.until) {
			continue
		}
		<-s.background(d.ctx, d.key, func() bool { return true }, func(ctx context.Context) error {
			ctx, cancel := context.WithDeadline(ctx, d.until)
			defer cancel()
			d.read(ctx)
			return nil
		})
	}
}

// describeElsewhere has the first of the view's addons, but Polyfin's own
// sources, that describes a title of those sources describe it, by the
// identifier of r, so that its description is kept (see keptMeta).
func (s *Service) describeElsewhere(ctx context.Context, v view, r record, shared bool) {
	elsewhere := r
	elsewhere.Addon = nil
	for _, candidate := range describers(v, elsewhere, shared) {
		if own(candidate.addon) {
			continue
		}
		if _, err := s.keptMeta(ctx, candidate, r.Meta.Type, r.Meta.ID); err == nil || ctx.Err() != nil {
			return
		}
	}
}

// smartStates tells what the user of v did with the titles a list reads,
// when its rules look at it, or when it sorts by the date they last played
// them: nothing for a request made with an API key. A series is played
// once the user played as many of its episodes as its description, when
// kept, tells are released, and started while they played or started
// some, not all; a movie is started while it has a resume point. A title
// is on the user's watchlist as watchlisted tells. A series was last
// played when the user last played one of its episodes through.
func (s *Service) smartStates(ctx context.Context, v view, list smartlists.List, titles []smartTitle) (map[accounts.ID]smartlists.State, error) {
	rules, played := list.Uses(smartlists.FieldState), list.Sort == smartlists.SortDatePlayed
	if !rules && !played || v.user == (accounts.ID{}) || len(titles) == 0 {
		return nil, nil
	}
	ids := make([]accounts.ID, 0, len(titles))
	var series []accounts.ID
	for i := range titles {
		t := &titles[i]
		ids = append(ids, t.item.ID)
		if t.item.Kind == KindSeries {
			series = append(series, t.item.ID)
		}
	}
	data, err := s.userData.Get(ctx, v.user, ids)
	if err != nil {
		return nil, err
	}
	var counts map[accounts.ID]userdata.Counts
	if rules {
		if counts, err = s.userData.EpisodeCounts(ctx, v.user, series); err != nil {
			return nil, err
		}
	}
	var lastPlayed map[accounts.ID]time.Time
	if played {
		if lastPlayed, err = s.userData.SeriesLastPlayed(ctx, v.user, series); err != nil {
			return nil, err
		}
	}
	var watchlisted map[accounts.ID]bool
	if list.UsesState(smartlists.StateWatchlist) {
		if watchlisted, err = s.watchlisted(ctx, v.user); err != nil {
			return nil, err
		}
	}
	states := make(map[accounts.ID]smartlists.State, len(data)+len(counts)+len(watchlisted))
	for i := range titles {
		t := &titles[i]
		d, c := data[t.item.ID], counts[t.item.ID]
		state := smartlists.State{Favorite: d.Favorite, Played: d.Played, Watchlist: watchlisted[t.item.ID]}
		switch t.item.Kind {
		case KindMovie:
			state.Started = !d.Played && d.Position > 0
			if d.LastPlayed != nil {
				state.LastPlayed = *d.LastPlayed
			}
		case KindSeries:
			if rules && !state.Played && c.Played > 0 {
				if meta, _, ok := s.describedMeta(ctx, v, t.record, false, inDatabase); ok {
					released := contents(meta, nil, s.now()).Released
					state.Played = released > 0 && c.Played >= released
				}
			}
			state.Started = !state.Played && (c.Played > 0 || c.Resumable > 0)
			state.LastPlayed = lastPlayed[t.item.ID]
		}
		if state != (smartlists.State{}) {
			states[t.item.ID] = state
		}
	}
	return states, nil
}

// watchlisted tells the titles on user's watchlist: its movies, the
// series of its episodes, and the titles waiting for their entries (see
// watchlist.Store.Pending).
func (s *Service) watchlisted(ctx context.Context, user accounts.ID) (map[accounts.ID]bool, error) {
	held, err := s.watchlist.Held(ctx, user)
	if err != nil {
		return nil, err
	}
	pending, err := s.watchlist.Pending(ctx, user)
	if err != nil {
		return nil, err
	}
	on := make(map[accounts.ID]bool, len(held)+len(pending))
	for _, h := range held {
		on[h.ID] = true
		if h.Series != (accounts.ID{}) {
			on[h.Series] = true
		}
	}
	for _, p := range pending {
		on[p.ID] = true
	}
	return on, nil
}

// smartLocalFiles marks the titles a list judges that a local folder or a
// network share of the view holds a file of, when its rules look at it,
// in one query: those a folder listed do; the others are looked for by
// the identifier addons describe them by (see view.describedAs).
func (s *Service) smartLocalFiles(ctx context.Context, v view, list smartlists.List, titles []smartTitle) error {
	if !list.Uses(smartlists.FieldLocalFile) || s.local == nil {
		return nil
	}
	var folders []accounts.ID
	for _, entry := range v.addons {
		if entry.addon.Local() && !entry.addon.HasMusic() {
			folders = append(folders, entry.addon.ID)
		}
	}
	keys := make([]string, len(titles))
	var ids []string
	for i := range titles {
		t := &titles[i]
		if t.title.LocalFile {
			continue
		}
		if keys[i] = v.describedAs(t.record).Meta.ID; keys[i] != "" {
			ids = append(ids, keys[i])
		}
	}
	if len(folders) == 0 || len(ids) == 0 {
		return nil
	}
	held, err := s.local.HeldTitles(ctx, folders, ids)
	if err != nil {
		return err
	}
	for i := range titles {
		if keys[i] != "" && held[keys[i]] {
			titles[i].title.LocalFile = true
		}
	}
	return nil
}

// smartAdded completes the titles a list judges with their date added,
// when its rules look at it, as they tell it to apps (see FirstSeen and
// Dates added of catalog titles in docs/jellyfin-api.md): the date their
// source gives, an IPTV source's or a local folder's, else the day
// Polyfin first saw them in a catalog of the libraries of v, read for
// all of them in one statement, else their release date once out. A
// title to come that none of these catalogs holds has none.
func (s *Service) smartAdded(ctx context.Context, v view, list smartlists.List, titles []smartTitle) error {
	if !list.Uses(smartlists.FieldAdded) {
		return nil
	}
	var undated []int
	for i := range titles {
		if titles[i].item.Added == nil {
			undated = append(undated, i)
		}
	}
	seen, err := s.firstSeenIn(ctx, v, len(undated), func(n int) accounts.ID { return titles[undated[n]].item.ID })
	if err != nil {
		return err
	}
	now := s.now()
	for i := range titles {
		t := &titles[i]
		first, ok := seen[t.item.ID]
		switch released := t.item.PremiereDate; {
		case t.item.Added != nil:
			t.title.Added = *t.item.Added
		case ok:
			t.title.Added = AddedOn(first, released, now)
		case released != nil && !released.After(now):
			t.title.Added = *released
		}
	}
	return nil
}

// sortSmart orders the titles a list keeps as it says: as its catalogs
// list them, merged; by premiere date, the latest first; by the latest
// regular episode aired, or season premiere aired, the latest first, a
// movie by its premiere date and a series whose episodes are not known
// last; by IMDb rating, the highest first, those without one last; by
// name; at random, in an order drawn again each day, the same for every
// page of a listing; or by the date the user last played them, the latest
// first, those never played last, as their catalogs list them.
func sortSmart(titles []*smartTitle, list smartlists.List, user accounts.ID, now time.Time) {
	if len(titles) < 2 {
		return
	}
	switch list.Sort {
	case smartlists.SortPremiere, smartlists.SortLatestEpisode, smartlists.SortSeasonPremiere:
		latest := func(t *smartTitle) time.Time {
			switch {
			case list.Sort == smartlists.SortPremiere || !t.title.Series:
				return releaseOf(t.item)
			case list.Sort == smartlists.SortLatestEpisode:
				return t.episodes.latest
			}
			return t.episodes.premiere
		}
		sortSmartBy(titles, latest, func(a, b time.Time) int { return b.Compare(a) })
	case smartlists.SortRating:
		slices.SortStableFunc(titles, func(a, b *smartTitle) int { return cmp.Compare(b.item.CommunityRating, a.item.CommunityRating) })
	case smartlists.SortName:
		sortSmartBy(titles, func(t *smartTitle) string {
			return strings.ToLower(cmp.Or(t.item.SortName, t.item.Name))
		}, strings.Compare)
	case smartlists.SortRandom:
		seed := fnv.New64a()
		_, _ = seed.Write([]byte(list.ID.String() + user.String() + now.Format(time.DateOnly)))
		random := rand.New(rand.NewPCG(seed.Sum64(), 0))
		random.Shuffle(len(titles), func(i, j int) { titles[i], titles[j] = titles[j], titles[i] })
	case smartlists.SortDatePlayed:
		slices.SortStableFunc(titles, func(a, b *smartTitle) int { return b.title.State.LastPlayed.Compare(a.title.State.LastPlayed) })
	}
}

// Compute each folded name or release date once. Ties keep catalog order.
func sortSmartBy[K any](titles []*smartTitle, key func(*smartTitle) K, compare func(K, K) int) {
	type keyed struct {
		title *smartTitle
		key   K
	}
	order := make([]keyed, len(titles))
	for i, t := range titles {
		order[i] = keyed{t, key(t)}
	}
	slices.SortStableFunc(order, func(a, b keyed) int { return compare(a.key, b.key) })
	for i := range order {
		titles[i] = order[i].title
	}
}

// smartView is the view a list is judged in for user: the user's, or for
// one of the server's lists previewed, the server's addons, with what the
// user did with the titles and those they hid.
func (s *Service) smartView(ctx context.Context, user accounts.User, shared bool) (view, error) {
	if !shared {
		return s.view(ctx, user)
	}
	v, err := s.buildView(ctx, accounts.User{})
	if err != nil {
		return view{}, err
	}
	v.user = user.ID
	v.hidden, err = s.hiddenTitles(ctx, user.ID)
	return v, err
}

// SmartPreview is a list as it stands for a user, before it is saved:
// its first titles, with the languages known of each, how many it lists
// within its maximum, how many may match once their description is read,
// and whether every catalog was read to its maximum in time.
type SmartPreview struct {
	Titles    []Item
	Languages [][]string
	Listed    int
	Unknown   int
	Complete  bool
}

// PreviewSmartList judges a list for user, as their apps would list it
// now: one of the server's lists among the server's addons, a user's own
// among theirs.
func (s *Service) PreviewSmartList(ctx context.Context, user accounts.User, list smartlists.List) (SmartPreview, error) {
	v, err := s.smartView(ctx, user, list.Owner == nil)
	if err != nil {
		return SmartPreview{}, err
	}
	result, err := s.smartMatches(ctx, v, list)
	if err != nil {
		return SmartPreview{}, err
	}
	preview := SmartPreview{Listed: len(result.titles), Unknown: result.unknown, Complete: result.complete}
	for _, t := range result.titles[:min(len(result.titles), SmartPreviewTitles)] {
		preview.Titles = append(preview.Titles, t.item)
		preview.Languages = append(preview.Languages, t.title.Languages)
	}
	return preview, nil
}

// What a catalog a list may draw from belongs to: an addon, a local folder
// or network share, or an IPTV source.
const (
	SmartSourceAddon  = "addon"
	SmartSourceFolder = "folder"
	SmartSourceIPTV   = "iptv"
)

// SmartCatalog is a catalog a list may draw from, of one of the addons or
// own sources of a scope's lists: the server's for the server's lists, the
// user's own and the server's they use for theirs. Source is what it
// belongs to (see SmartSourceAddon). Genres are those its genre filter
// offers.
type SmartCatalog struct {
	AddonID   accounts.ID
	AddonName string
	Shared    bool
	Source    string
	Catalog   stremio.Catalog
	Genres    []string
}

// SmartCatalogs lists the catalogs user's lists of a scope may draw from,
// by addon in order: catalogs of movies and series, not of music, whose
// titles lists judge by rules on movies and series.
func (s *Service) SmartCatalogs(ctx context.Context, user accounts.User, shared bool) ([]SmartCatalog, error) {
	v, err := s.smartView(ctx, user, shared)
	if err != nil {
		return nil, err
	}
	var result []SmartCatalog
	for _, entry := range v.addons {
		if entry.addon.HasMusic() {
			continue
		}
		source := SmartSourceAddon
		switch {
		case entry.addon.Local():
			source = SmartSourceFolder
		case entry.addon.IPTV():
			source = SmartSourceIPTV
		}
		for _, catalog := range entry.addon.Manifest.Catalogs {
			if smartCatalog(catalog) {
				result = append(result, SmartCatalog{AddonID: entry.addon.ID, AddonName: entry.addon.Name(), Shared: entry.shared,
					Source: source, Catalog: catalog, Genres: slices.Clone(addons.GenreChoices(catalog))})
			}
		}
	}
	return result, nil
}

// readSmartLists reads the server's lists whole, as ReadCollections reads
// the collections, so that they open at once; it returns how many it read
// and how many failed.
func (s *Service) readSmartLists(ctx context.Context, v view) (read, failed int, err error) {
	for _, l := range v.smart {
		if _, err := s.smartMatches(ctx, v, l.list); err != nil {
			if ctx.Err() != nil {
				return read, failed, ctx.Err()
			}
			s.logger.Debug("A smart list could not be read", "list", l.item.Name, "error", err)
			failed++
			continue
		}
		read++
	}
	return read, failed, nil
}
