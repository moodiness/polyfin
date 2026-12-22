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
		if err != nil || (got == nil) != (want == nil) || !maps.Equal(got, want) {
			t.Fatalf("choices: %v, %v, want %v", got, err, want)
		}
	}
	put := func(user, item accounts.ID, id byte) {
		t.Helper()
		if err := store.PutVersionChoice(ctx, user, item, accounts.ID{id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, user := range []accounts.ID{sam, kim} {
		put(user, first, 10)
		check(user, nil)
		if err := store.SetRememberVersions(ctx, user, true); err != nil {
			t.Fatal(err)
		}
		check(user, map[accounts.ID]accounts.ID{})
		put(user, first, 11)
		put(user, next, 12)
	}
	put(sam, first, 13)
	check(sam, map[accounts.ID]accounts.ID{first: {13}, next: {12}})
	if err := store.SetRememberVersions(ctx, sam, false); err != nil {
		t.Fatal(err)
	}
	put(sam, first, 14)
	if err := store.SetRememberVersions(ctx, sam, true); err != nil {
		t.Fatal(err)
	}
	check(sam, map[accounts.ID]accounts.ID{})
	check(kim, map[accounts.ID]accounts.ID{first: {11}, next: {12}})
	if err := store.Reset(ctx, kim); err != nil {
		t.Fatal(err)
	}
	check(kim, nil)
}
