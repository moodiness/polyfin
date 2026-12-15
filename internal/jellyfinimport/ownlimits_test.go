package jellyfinimport

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// played lists n movies played, known by no identifier, which Polyfin
// keeps as not found, named after their number, the first named name when
// it is given.
func played(n int, name string) []map[string]any {
	movies := make([]map[string]any, n)
	for i := range movies {
		title := fmt.Sprintf("Movie %d", i)
		if i == 0 && name != "" {
			title = name
		}
		movies[i] = movie(fmt.Sprint("m", i), title, map[string]string{}, map[string]any{"Played": true})
	}
	return movies
}

// A user's own import reads what its memory holds, the texts of an item
// bounded as they are decoded: past it, it stops and keeps the titles it
// read, which take the place of those the import before kept.
func TestAUsersOwnImportStopsAtItsMemory(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	bob := h.user(t, "bob")
	h.f.users = []map[string]any{{"Id": "jf-bob", "Name": "Bob"}}
	h.f.passwords = map[string]string{"Bob": "bob's password"}
	h.f.ignoresUser, h.f.noMe, h.f.adminsOnly = true, true, true
	asBob := Connection{Kind: Jellyfin, Address: h.f.url, Credentials: Credentials{Name: "Bob", Password: "bob's password"}}
	names := func() []string {
		var names []string
		for _, row := range h.kept(t, bob.ID, Jellyfin) {
			names = append(names, row.Name)
		}
		slices.Sort(names)
		return names
	}

	// The first import reads all of three.
	h.f.items["jf-bob"] = map[string][]map[string]any{"IsPlayed": played(3, "")}
	if _, err := h.ImportOwn(t.Context(), asBob, bob); err != nil {
		t.Fatal(err)
	}
	if status := h.ended(t); status.State != StateDone || len(names()) != 3 {
		t.Fatalf("the first import: %+v, kept %q", status, names())
	}

	// The next one meets six, the first named with a megabyte: it holds
	// two, the first cut to 4 KiB.
	long := strings.Repeat("é", 1<<19)
	h.f.items["jf-bob"] = map[string][]map[string]any{"IsPlayed": played(6, long)}
	h.timing.ownMemory = 8000
	if _, err := h.ImportOwn(t.Context(), asBob, bob); err != nil {
		t.Fatal(err)
	}
	status := h.ended(t)
	if status.State != StateFailed || status.Problem != ProblemTooLarge || status.Users[0].Problem != ProblemTooLarge {
		t.Errorf("an import past its memory: %+v", status)
	}
	kept := names()
	if len(kept) != 2 || kept[0] != "Movie 1" || len(kept[1]) > maxText || !strings.HasPrefix(long, kept[1]) {
		t.Errorf("an import past its memory kept %d titles: %.40q", len(kept), kept)
	}
}

// A user's own import that takes longer than it may stops there, and says
// so.
func TestAUsersOwnImportStopsAtItsTime(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	bob := h.user(t, "bob")
	h.f.users = []map[string]any{{"Id": "jf-bob", "Name": "Bob"}}
	h.f.passwords = map[string]string{"Bob": "bob's password"}
	h.f.ignoresUser, h.f.noMe, h.f.adminsOnly = true, true, true
	h.f.items["jf-bob"] = map[string][]map[string]any{"IsPlayed": played(3, "")}
	hold := make(chan struct{})
	defer close(hold)
	h.f.mu.Lock()
	h.f.hold = hold
	h.f.mu.Unlock()
	h.timing.ownRead = 200 * time.Millisecond
	asBob := Connection{Kind: Jellyfin, Address: h.f.url, Credentials: Credentials{Name: "Bob", Password: "bob's password"}}
	if _, err := h.ImportOwn(t.Context(), asBob, bob); err != nil {
		t.Fatal(err)
	}
	if status := h.ended(t); status.State != StateFailed || status.Problem != ProblemTooLong {
		t.Errorf("an import past its time: %+v", status)
	}
}
