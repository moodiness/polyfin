package accounts

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// Version filters are checked as the server's version rules are, with
// their errors, and kept in their order: kinds and codecs in the order of
// their lists, words trimmed and once whatever their case, languages by
// their ISO 639-2/B code, once. Nothing set hides nothing.
func TestVersionFiltersAreCheckedAsTheServerRules(t *testing.T) {
	t.Parallel()
	words := make([]string, MaxHiddenVersionWords+1)
	languages := make([]string, MaxVersionLanguages+1)
	for i := range words {
		words[i] = "word" + strings.Repeat("x", i)
	}
	for i := range languages {
		languages[i] = "fr"
	}
	for _, c := range []struct {
		name    string
		filters VersionFilters
		want    error
	}{
		{"an unknown kind of release", VersionFilters{HiddenReleases: []string{"rip"}}, ErrInvalidHiddenReleases},
		{"a kind twice", VersionFilters{HiddenReleases: []string{"cam", "cam"}}, ErrInvalidHiddenReleases},
		{"an unknown codec", VersionFilters{HiddenCodecs: []string{"theora"}}, ErrInvalidHiddenVersionCodecs},
		{"a negative size", VersionFilters{LargerGB: -1}, ErrInvalidHideVersionsLarger},
		{"a size above the bound", VersionFilters{LargerGB: MaxHideVersionsLargerGB + 1}, ErrInvalidHideVersionsLarger},
		{"too many words", VersionFilters{Words: words}, ErrInvalidHiddenVersionWords},
		{"a word too long", VersionFilters{Words: []string{strings.Repeat("a", MaxHiddenVersionWordLength+1)}}, ErrInvalidHiddenVersionWords},
		{"a control character", VersionFilters{Words: []string{"a\tb"}}, ErrInvalidHiddenVersionWords},
		{"an unknown language", VersionFilters{AudioLanguages: []string{"xx"}}, ErrInvalidVersionLanguages},
		{"several languages without one", VersionFilters{AudioLanguages: []string{"mul"}}, ErrInvalidVersionLanguages},
		{"uncoded languages", VersionFilters{AudioLanguages: []string{"mis"}}, ErrInvalidVersionLanguages},
		{"too many languages", VersionFilters{AudioLanguages: languages}, ErrInvalidVersionLanguages},
	} {
		if _, err := c.filters.normalized(); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	got, err := VersionFilters{HiddenReleases: []string{"early", "cam"}, HiddenCodecs: []string{"h264", "av1"}, LargerGB: MaxHideVersionsLargerGB,
		Words: []string{" CAM ", "", "cam", "Sample"}, AudioLanguages: []string{"fr", "FRA", "it-IT", "ger"}}.normalized()
	want := VersionFilters{HiddenReleases: []string{"cam", "early"}, HiddenCodecs: []string{"av1", "h264"}, LargerGB: MaxHideVersionsLargerGB,
		Words: []string{"CAM", "Sample"}, AudioLanguages: []string{"fre", "ita", "ger"}}
	if err != nil || !got.equal(want) || !got.Hides() {
		t.Errorf("normalized: %+v %v, want %+v", got, err, want)
	}
	if none, err := (VersionFilters{Words: []string{" "}}).normalized(); err != nil || none.Hides() || none.Words != nil {
		t.Errorf("nothing set: %+v %v", none, err)
	}
}

// A group's version filters reach the members who follow it in Versions,
// not one who keeps the section as their own; a change to the filters of a
// follower is refused unless it makes the section their own, and the other
// sections keep following. A user's own filters are theirs alone, and an
// invalid change keeps the filters as they were.
func TestVersionFiltersFollowTheGroup(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	group := kidsGroup(t, store)
	follows := mustCreate(t, store, NewUser{Name: "follows", Password: "correct horse", Group: &group.ID})
	keeps := mustCreate(t, store, NewUser{Name: "keeps", Password: "correct horse", Group: &group.ID})
	alone := mustCreate(t, store, NewUser{Name: "alone", Password: "correct horse"})
	other := mustCreate(t, store, NewUser{Name: "other", Password: "correct horse"})
	if _, err := store.UpdateUser(ctx, keeps.ID, UserChanges{OwnSections: &[]string{SectionVersions}}, nil); err != nil {
		t.Fatal(err)
	}

	french := VersionFilters{AudioLanguages: []string{"fre"}, HiddenReleases: []string{"cam"}}
	if _, err := store.UpdateGroup(ctx, group.ID, GroupChanges{Limits: UserChanges{VersionFilters: &VersionFilters{AudioLanguages: []string{"xx"}}}}); !errors.Is(err, ErrInvalidVersionLanguages) {
		t.Errorf("an invalid group change: %v", err)
	}
	if changes := (GroupChanges{Limits: UserChanges{VersionFilters: &french}}); !slices.Equal(changes.Sections(), []string{SectionVersions}) {
		t.Errorf("sections of the change: %v", changes.Sections())
	}
	updated, err := store.UpdateGroup(ctx, group.ID, GroupChanges{Limits: UserChanges{VersionFilters: &VersionFilters{AudioLanguages: []string{"fr"},
		HiddenReleases: []string{"cam"}}}})
	if err != nil || !updated.VersionFilters.equal(french) {
		t.Fatalf("the group's filters: %+v %v", updated.VersionFilters, err)
	}
	if got := mustUser(t, store, follows.ID); !got.VersionFilters.equal(french) {
		t.Errorf("the follower's filters: %+v", got.VersionFilters)
	}
	if got := mustUser(t, store, keeps.ID); got.VersionFilters.Hides() {
		t.Errorf("the member keeping their own: %+v", got.VersionFilters)
	}

	small := VersionFilters{LargerGB: 4}
	if _, err := store.UpdateUser(ctx, follows.ID, UserChanges{VersionFilters: &small}, nil); !errors.Is(err, ErrFollowsGroup) {
		t.Errorf("changing a followed section: %v", err)
	}
	got, err := store.UpdateUser(ctx, follows.ID, UserChanges{VersionFilters: &small, DetachFromGroup: true}, nil)
	if err != nil || !slices.Equal(got.OwnSections, []string{SectionVersions}) || !got.VersionFilters.equal(small) || !got.FollowsGroup(SectionPlayback) {
		t.Errorf("detaching from Versions: %v %+v %v", got.OwnSections, got.VersionFilters, err)
	}

	if got, err := store.UpdateUser(ctx, alone.ID, UserChanges{VersionFilters: &small}, nil); err != nil || !got.VersionFilters.equal(small) {
		t.Errorf("a user's own filters: %+v %v", got.VersionFilters, err)
	}
	if _, err := store.UpdateUser(ctx, alone.ID, UserChanges{VersionFilters: &VersionFilters{HiddenCodecs: []string{"theora"}}}, nil); !errors.Is(err, ErrInvalidHiddenVersionCodecs) {
		t.Errorf("an invalid change: %v", err)
	}
	if got := mustUser(t, store, alone.ID); !got.VersionFilters.equal(small) {
		t.Errorf("after an invalid change: %+v", got.VersionFilters)
	}
	if got := mustUser(t, store, other.ID); got.VersionFilters.Hides() {
		t.Errorf("another user: %+v", got.VersionFilters)
	}

	// Following Versions again takes the group's filters back.
	if got, err := store.UpdateUser(ctx, follows.ID, UserChanges{OwnSections: &[]string{}}, nil); err != nil || !got.VersionFilters.equal(french) {
		t.Errorf("following again: %+v %v", got.VersionFilters, err)
	}
	// A reset of the group clears its filters, for the followers too.
	if _, err := store.ResetGroup(ctx, group.ID); err != nil {
		t.Fatal(err)
	}
	if got := mustUser(t, store, follows.ID); got.VersionFilters.Hides() {
		t.Errorf("after the group's reset: %+v", got.VersionFilters)
	}
}
