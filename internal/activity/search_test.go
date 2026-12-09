package activity

import (
	"io"
	"log/slog"
	"slices"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// The log keeps the entries about a user, and those whose name, short
// overview or overview hold a text, whatever its case, as they read in the
// language asked, not the one the server spoke when they were written. The
// total counts the entries kept, which are paged among themselves, and the
// search narrows the other filters.
func TestEntriesAreFilteredByUserAndSearch(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	pool := migrated.New(t)
	store := New(pool, func() accounts.Settings { return accounts.Settings{Language: "en"} }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	sam, root, bob := accounts.User{ID: accounts.ID{1}, Name: "Sam"}, accounts.User{ID: accounts.ID{2}, Name: "Root"},
		accounts.User{ID: accounts.ID{3}, Name: "Bob"}
	store.PlaybackStarted(ctx, sam, "Élodie au jardin", accounts.ID{9}.String(), "TV")
	store.SignedIn(ctx, root, accounts.DeviceInfo{Client: accounts.AdminApp, RemoteAddress: "192.0.2.2"})
	store.SignedIn(ctx, sam, accounts.DeviceInfo{DeviceName: "Pixel", Client: "Findroid", RemoteAddress: "192.0.2.1"})
	store.PasswordChanged(ctx, bob)
	store.PlaybackStopped(ctx, sam, "Harbor Lights", accounts.ID{8}.String(), "TV")
	if _, err := pool.Exec(ctx, `INSERT INTO activity_log (name, overview, type) VALUES ('Old entry', 'Details: code 42', 'Old')`); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name  string
		query Query
		want  []string
		total int
	}{
		{"sam's", Query{UserID: &sam.ID, Language: "fr"}, []string{"Sam a arrêté Harbor Lights sur TV", "Connexion de Sam depuis Pixel (Findroid)",
			"Sam regarde Élodie au jardin sur TV"}, 3},
		{"an unknown user's", Query{UserID: &accounts.ID{7}}, []string{}, 0},
		{"the French wording", Query{Search: "REGARDE", Language: "fr"}, []string{"Sam regarde Élodie au jardin sur TV"}, 1},
		{"the French wording read in English", Query{Search: "regarde", Language: "en"}, []string{}, 0},
		{"a short overview", Query{Search: "adresse", Language: "fr"}, []string{"Connexion de Sam depuis Pixel (Findroid)",
			"Connexion de Root depuis l’appli d’administration"}, 2},
		{"an overview", Query{Search: " Code 42 "}, []string{"Old entry"}, 1},
		// French puts a narrow no-break space before a colon; a search types a plain one.
		{"a plain space for a no-break one", Query{Search: "adresse : 192.0.2.1", Language: "fr"},
			[]string{"Connexion de Sam depuis Pixel (Findroid)"}, 1},
		{"a decomposed accent", Query{Search: "E\u0301lodie", Language: "fr"}, []string{"Sam regarde Élodie au jardin sur TV"}, 1},
		{"the second of three", Query{Search: "sam", Start: 1, Limit: 1}, []string{"Sam signed in from Pixel (Findroid)"}, 3},
		{"past the last", Query{Search: "sam", Start: 3, Limit: 1}, []string{}, 3},
		{"a type and a user", Query{Search: "pixel", Types: []string{"AuthenticationSucceeded"}, UserID: &sam.ID},
			[]string{"Sam signed in from Pixel (Findroid)"}, 1},
		{"another type", Query{Search: "pixel", Types: []string{"VideoPlayback"}, UserID: &sam.ID}, []string{}, 0},
		{"another user", Query{Search: "pixel", UserID: &root.ID}, []string{}, 0},
	} {
		page, err := store.Entries(ctx, c.query)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		names := []string{}
		for _, e := range page.Entries {
			names = append(names, e.Name)
		}
		if !slices.Equal(names, c.want) || page.Total != c.total {
			t.Errorf("%s: %q of %d, want %q of %d", c.name, names, page.Total, c.want, c.total)
		}
	}
}
