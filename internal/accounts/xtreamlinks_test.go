package accounts

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// An Xtream sign-in is a generated user name, unique, and a password kept
// hashed, both typed on a remote: it opens by the two together, in any
// letter case, records its use, and is refused as an unknown one with a
// wrong password, by its token's route, and once revoked. It is listed
// beside the playlist links.
func TestXtreamSignIns(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	user := iptvViewer(t, store, "alex")
	link, password, err := store.CreateAppLink(ctx, user.ID, AppLinkXtream, "Bedroom TV")
	if err != nil {
		t.Fatal(err)
	}
	readable := func(text string, n int) bool {
		return len(text) == n && strings.Trim(text, xtreamAlphabet) == ""
	}
	if link.Kind != AppLinkXtream || !readable(link.UserName, xtreamUserNameLength) || !readable(password, xtreamPasswordLength) {
		t.Fatalf("sign-in: %+v, password %q", link, password)
	}
	var stored []byte
	if err := store.db.QueryRow(ctx, "SELECT secret_hash FROM app_links WHERE id = $1", link.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if len(stored) != 32 || strings.Contains(string(stored), password) {
		t.Errorf("stored %x for password %q", stored, password)
	}
	found, owner, err := store.AppLinkByXtream(ctx, strings.ToUpper(link.UserName), strings.ToUpper(password))
	if err != nil || found.ID != link.ID || owner.ID != user.ID || found.LastUsedAt == nil || found.UserName != link.UserName {
		t.Fatalf("by user name: %+v %v", found, err)
	}
	for _, c := range []struct{ what, userName, password string }{
		{"a wrong password", link.UserName, strings.Repeat("a", xtreamPasswordLength)},
		{"no password", link.UserName, ""},
		{"an unknown user name", "zzzzzzzz", password},
		{"the user's own name", "alex", "correct horse"},
	} {
		if _, _, err := store.AppLinkByXtream(ctx, c.userName, c.password); !errors.Is(err, ErrAppLinkUnknown) {
			t.Errorf("%s: %v", c.what, err)
		}
	}
	if _, _, err := store.AppLinkByToken(ctx, AppLinkXtream, password); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("the password as a token: %v", err)
	}

	playlist, _, err := store.CreateAppLink(ctx, user.ID, AppLinkIPTV, "Living room")
	if err != nil {
		t.Fatal(err)
	}
	if playlist.UserName != "" {
		t.Errorf("a playlist link with a user name: %+v", playlist)
	}
	links, err := store.AppLinks(ctx, user.ID, AppLinkIPTV, AppLinkXtream)
	if err != nil || len(links) != 2 {
		t.Fatalf("links: %+v %v", links, err)
	}
	if only, err := store.AppLinks(ctx, user.ID, AppLinkXtream); err != nil || len(only) != 1 || only[0].ID != link.ID {
		t.Errorf("sign-ins: %+v %v", only, err)
	}
	// A second sign-in gets a user name of its own.
	second, _, err := store.CreateAppLink(ctx, user.ID, AppLinkXtream, "Phone")
	if err != nil || second.UserName == link.UserName {
		t.Errorf("second sign-in: %+v %v", second, err)
	}
	if _, err := store.RevokeAppLink(ctx, link.ID, AppLinkXtream, &user.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AppLinkByXtream(ctx, link.UserName, password); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("a revoked sign-in: %v", err)
	}
}

// Xtream sign-ins take the setting and permission of the playlist links:
// the setting off refuses them, losing Live TV or the permission deletes
// them.
func TestXtreamSignInsFollowThePlaylistsPermission(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	user := iptvViewer(t, store, "alex")
	link, password, err := store.CreateAppLink(ctx, user.ID, AppLinkXtream, "Box")
	if err != nil {
		t.Fatal(err)
	}
	settings := store.Settings()
	settings.IptvPlaylists = false
	if _, err := store.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AppLinkByXtream(ctx, link.UserName, password); !errors.Is(err, ErrAppLinksOff) {
		t.Errorf("with the setting off: %v", err)
	}
	if _, _, err := store.CreateAppLink(ctx, user.ID, AppLinkXtream, "Box"); !errors.Is(err, ErrAppLinksOff) {
		t.Errorf("made with the setting off: %v", err)
	}
	settings.IptvPlaylists = true
	if _, err := store.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AppLinkByXtream(ctx, link.UserName, password); err != nil {
		t.Errorf("with the setting on again: %v", err)
	}
	if _, err := store.UpdateUser(ctx, user.ID, UserChanges{IptvPlaylists: new(false)}, nil); err != nil {
		t.Fatal(err)
	}
	if links, err := store.AppLinks(ctx, user.ID, AppLinkXtream); err != nil || len(links) != 0 {
		t.Errorf("sign-ins once the permission is taken: %+v %v", links, err)
	}
}
