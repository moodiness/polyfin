package library

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/smartlists"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/userdata"
)

// The earliest rank wins. At equal ranks keep the first catalog's
// preview, even when the catalogs differ in length.
func TestSmartFactsKeepTheBestRankAndSource(t *testing.T) {
	t.Parallel()
	s := &Service{settings: func() accounts.Settings { return accounts.Settings{} }}
	s.overrides.Store(&overrideSet{})
	sources := []source{
		{catalog: stremio.Catalog{Type: "movie", ID: "first"}},
		{catalog: stremio.Catalog{Type: "movie", ID: "second"}},
	}
	lists := [][]stremio.Meta{
		{{ID: "a", Name: "A"}, {ID: "b", Name: "B"}, {ID: "c", Name: "Later C"}},
		{{ID: "c", Name: "C"}, {ID: "b", Name: "Other B"}, {ID: "d", Type: "other"}, {ID: "e", Name: "E", Type: "series"}},
	}
	got := s.smartFacts(sources, lists, "US")
	var rows []string
	for _, title := range got {
		rows = append(rows, fmt.Sprintf("%s %s %d", title.item.Name, title.record.CatalogID, title.title.Rank))
	}
	if !slices.Equal(rows, []string{"A first 1", "C second 1", "B first 2", "E second 4"}) {
		t.Fatal(rows)
	}
}

// Two saved catalogs, with half the titles in common. Include merging
// and preparing their facts, but no network or database access.
func BenchmarkSmartFacts(b *testing.B) {
	s := &Service{settings: func() accounts.Settings { return accounts.Settings{} }}
	s.overrides.Store(&overrideSet{})
	for _, n := range []int{20, 2000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			sources := make([]source, 2)
			lists := make([][]stremio.Meta, len(sources))
			for i := range sources {
				sources[i].catalog = stremio.Catalog{Type: "movie", ID: fmt.Sprint(i)}
				lists[i] = make([]stremio.Meta, n)
				for j := range lists[i] {
					id := i*n/2 + j
					lists[i][j] = stremio.Meta{ID: fmt.Sprintf("tt%07d", id), Type: "movie", Name: fmt.Sprint(id), Year: "2019", Genres: []string{"Drama"}}
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				got := s.smartFacts(sources, lists, "US")
				if len(got) != n+n/2 || got[1].record.CatalogID != "1" || got[len(got)-1].title.Rank != n {
					b.Fatal("unexpected smart list merge")
				}
			}
		})
	}
}

// Each listing selects a fresh ordering from the same catalog titles.
func BenchmarkSmartOrder(b *testing.B) {
	catalog := make([]smartTitle, 2000)
	for i := range catalog {
		n := (i * 173) % len(catalog)
		catalog[i].item = Item{Name: fmt.Sprintf("Épisode %04d", n), ProductionYear: 1980 + n%40}
	}
	for _, order := range []string{smartlists.SortName, smartlists.SortPremiere} {
		list := smartlists.List{Sort: order}
		b.Run(order, func(b *testing.B) {
			for b.Loop() {
				titles := make([]*smartTitle, len(catalog))
				for i := range catalog {
					titles[i] = &catalog[i]
				}
				sortSmart(titles, list, accounts.ID{}, time.Time{})
				if order == smartlists.SortName && titles[0].item.Name != "Épisode 0000" || order == smartlists.SortPremiere && titles[0].item.ProductionYear != 2019 {
					b.Fatal(titles[0].item.Name)
				}
			}
		})
	}
}

func BenchmarkSmartDescriptions(b *testing.B) {
	list := smartlists.List{
		Rules: group(smartlists.MatchAll,
			group(smartlists.MatchAny, smartlists.Rule{Field: smartlists.FieldGenre, Value: "Comedy"}, smartlists.Rule{Field: smartlists.FieldGenre, Value: "Action"}),
			smartlists.Rule{Field: smartlists.FieldRating, Min: new(6.5)}, smartlists.Rule{Field: smartlists.FieldYear, Min: new(1980.0)}),
		Exclude: group(smartlists.MatchAny, smartlists.Rule{Field: smartlists.FieldRuntime, Max: new(15.0)}),
	}
	titles := make([]smartlists.Title, 2000)
	for i := range titles {
		titles[i] = smartlists.Title{Series: i%2 == 0, Year: 2005, GenresKnown: true, Rated: true, Runtime: 50}
		if i%10 == 0 {
			titles[i].Runtime = 0
		}
	}
	for b.Loop() {
		needsDescription := descriptionTest(list)
		count := 0
		for i := range titles {
			if needsDescription(&titles[i]) {
				count++
			}
		}
		if count != 200 {
			b.Fatal(count)
		}
	}
}

// cinemaAddon serves Popular, a movie catalog that offers a genre filter,
// and Shows, a series catalog that offers none, in pages of 2. Their
// listings give genres, years and IMDb ratings; the language comes only
// with a title's description.
func cinemaAddon() *fakeAddon {
	type title struct {
		id, kind, name, year, rating, language string
		genres                                 []string
	}
	all := []title{
		{"tt01", "movie", "Le Dîner", "1998", "7.7", "fr", []string{"Comedy"}},
		{"tt02", "movie", "La Haine", "1995", "8.1", "French", []string{"Drama"}},
		{"tt03", "movie", "Amélie", "2001", "8.3", "fr", []string{"Comedy", "Romance"}},
		{"tt04", "movie", "Heat", "1995", "8.3", "en", []string{"Action", "Drama"}},
		{"tt05", "movie", "Les Visiteurs", "1993", "7.0", "fr", []string{"Comedy"}},
		{"tt06", "series", "Kaamelott", "2005", "8.6", "fr", []string{"Comedy"}},
		{"tt07", "series", "Friends", "1994", "8.9", "en", []string{"Comedy"}},
	}
	addon := &fakeAddon{
		manifest: stremio.Manifest{ID: "cinema", Name: "Cinema", Version: "1", Types: []string{"movie", "series"},
			IDPrefixes: []string{"tt"}, Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}},
			Catalogs: []stremio.Catalog{
				{Type: "movie", ID: "popular", Name: "Popular", Extra: []stremio.Extra{{Name: "skip"},
					{Name: "genre", Options: []string{"Action", "Comedy", "Drama", "Romance"}}}},
				{Type: "series", ID: "shows", Name: "Shows", Extra: []stremio.Extra{{Name: "skip"}}},
			}},
		catalogs: map[string][]stremio.Meta{},
		metas:    map[string]stremio.Meta{},
		pageSize: 2,
	}
	for _, t := range all {
		row := stremio.Meta{ID: t.id, Type: t.kind, Name: t.name, ReleaseInfo: stremio.Text(t.year), ImdbRating: stremio.Text(t.rating),
			Genres: t.genres}
		catalog := "movie/popular"
		if t.kind == "series" {
			catalog = "series/shows"
		}
		addon.catalogs[catalog] = append(addon.catalogs[catalog], row)
		full := row
		full.Language = t.language
		addon.metas[t.kind+"/"+t.id] = full
	}
	return addon
}

// smartEnv installs cinemaAddon for the server and returns it with the
// identifier of the addon.
func smartEnv(t *testing.T) (env, *fakeAddon, accounts.ID) {
	t.Helper()
	e := newEnv(t)
	// Every catalog is read whole before a listing answers and keeps its
	// titles, however slow the test machine.
	e.service.smartWait = time.Minute
	addon := cinemaAddon()
	e.install(addons.Shared(), addon)
	list, err := e.addons.Addons(t.Context(), addons.Shared())
	if err != nil || len(list) != 1 {
		t.Fatalf("addons: %v %v", list, err)
	}
	return e, addon, list[0].ID
}

// group makes a group of rules.
func group(match string, rules ...smartlists.Rule) smartlists.Rule {
	return smartlists.Rule{Field: smartlists.FieldGroup, Match: match, Rules: rules}
}

// makeList saves a list of the server's, or of owner's own, drawing from
// the catalogs of addon given as "type/id".
func (e env) makeList(owner *accounts.ID, name string, addon accounts.ID, catalogs []string, rules smartlists.Rule, sort string, most int) smartlists.List {
	e.t.Helper()
	list := smartlists.List{Owner: owner, Name: name, ShownAs: smartlists.ShownAsLibrary, Rules: rules, Sort: sort, MaxItems: most}
	for _, c := range catalogs {
		kind, id, _ := strings.Cut(c, "/")
		list.Catalogs = append(list.Catalogs, smartlists.Catalog{AddonID: addon, Type: kind, ID: id})
	}
	saved, err := e.service.smart.Create(e.t.Context(), list)
	if err != nil {
		e.t.Fatal(err)
	}
	return saved
}

// listing lists a smart list for user.
func (e env) listing(user accounts.User, list smartlists.List) Page {
	e.t.Helper()
	page, err := e.service.Children(e.t.Context(), user, SmartListItemID(list.ID), 0, 100, "")
	if err != nil {
		e.t.Fatal(err)
	}
	return page
}

// settled lists a smart list for user until no title waits for its
// description, as the descriptions read in the background come.
func (e env) settled(user accounts.User, list smartlists.List) []string {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		preview, err := e.service.PreviewSmartList(e.t.Context(), user, list)
		if err != nil {
			e.t.Fatal(err)
		}
		if preview.Unknown == 0 {
			return names(e.listing(user, list).Items)
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("%d titles still wait for their description", preview.Unknown)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestASmartListOfFrenchMoviesOfThe1990sNotPlayedLosesAMovieOncePlayed(t *testing.T) {
	t.Parallel()
	e, _, addon := smartEnv(t)
	from, to := 1990.0, 1999.0
	list := e.makeList(nil, "French nineties", addon, []string{"movie/popular", "series/shows"}, group(smartlists.MatchAll,
		smartlists.Rule{Field: smartlists.FieldType, Value: "movie"},
		smartlists.Rule{Field: smartlists.FieldLanguage, Value: "fr"},
		smartlists.Rule{Field: smartlists.FieldYear, Min: &from, Max: &to},
		smartlists.Rule{Field: smartlists.FieldState, Value: smartlists.StateUnplayed},
	), smartlists.SortName, 0)

	if got := e.settled(e.member, list); !slices.Equal(got, []string{"La Haine", "Le Dîner", "Les Visiteurs"}) {
		t.Fatalf("listing: %v", got)
	}
	page := e.listing(e.member, list)
	if _, err := e.service.userData.Change(t.Context(), e.member.ID, []userdata.Item{{ID: page.Items[0].ID}},
		func(d *userdata.Data) { d.Played = true }); err != nil {
		t.Fatal(err)
	}
	if got := names(e.listing(e.member, list).Items); !slices.Equal(got, []string{"Le Dîner", "Les Visiteurs"}) {
		t.Errorf("once La Haine is played: %v", got)
	}
	// Another user did not play it.
	if got := names(e.listing(e.admin, list).Items); len(got) != 3 {
		t.Errorf("another user's listing: %v", got)
	}
}

func TestASmartListLeavesOutATitleUntilItsLanguageIsKnown(t *testing.T) {
	t.Parallel()
	e, addon, id := smartEnv(t)
	gate := make(chan struct{})
	addon.mu.Lock()
	addon.metaGate = gate
	addon.mu.Unlock()
	list := e.makeList(nil, "French", id, []string{"movie/popular"},
		group(smartlists.MatchAll, smartlists.Rule{Field: smartlists.FieldLanguage, Value: "fre"}), smartlists.SortCatalog, 0)

	// No description is known yet: nothing matches, every movie waits.
	preview, err := e.service.PreviewSmartList(t.Context(), e.member, list)
	if err != nil || len(preview.Titles) != 0 || preview.Unknown != 5 {
		t.Fatalf("before the descriptions: %v titles, %d unknown, %v", names(preview.Titles), preview.Unknown, err)
	}
	if page := e.listing(e.member, list); len(page.Items) != 0 || page.Total != 0 {
		t.Fatalf("listing before the descriptions: %v of %d", names(page.Items), page.Total)
	}
	// Descriptions read in the background let the list grow.
	close(gate)
	if got := e.settled(e.member, list); !slices.Equal(got, []string{"Le Dîner", "La Haine", "Amélie", "Les Visiteurs"}) {
		t.Errorf("once described: %v", got)
	}
}

func TestASmartListMatchesAnyRuleOfAGroup(t *testing.T) {
	t.Parallel()
	e, _, addon := smartEnv(t)
	list := e.makeList(nil, "Action or romance", addon, []string{"movie/popular", "series/shows"}, group(smartlists.MatchAll,
		group(smartlists.MatchAny,
			smartlists.Rule{Field: smartlists.FieldGenre, Value: "action"},
			smartlists.Rule{Field: smartlists.FieldGenre, Value: "Romance"}),
		smartlists.Rule{Field: smartlists.FieldYear, Not: true, Max: new(1994.0)},
	), smartlists.SortName, 0)
	if got := names(e.listing(e.member, list).Items); !slices.Equal(got, []string{"Amélie", "Heat"}) {
		t.Errorf("listing: %v", got)
	}
}

// A list sorts its titles and keeps its maximum; a genre the rules
// require is asked of a catalog that offers it, while a catalog that does
// not is read whole.
func TestASmartListSortsKeepsItsMaximumAndAsksForItsGenre(t *testing.T) {
	t.Parallel()
	e, addon, id := smartEnv(t)
	list := e.makeList(nil, "Best comedies", id, []string{"movie/popular", "series/shows"},
		group(smartlists.MatchAll, smartlists.Rule{Field: smartlists.FieldGenre, Value: "comedy"}), smartlists.SortRating, 3)
	page := e.listing(e.member, list)
	if got := names(page.Items); !slices.Equal(got, []string{"Friends", "Kaamelott", "Amélie"}) || page.Total != 3 {
		t.Errorf("listing: %v of %d", got, page.Total)
	}
	for _, request := range addon.catalogRequests() {
		if strings.HasPrefix(request, "catalog/movie/popular") && !strings.Contains(request, "genre=Comedy") ||
			strings.HasPrefix(request, "catalog/series/shows") && strings.Contains(request, "genre") {
			t.Errorf("catalog request: %s", request)
		}
	}
	// A library without type, as it holds movies and series.
	item, err := e.service.Item(t.Context(), e.member, SmartListItemID(list.ID))
	if err != nil || item.Kind != KindLibrary || item.CollectionType != "" || item.Name != "Best comedies" {
		t.Errorf("item: %+v %v", item, err)
	}

	// By premiere date, the latest first; among the first two of each
	// catalog.
	ranked := e.makeList(nil, "Latest first", id, []string{"movie/popular", "series/shows"},
		group(smartlists.MatchAll, smartlists.Rule{Field: smartlists.FieldRank, Max: new(2.0)}), smartlists.SortPremiere, 0)
	if got := names(e.listing(e.member, ranked).Items); !slices.Equal(got, []string{"Kaamelott", "Le Dîner", "La Haine", "Friends"}) {
		t.Errorf("by premiere date: %v", got)
	}
}

func TestAUsersOwnSmartListIsTheirsAlone(t *testing.T) {
	t.Parallel()
	e, _, addon := smartEnv(t)
	own := e.makeList(&e.member.ID, "Mine", addon, []string{"movie/popular"}, group(smartlists.MatchAll), smartlists.SortCatalog, 0)
	shared := e.makeList(nil, "Everyone's", addon, []string{"series/shows"}, group(smartlists.MatchAll), smartlists.SortCatalog, 0)
	seen := func(user accounts.User) []string {
		t.Helper()
		libraries, err := e.service.Libraries(t.Context(), user)
		if err != nil {
			t.Fatal(err)
		}
		return names(libraries)
	}
	if got := seen(e.member); !slices.Contains(got, "Mine") || !slices.Contains(got, "Everyone's") {
		t.Errorf("the member's libraries: %v", got)
	}
	if got := seen(e.admin); slices.Contains(got, "Mine") || !slices.Contains(got, "Everyone's") {
		t.Errorf("another user's libraries: %v", got)
	}
	if _, err := e.service.Children(t.Context(), e.admin, SmartListItemID(own.ID), 0, 10, ""); err == nil {
		t.Error("another user lists the member's own list")
	}
	// A series library, as it holds series only.
	if item, err := e.service.Item(t.Context(), e.admin, SmartListItemID(shared.ID)); err != nil || item.CollectionType != "tvshows" {
		t.Errorf("the server's list: %+v %v", item, err)
	}
}

// A title the user hides leaves their smart lists at once, totals
// included, and comes back as soon as it is shown again, while the titles
// read for the list still serve its next listings; other users keep it.
func TestASmartListLeavesOutATitleHiddenAtOnce(t *testing.T) {
	t.Parallel()
	e, _, addon := smartEnv(t)
	list := e.makeList(nil, "Everything", addon, []string{"movie/popular"}, group(smartlists.MatchAll), smartlists.SortName, 0)
	page := e.listing(e.member, list)
	if got := names(page.Items); !slices.Equal(got, []string{"Amélie", "Heat", "La Haine", "Le Dîner", "Les Visiteurs"}) {
		t.Fatalf("listing: %v", got)
	}
	heat := page.Items[1].ID
	if err := e.service.userData.Hide(t.Context(), e.member.ID, heat, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := e.listing(e.member, list); slices.Contains(names(got.Items), "Heat") || got.Total != 4 {
		t.Errorf("once Heat is hidden: %v of %d", names(got.Items), got.Total)
	}
	if got := e.listing(e.admin, list); !slices.Contains(names(got.Items), "Heat") || got.Total != 5 {
		t.Errorf("another user's listing: %v of %d", names(got.Items), got.Total)
	}
	if _, err := e.service.userData.Show(t.Context(), e.member.ID, heat); err != nil {
		t.Fatal(err)
	}
	if got := e.listing(e.member, list); !slices.Contains(names(got.Items), "Heat") || got.Total != 5 {
		t.Errorf("once Heat is shown again: %v of %d", names(got.Items), got.Total)
	}
	if kept := e.service.smartCache.Len(); kept != 1 {
		t.Errorf("%d entries kept for one list read the same way by every user", kept)
	}
}

// Users who read a list's catalogs the same way share the titles read for
// it, whichever of them read them first: a title one of them hid is still
// listed for the others, and a title the others hid still for them.
func TestUsersSharingASmartListKeepTheirOwnHiddenTitles(t *testing.T) {
	t.Parallel()
	e, _, addon := smartEnv(t)
	list := e.makeList(nil, "Everything", addon, []string{"movie/popular"}, group(smartlists.MatchAll), smartlists.SortName, 0)
	ids := map[string]accounts.ID{}
	for _, item := range e.listing(e.admin, list).Items {
		ids[item.Name] = item.ID
	}
	// The entry read for the admin is dropped: the member, who hid Heat,
	// reads the list first.
	e.service.smartCache = e.service.newSmartCache(smartBytes)
	if err := e.service.userData.Hide(t.Context(), e.member.ID, ids["Heat"], time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.service.userData.Hide(t.Context(), e.admin.ID, ids["Amélie"], time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := e.listing(e.member, list); !slices.Equal(names(got.Items), []string{"Amélie", "La Haine", "Le Dîner", "Les Visiteurs"}) || got.Total != 4 {
		t.Errorf("the member's listing: %v of %d", names(got.Items), got.Total)
	}
	if got := e.listing(e.admin, list); !slices.Equal(names(got.Items), []string{"Heat", "La Haine", "Le Dîner", "Les Visiteurs"}) || got.Total != 4 {
		t.Errorf("the admin's listing, from the entry the member's listing kept: %v of %d", names(got.Items), got.Total)
	}
	if kept := e.service.smartCache.Len(); kept != 1 {
		t.Errorf("%d entries kept for one list read the same way by both", kept)
	}
}

// The descriptions read in the background start in the order they were
// asked for, smartFetches at a time across listings, a title asked for
// again while it is read not read twice: a series a later listing asks
// for never goes before a top one, whenever the goroutines reading them
// first run. One asked for again while it waits keeps its place with the
// newer ask, read even when the older waited past its bound.
func TestDescriptionsReadLaterStartInTheOrderAsked(t *testing.T) {
	t.Parallel()
	s := &Service{logger: slog.New(slog.DiscardHandler), lifetime: context.Background()}
	started := make(chan string, 16)
	ends := map[string]chan struct{}{}
	ask := func(until time.Time, keys ...string) {
		for _, key := range keys {
			if ends[key] == nil {
				ends[key] = make(chan struct{})
			}
			end := ends[key]
			if s.describing.add(queuedDescription{key: key, ctx: t.Context(), until: until, read: func(context.Context) {
				started <- key
				<-end
			}}) {
				go s.describeQueued()
			}
		}
	}
	later := time.Now().Add(time.Hour)
	ask(later, "1", "2", "3", "4", "5", "6")
	// 9 waits past its bound when a later listing asks for it again.
	ask(time.Now().Add(-time.Second), "9")
	ask(later, "7", "3", "8", "9")
	var first []string
	for range smartFetches {
		first = append(first, <-started)
	}
	slices.Sort(first)
	if !slices.Equal(first, []string{"1", "2", "3", "4"}) {
		t.Fatalf("read first: %v", first)
	}
	// Each read that ends lets the next one waiting start.
	ended := append(first, "5")
	for i, next := range []string{"5", "6", "9", "7", "8"} {
		close(ends[ended[i]])
		if key := <-started; key != next {
			t.Fatalf("after %s ended, %s started, not %s", ended[i], key, next)
		}
	}
	for _, key := range []string{"6", "9", "7", "8"} {
		close(ends[key])
	}
}

func TestSmartListsGroupCopiesAfterFilteringBeforeTheLimit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.service.smartWait = time.Minute
	a := cinemaAddon()
	a.catalogs["movie/popular"] = []stremio.Meta{
		{ID: "tt123", Name: "Ridge", Type: "movie", Year: "2003"},
		{ID: "tmdb:123", ImdbID: "tt123", Name: "Ridge", Type: "movie", Year: "2003"},
		{ID: "tt124", Name: "Peak", Type: "movie", Year: "2003"},
	}
	a.catalogs["series/shows"] = []stremio.Meta{{ID: "tmdb:123", Name: "Ridge Series", Type: "series", Year: "2003"}}
	e.install(addons.Shared(), a)
	e.install(addons.Shared(), streamsOnly("links", "tmdb:", "Second", "movie/tmdb:123"))
	id := e.addonID("cinema")
	list := e.makeList(nil, "Movies", id, []string{"movie/popular"}, group(smartlists.MatchAll), smartlists.SortCatalog, 2)
	kept := e.listing(e.member, list)
	if !slices.Equal(names(kept.Items), []string{"Ridge", "Peak"}) || kept.Items[0].StremioID != "tt123" {
		t.Fatalf("movies %v", names(kept.Items))
	}
	if versions, err := e.service.Versions(t.Context(), e.member, kept.Items[0].ID); err != nil || !slices.Equal(versionNames(versions), []string{"Second"}) {
		t.Fatalf("versions %v, %v", versionNames(versions), err)
	}
	if err := e.service.userData.Hide(t.Context(), e.member.ID, kept.Items[0].ID, e.service.now()); err != nil {
		t.Fatal(err)
	}
	both := e.makeList(nil, "Both", id, []string{"movie/popular", "series/shows"}, group(smartlists.MatchAll), smartlists.SortName, 0)
	page := e.listing(e.member, both)
	if !slices.Equal(names(page.Items), []string{"Peak", "Ridge", "Ridge Series"}) || page.Items[1].StremioID != "tmdb:123" {
		t.Fatalf("visible titles %v", names(page.Items))
	}
}
