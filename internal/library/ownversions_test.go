package library

import (
	"errors"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/stremio"
)

// A user's own addon lists the file a server's addon lists, under its name
// and size, from a host of its own. That user's version of it is theirs,
// under an identifier of their own, with the server's link as a mirror;
// another user's version is the server's, which the own addon's link never
// joins, and the user's own is no version for them. A pin of the file,
// made from either listing, moves both.
func TestAFileAUsersOwnAddonListsIsTheirsAlone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	movies := titles("movie", 1)
	hints := stremio.StreamBehavior{Filename: "Some.Movie.2026.1080p.mkv", VideoSize: 2_000_000_000}
	e.install(addons.Shared(), &fakeAddon{
		manifest: stremio.Manifest{ID: "server", Name: "Server", Version: "1", Types: []string{"movie"},
			Resources: []stremio.Resource{{Name: "catalog"}, {Name: "meta"}, {Name: "stream"}},
			Catalogs:  []stremio.Catalog{{Type: "movie", ID: "top", Name: "Top"}}},
		catalogs: map[string][]stremio.Meta{"movie/top": movies},
		metas:    map[string]stremio.Meta{"movie/" + movies[0].ID: movies[0]},
		streams: map[string][]stremio.Stream{"movie/" + movies[0].ID: {
			{Name: "Server 1080p", URL: "https://server.example/some.mkv", BehaviorHints: hints}}},
	})
	// (Users' addons on the local network, as the test's, are an
	// administrator's.)
	e.install(addons.Personal(e.admin.ID), &fakeAddon{
		manifest: stremio.Manifest{ID: "own", Name: "Own", Version: "1", Types: []string{"movie"},
			Resources: []stremio.Resource{{Name: "stream"}}},
		streams: map[string][]stremio.Stream{"movie/" + movies[0].ID: {
			{Name: "Own 1080p", URL: "https://own.example/another.mkv", BehaviorHints: hints}}},
	})
	movie := e.children(e.member, "Top", 0, 10).Items[0].ID
	_, theirs := sameFileVersions(t, e, e.member, movie)
	if len(theirs) != 1 || theirs[0].URL != "https://server.example/some.mkv" || len(theirs[0].Mirrors) != 0 {
		t.Fatalf("another user's versions: %+v", theirs)
	}
	_, mine := sameFileVersions(t, e, e.admin, movie)
	if len(mine) != 1 || len(mine[0].Mirrors) != 1 {
		t.Fatalf("the owner's versions: %+v", mine)
	}
	links := []string{mine[0].URL, mine[0].Mirrors[0].URL}
	slices.Sort(links)
	if !slices.Equal(links, []string{"https://own.example/another.mkv", "https://server.example/some.mkv"}) {
		t.Errorf("the owner's links to the file: %q", links)
	}
	if mine[0].ID == theirs[0].ID || mine[0].Mirrors[0].ID != mine[0].ID {
		t.Errorf("the owner's version is known as the server's: %v, mirror %v, server's %v", mine[0].ID, mine[0].Mirrors[0].ID, theirs[0].ID)
	}
	known, err := e.service.Version(ctx, e.member, movie, theirs[0].ID)
	if err != nil || known.URL != "https://server.example/some.mkv" || len(known.Mirrors) != 0 {
		t.Errorf("the server's version remembered: %+v %v", known, err)
	}
	if _, err := e.service.Version(ctx, e.member, movie, mine[0].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the owner's version, opened by another user: %v", err)
	}
	if err := e.service.PinVersion(ctx, e.admin.ID, mine[0]); err != nil {
		t.Fatal(err)
	}
	pin, ok := e.service.PinnedVersion(ctx, movie)
	if !ok || !pin.Pins(mine[0]) || !pin.Pins(theirs[0]) {
		t.Errorf("the pin of the file: %+v", pin)
	}
}
