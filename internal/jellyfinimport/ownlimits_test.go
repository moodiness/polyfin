package jellyfinimport

import (
	"encoding/json"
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

// A user's own import reads what its memory holds, each page counted as
// it decodes before it is decoded, then each title as it is kept, its
// texts bounded: past it, it stops and keeps the titles it read, which
// take the place of those the import before kept.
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

	// The first import reads all of three, the first named with a
	// megabyte, which it keeps cut to 4 KiB.
	long := strings.Repeat("é", 1<<19)
	h.f.items["jf-bob"] = map[string][]map[string]any{"IsPlayed": played(3, long)}
	if _, err := h.ImportOwn(t.Context(), asBob, bob); err != nil {
		t.Fatal(err)
	}
	status := h.ended(t)
	if kept := names(); status.State != StateDone || len(kept) != 3 || len(kept[2]) > maxText || !strings.HasPrefix(long, kept[2]) {
		t.Fatalf("the first import: %+v, kept %.40q", status, kept)
	}

	// The next one meets six, two a page: its memory holds the first page
	// as it decodes, then the two titles kept of it, but not the second
	// page as it decodes. It keeps two.
	movies := played(6, "")
	h.f.items["jf-bob"] = map[string][]map[string]any{"IsPlayed": movies}
	first, err := json.Marshal(map[string]any{"Items": movies[:2], "TotalRecordCount": len(movies), "StartIndex": 0})
	if err != nil {
		t.Fatal(err)
	}
	h.timing.ownMemory = decodedSize(first) + 64
	if _, err := h.ImportOwn(t.Context(), asBob, bob); err != nil {
		t.Fatal(err)
	}
	status = h.ended(t)
	if status.State != StateFailed || status.Problem != ProblemTooLarge || status.Users[0].Problem != ProblemTooLarge {
		t.Errorf("an import past its memory: %+v", status)
	}
	if kept := names(); !slices.Equal(kept, []string{"Movie 0", "Movie 1"}) {
		t.Errorf("an import past its memory kept %d titles: %.40q", len(kept), kept)
	}
}

// A page whose decoding would take more memory than a user's own import
// has left is not decoded, however many items the server crams into it:
// the import stops before it, as past its memory, and keeps the titles of
// the pages before.
func TestAUsersOwnImportDecodesNoPagePastItsMemory(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	bob := h.user(t, "bob")
	h.f.users = []map[string]any{{"Id": "jf-bob", "Name": "Bob"}}
	h.f.passwords = map[string]string{"Bob": "bob's password"}
	h.f.ignoresUser, h.f.noMe, h.f.adminsOnly = true, true, true
	// Past its first page, the server answers with every item left, as a
	// server ignoring the page size does: twenty thousand at once.
	h.f.items["jf-bob"] = map[string][]map[string]any{"IsPlayed": played(20_002, "")}
	h.f.wholeFrom = 2
	h.timing.ownMemory = 1 << 20
	asBob := Connection{Kind: Jellyfin, Address: h.f.url, Credentials: Credentials{Name: "Bob", Password: "bob's password"}}
	if _, err := h.ImportOwn(t.Context(), asBob, bob); err != nil {
		t.Fatal(err)
	}
	status := h.ended(t)
	if status.State != StateFailed || status.Problem != ProblemTooLarge {
		t.Errorf("an import meeting a page past its memory: %+v", status)
	}
	var kept []string
	for _, row := range h.kept(t, bob.ID, Jellyfin) {
		kept = append(kept, row.Name)
	}
	slices.Sort(kept)
	if !slices.Equal(kept, []string{"Movie 0", "Movie 1"}) {
		t.Errorf("an import meeting a page past its memory kept %d titles, want the first page's two", len(kept))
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
