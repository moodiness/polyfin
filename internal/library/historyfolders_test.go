package library

import (
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
)

// A recorded folder link is not proof that the viewer can follow it.
// Compare a batch with opening each item under the same account.
func TestTitleFoldersRespectTheViewersAccess(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.install(addons.Shared(), ratedAddon())
	ctx := t.Context()
	shows := e.children(e.member, "Shows", 0, 10).Items
	if len(shows) != 2 {
		t.Fatalf("got %d shows", len(shows))
	}
	parent := e.library(e.member, "Shows").ID
	var episodes []*Item
	for _, show := range shows {
		eps, err := e.service.Episodes(ctx, e.member, show.ID, nil)
		if err != nil || len(eps) != 1 {
			t.Fatalf("episodes of %s: %v, %v", show.Name, names(eps), err)
		}
		episodes = append(episodes, &eps[0])
	}
	child := e.restrict("child", accounts.ParentalControl{MaxRating: new(13)})
	check := func(user accounts.User, count int) {
		t.Helper()
		under, err := e.service.TitlesUnder(ctx, user, episodes, parent)
		if err != nil {
			t.Fatal(err)
		}
		var matched int
		for _, episode := range episodes {
			folders, err := e.service.Ancestors(ctx, user, episode.ID)
			want := err == nil && slices.ContainsFunc(folders, func(f Item) bool { return f.ID == parent })
			if in, ok := under[episode.ID]; !ok || in != want {
				t.Errorf("%s, %s: under library %v, want %v", user.Name, episode.SeriesName, in, want)
			}
			if under[episode.ID] {
				matched++
			}
		}
		if matched != count {
			t.Errorf("%s: got %d episodes, want %d", user.Name, matched, count)
		}
	}
	check(e.member, 2)
	check(child, 1)
	check(e.member, 2)
	if _, err := e.service.db.Exec(ctx, "DELETE FROM items WHERE id = $1", episodes[0].SeasonID); err != nil {
		t.Fatal(err)
	}
	check(e.member, 1)
}
