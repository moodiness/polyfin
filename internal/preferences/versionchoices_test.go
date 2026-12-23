package preferences

import (
	"maps"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

func TestVersionChoicesNeedOptInAndReset(t *testing.T) {
	t.Parallel()
	store, users := setup(t)
	ctx := t.Context()
	sam, kim := createUser(t, users, "sam").ID, createUser(t, users, "kim").ID
	first, next := accounts.ID{1}, accounts.ID{2}
	check := func(user accounts.ID, want map[accounts.ID]accounts.ID) {
		t.Helper()
		got, err := store.VersionChoices(ctx, user)
		if err != nil || (got.ByItem == nil) != (want == nil) || !maps.Equal(got.ByItem, want) {
			t.Fatalf("choices: %v, %v, want %v", got, err, want)
		}
	}
	put := func(user, item accounts.ID, id byte) {
		t.Helper()
		if err := store.PutVersionChoice(ctx, user, item, accounts.ID{id}, SeriesGroup{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, user := range []accounts.ID{sam, kim} {
		put(user, first, 10)
		check(user, nil)
		if _, err := store.SetVersionSettings(ctx, user, true, nil); err != nil {
			t.Fatal(err)
		}
		check(user, map[accounts.ID]accounts.ID{})
		put(user, first, 11)
		put(user, next, 12)
	}
	put(sam, first, 13)
	check(sam, map[accounts.ID]accounts.ID{first: {13}, next: {12}})
	if _, err := store.SetVersionSettings(ctx, sam, false, nil); err != nil {
		t.Fatal(err)
	}
	put(sam, first, 14)
	if _, err := store.SetVersionSettings(ctx, sam, true, nil); err != nil {
		t.Fatal(err)
	}
	check(sam, map[accounts.ID]accounts.ID{})
	check(kim, map[accounts.ID]accounts.ID{first: {11}, next: {12}})
	if err := store.Reset(ctx, kim); err != nil {
		t.Fatal(err)
	}
	check(kim, nil)
}

func TestSeriesGroupsCountDistinctEpisodesAndForgetVotes(t *testing.T) {
	t.Parallel()
	store, users := setup(t)
	ctx := t.Context()
	user := createUser(t, users, "kim").ID
	show, other := accounts.ID{1}, accounts.ID{2}
	a, b := accounts.ID{3}, accounts.ID{4}
	set := func(groups *bool, want bool) {
		t.Helper()
		got, err := store.SetVersionSettings(ctx, user, true, groups)
		if err != nil || !got.Enabled || got.SeriesGroups != want {
			t.Fatalf("settings %v, %v", got, err)
		}
	}
	choose := func(i byte, series, group accounts.ID) {
		t.Helper()
		if err := store.PutVersionChoice(ctx, user, accounts.ID{i}, accounts.ID{i, group[0]}, SeriesGroup{series, group}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(total int, want map[accounts.ID]accounts.ID) {
		t.Helper()
		got, err := store.VersionChoices(ctx, user)
		if err != nil || len(got.ByItem) != total || (got.BySeries == nil) != (want == nil) || !maps.Equal(got.BySeries, want) {
			t.Fatalf("choices %v, %v, want %d items and %v", got, err, total, want)
		}
	}
	none := map[accounts.ID]accounts.ID{}
	set(nil, false)
	choose(1, show, a)
	choose(2, show, a)
	check(2, nil)
	set(new(true), true)
	check(2, none) // No retroactive votes, even if a client supplied groups.
	choose(1, show, a)
	choose(1, show, a)
	choose(3, other, a)
	check(3, none)
	choose(2, show, a)
	set(nil, true) // An older client's save keeps the setting and votes.
	check(3, map[accounts.ID]accounts.ID{show: a})
	choose(4, show, b)
	check(4, map[accounts.ID]accounts.ID{show: a})
	choose(5, show, b)
	choose(6, other, a)
	check(6, map[accounts.ID]accounts.ID{other: a}) // A tie in show only.
	choose(1, show, b)
	check(6, map[accounts.ID]accounts.ID{show: b, other: a})
	choose(4, show, accounts.ID{})
	choose(5, show, accounts.ID{})
	check(6, map[accounts.ID]accounts.ID{other: a})
	set(new(false), false)
	check(6, nil)
	set(new(true), true)
	check(6, none)
	if err := store.Reset(ctx, user); err != nil {
		t.Fatal(err)
	}
	check(0, nil)
}
