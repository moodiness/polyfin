package library

import (
	"slices"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/addons"
)

func TestFamilyCandidatesRespectEachViewAndUseKeptPages(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	addon := ratedAddon()
	e.install(addons.Shared(), addon)
	child := e.restrict("child", accounts.ParentalControl{MaxRating: new(13), BlockUnrated: []string{"Movie"}})
	ctx := t.Context()
	pages := e.children(child, "Top", 0, 100)
	calls := func() int { addon.mu.Lock(); defer addon.mu.Unlock(); return len(addon.requests) }
	before := calls()
	candidates := func(u accounts.User) []string {
		t.Helper()
		items, err := e.service.FamilyCandidates(ctx, u)
		if err != nil {
			t.Fatal(err)
		}
		return names(items)
	}
	if got := candidates(child); !slices.Equal(got, []string{"Family", "Teen", "Local"}) {
		t.Fatalf("age and unrated filters: %v", got)
	}
	if err := e.service.userData.Hide(ctx, child.ID, pages.Items[0].ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.db.Exec(ctx, "INSERT INTO user_data (user_id,item_id,played) VALUES ($1,$2,true)", child.ID, pages.Items[1].ID); err != nil {
		t.Fatal(err)
	}
	if got := candidates(child); !slices.Equal(got, []string{"Local"}) {
		t.Fatalf("hidden and played: %v", got)
	}
	child.HiddenLibraries = []accounts.ID{e.library(child, "Top").ID}
	if got := candidates(child); len(got) != 0 {
		t.Errorf("hidden library: %v", got)
	}
	if got := candidates(e.member); !slices.Contains(got, "Crime") || !slices.Contains(got, "Family") {
		t.Errorf("unrestricted: %v", got)
	}
	if calls() != before {
		t.Errorf("recommendations made %d extra addon calls", calls()-before)
	}
}
