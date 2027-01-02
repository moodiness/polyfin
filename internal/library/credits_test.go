package library

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// Refreshes that leave a title's entire cast unchanged take no row
// locks. A changed cast still replaces the credits in full.
func TestRefreshingCreditsLeavesUnchangedPeopleUnlocked(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	title, other := itemID(titleKey(KindMovie, "tt1")), itemID(titleKey(KindMovie, "tt2"))
	ana, ben, cleo := PersonID("Ana Actor"), PersonID("Ben Actor"), PersonID("Cleo Actor")
	save := func(id accounts.ID, credits []Person, confined bool) {
		t.Helper()
		if err := e.service.saveCredits(t.Context(), id, credits, confined); err != nil {
			t.Fatal(err)
		}
	}
	credits := []Person{
		{Name: "Ana Actor", Type: "Actor", Image: "https://images.example/ana.jpg"},
		{Name: "Ana Actor", Type: "Director"},
		{Name: "Ben Actor", Type: "Actor"},
		{Name: "Cleo Actor", Type: "Actor"},
	}
	save(other, credits[:1], false)
	save(title, credits, false)
	ids := []accounts.ID{ana, ben, cleo}
	before := e.itemVersions(ids)
	save(title, credits, false)
	if after := e.itemVersions(ids); !maps.Equal(before, after) {
		t.Errorf("unchanged cast written or locked: %v, then %v", before, after)
	}
	// All the names left still match. Only Cleo's absence changes.
	save(title, credits[:3], false)
	if r, err := e.service.load(t.Context(), cleo); err != nil || len(r.Credits[title.String()]) != 0 {
		t.Errorf("dropped credit: %v, %v", r.Credits, err)
	}
	credits[2].Type = "Writer"
	save(title, credits[:3], false)
	for id, want := range map[accounts.ID][]string{ana: {"Actor", "Director"}, ben: {"Writer"}, cleo: nil} {
		r, err := e.service.load(t.Context(), id)
		if err != nil || !slices.Equal(r.Credits[title.String()], want) {
			t.Errorf("%s's credits: %v, want %v: %v", id, r.Credits, want, err)
		}
		if id == ana && !slices.Equal(r.Credits[other.String()], []string{"Actor"}) {
			t.Errorf("other title lost: %v", r.Credits)
		}
	}

	// A new photo and a change to how the server may fetch it are
	// independent of the roles. Both must still reach the stored record.
	credits[0].Image = "https://images.example/new.jpg"
	for _, confined := range []bool{false, true} {
		save(title, credits[:3], confined)
		r, err := e.service.load(t.Context(), ana)
		if err != nil || r.Person == nil || r.Person.Image != credits[0].Image || r.Confined != confined {
			t.Errorf("changed photo: %+v, confined %v: %v", r.Person, r.Confined, err)
		}
	}
}

// Ana sorts before Ben in lock order. While the refresh waits for Ana,
// another writer removes Ben's credit. The refresh must restore both,
// even though its first read found Ben's credit unchanged.
func TestRefreshingCreditsRestoresACreditRemovedWhileWaiting(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	title, other := itemID(titleKey(KindMovie, "tt1")), itemID(titleKey(KindMovie, "tt2"))
	cast := []Person{{Name: "Ana Actor", Type: "Actor"}, {Name: "Ben Actor", Type: "Actor"}}
	if err := e.service.saveCredits(ctx, title, cast[1:], false); err != nil {
		t.Fatal(err)
	}
	if err := e.service.saveCredits(ctx, other, cast[:1], false); err != nil {
		t.Fatal(err)
	}
	holder, err := e.service.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.WithoutCancel(ctx)) }()
	var pid int
	if err := holder.QueryRow(ctx, "SELECT pg_backend_pid() FROM items WHERE id = $1 FOR UPDATE", PersonID(cast[0].Name)).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	go func() { saved <- e.service.saveCredits(ctx, title, cast, false) }()
	eventually(t, "the refresh to wait for Ana", func() bool {
		var waiting bool
		return e.service.db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))", pid).Scan(&waiting) == nil && waiting
	})
	clearing, cancel := context.WithTimeout(ctx, holdLimit)
	defer cancel()
	if err := e.service.saveCredits(clearing, title, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	for _, p := range cast {
		r, err := e.service.load(ctx, PersonID(p.Name))
		if err != nil || !slices.Equal(r.Credits[title.String()], []string{"Actor"}) {
			t.Errorf("%s's credits after the refresh: %v, %v", p.Name, r.Credits, err)
		}
	}
}

// A title described again credits the people its new description lists:
// someone it no longer lists loses it on their page, as in Jellyfin, where
// a refreshed item's people replace the ones it had.
func TestTitlesDescribedAgainReplaceTheirCredits(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	addon := describedAddon()
	movie := addon.metas["movie/tt1"]
	movie.Cast = stremio.Names{"Ana Actor", "Ben Actor"}
	addon.metas["movie/tt1"] = movie
	e.install(addons.Shared(), addon)
	var heist Item
	for _, item := range e.children(e.admin, "Top (Movies)", 0, 10).Items {
		if item.Name == "The Heist" {
			heist = item
		}
	}
	if _, err := e.service.Item(t.Context(), e.admin, heist.ID); err != nil {
		t.Fatal(err)
	}
	titles := func(name string) []string {
		t.Helper()
		page, err := e.service.PersonTitles(t.Context(), e.admin, PersonID(name), []Kind{KindMovie}, 10)
		// Someone credited in no title the user reaches is no one to them.
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			t.Fatalf("%s's titles: %v", name, err)
		}
		return names(page.Items)
	}
	if got := titles("Ben Actor"); !slices.Equal(got, []string{"The Heist"}) {
		t.Fatalf("before: Ben Actor's titles %v", got)
	}

	// The addon drops Ben Actor and credits someone new.
	addon.mu.Lock()
	movie.Cast = stremio.Names{"Ana Actor", "Cleo Actor"}
	addon.metas["movie/tt1"] = movie
	addon.mu.Unlock()
	if err := e.service.Refresh(t.Context(), e.admin, heist.ID); err != nil {
		t.Fatal(err)
	}
	if got := titles("Ben Actor"); len(got) != 0 {
		t.Errorf("Ben Actor, no longer credited, still lists %v", got)
	}
	for _, name := range []string{"Ana Actor", "Cleo Actor"} {
		if got := titles(name); !slices.Equal(got, []string{"The Heist"}) {
			t.Errorf("%s's titles: %v", name, got)
		}
	}
}

// The cast, directors and writers an addon gives only as Stremio links
// are the title's people, in their order, as Stremio apps show them, and
// open with the title on their page.
func TestPeopleGivenAsLinks(t *testing.T) {
	t.Parallel()
	e := languageEnv{env: newEnv(t)}
	addon := describedAddon()
	addon.rawMetas = map[string]string{"movie/tt1": `{"id": "tt1", "type": "movie", "name": "The Heist", "links": [
		{"name": "Drama", "category": "Genres", "url": "stremio:///discover"},
		{"name": "Ana Actor", "category": "Cast", "url": "stremio:///search?search=Ana"},
		{"name": "Ben Actor", "category": "Cast", "url": "stremio:///search?search=Ben"},
		{"name": "Eve Director", "category": "Directors", "url": "stremio:///search?search=Eve"},
		{"name": "Finn Writer", "category": "Writers", "url": "stremio:///search?search=Finn"}]}`}
	e.install(addons.Shared(), addon)
	id := e.titleIDs("Top (Movies)")["The Heist"]
	item, err := e.service.Item(t.Context(), e.admin, id)
	if err != nil {
		t.Fatal(err)
	}
	var people []string
	for _, person := range item.People {
		people = append(people, person.Name+"/"+person.Type)
	}
	if want := []string{"Ana Actor/Actor", "Ben Actor/Actor", "Eve Director/Director", "Finn Writer/Writer"}; !slices.Equal(people, want) {
		t.Errorf("people %v, want %v", people, want)
	}
	page, err := e.service.PersonTitles(t.Context(), e.admin, PersonID("Eve Director"), []Kind{KindMovie}, 10)
	if err != nil || !slices.Equal(names(page.Items), []string{"The Heist"}) {
		t.Errorf("the director's titles: %v %v", names(page.Items), err)
	}
}

// A people search may find a title Polyfin knows the person in under
// another addon's identifier, a "tmdb:" one for the "tt" of the library:
// the person's page lists it once, as the library's title.
func TestPersonTitlesListATitleFoundAgainOnce(t *testing.T) {
	t.Parallel()
	e := languageEnv{env: newEnv(t)}
	e.install(addons.Shared(), describedAddon())
	search := []stremio.Extra{{Name: "search", IsRequired: true}}
	e.install(addons.Shared(), &fakeAddon{
		manifest: stremio.Manifest{ID: "people", Name: "People", Version: "1", Types: []string{"movie"},
			Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta", IDPrefixes: []string{"tmdb:"}}},
			Catalogs:  []stremio.Catalog{{Type: "movie", ID: "people_search_movie", Name: "People Search", Extra: search}}},
		catalogs: map[string][]stremio.Meta{"movie/people_search_movie": {
			{ID: "tmdb:7", Type: "movie", Name: "The Heist", ImdbID: "tt1"},
			{ID: "tmdb:8", Type: "movie", Name: "Another Heist", ImdbID: "tt8"},
		}},
		byPerson: true,
	})
	heist := e.titleIDs("Top (Movies)")["The Heist"]
	// Opening the title credits Ana Actor in it.
	if _, err := e.service.Item(t.Context(), e.admin, heist); err != nil {
		t.Fatal(err)
	}
	page, err := e.service.PersonTitles(t.Context(), e.admin, PersonID("Ana Actor"), []Kind{KindMovie}, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := names(page.Items)
	slices.Sort(got)
	if !slices.Equal(got, []string{"Another Heist", "The Heist"}) || page.Total != 2 {
		t.Fatalf("Ana Actor's titles: %v, total %d", got, page.Total)
	}
	for _, item := range page.Items {
		if item.Name == "The Heist" && item.ID != heist {
			t.Errorf("The Heist is the people search's %v, not the library's %v", item.ID, heist)
		}
	}
}
