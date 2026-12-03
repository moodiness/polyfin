package accounts

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

// iptvViewer is a member allowed IPTV playlists, on a server that allows
// them.
func iptvViewer(t *testing.T, store *Store, name string) User {
	t.Helper()
	settings := store.Settings()
	settings.IptvPlaylists = true
	if _, err := store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	user := mustCreate(t, store, NewUser{Name: name, Password: "correct horse"})
	user, err := store.UpdateUser(t.Context(), user.ID, UserChanges{IptvPlaylists: new(true)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

// Playlists for IPTV apps are off by default, for the server and every
// user, administrators included; the server's setting off refuses the
// links made, without deleting them.
func TestAppLinksAreOffByDefault(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	if store.Settings().IptvPlaylists {
		t.Error("IPTV playlists are on by default")
	}
	administrator := mustCreate(t, store, NewUser{Name: "admin", Password: "correct horse", IsAdministrator: true})
	if administrator.IptvPlaylists {
		t.Error("an administrator may have IPTV playlists by default")
	}
	if _, _, err := store.CreateAppLink(ctx, administrator.ID, AppLinkIPTV, "Living room"); !errors.Is(err, ErrAppLinksOff) {
		t.Errorf("a link without the setting: %v", err)
	}
	user := iptvViewer(t, store, "alex")
	_, token, err := store.CreateAppLink(ctx, user.ID, AppLinkIPTV, "Living room")
	if err != nil {
		t.Fatal(err)
	}
	settings := store.Settings()
	settings.IptvPlaylists = false
	if _, err := store.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AppLinkByToken(ctx, AppLinkIPTV, token); !errors.Is(err, ErrAppLinksOff) {
		t.Errorf("a link while the server does not allow them: %v", err)
	}
	settings.IptvPlaylists = true
	if _, err := store.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AppLinkByToken(ctx, AppLinkIPTV, token); err != nil {
		t.Errorf("the link once allowed again: %v", err)
	}
}

// A link is kept hashed, opens the routes of its own kind only, records
// its use once a minute, and is refused as soon as it is revoked; only its
// owner revokes it.
func TestAppLinksAreHashedAndRevokedAtOnce(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	user := iptvViewer(t, store, "alex")
	other := iptvViewer(t, store, "sam")
	link, token, err := store.CreateAppLink(ctx, user.ID, AppLinkIPTV, "  Living room TV ")
	if err != nil {
		t.Fatal(err)
	}
	if link.Name != "Living room TV" || link.Kind != AppLinkIPTV || link.User != user.ID || link.LastUsedAt != nil {
		t.Errorf("link: %+v", link)
	}
	var stored []byte
	if err := store.db.QueryRow(ctx, "SELECT secret_hash FROM app_links WHERE id = $1", link.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains([]byte(token), stored) || len(stored) != 32 || !WellFormedAppLinkToken(token) {
		t.Errorf("stored %x for token %q", stored, token)
	}
	found, owner, err := store.AppLinkByToken(ctx, AppLinkIPTV, token)
	if err != nil || found.ID != link.ID || owner.ID != user.ID || found.LastUsedAt == nil || !found.LastUsedAt.Equal(now) {
		t.Fatalf("by token: %+v %v %v", found, owner.ID, err)
	}
	if _, _, err := store.AppLinkByToken(ctx, AppLinkStremio, token); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("the link for another kind of routes: %v", err)
	}
	// The same ID with another secret is no link.
	forged := []byte(token)
	forged[len(forged)-2] ^= 1
	if forged[len(forged)-2] == '-' || forged[len(forged)-2] == '_' {
		forged[len(forged)-2] = 'A'
	}
	if _, _, err := store.AppLinkByToken(ctx, AppLinkIPTV, string(forged)); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("a forged secret: %v", err)
	}
	if _, err := store.RevokeAppLink(ctx, link.ID, AppLinkIPTV, &other.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("revoked by another user: %v", err)
	}
	if _, err := store.RevokeAppLink(ctx, link.ID, AppLinkSubsonic, &user.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("revoked as an app password: %v", err)
	}
	if links, err := store.AppLinks(ctx, user.ID, AppLinkIPTV); err != nil || len(links) != 1 {
		t.Fatalf("links: %+v %v", links, err)
	}
	if _, err := store.RevokeAppLink(ctx, link.ID, AppLinkStremio, &user.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("revoked as a link of another kind: %v", err)
	}
	if _, err := store.RevokeAppLink(ctx, link.ID, AppLinkIPTV, &user.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AppLinkByToken(ctx, AppLinkIPTV, token); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("a revoked link: %v", err)
	}
}

// A user keeps MaxAppLinks links at most, each named.
func TestAppLinksAreBounded(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	user := iptvViewer(t, store, "alex")
	for _, name := range []string{"", "   ", "tab\there", string(make([]rune, 65))} {
		if _, _, err := store.CreateAppLink(ctx, user.ID, AppLinkIPTV, name); !errors.Is(err, ErrInvalidAppLink) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	if _, _, err := store.CreateAppLink(ctx, user.ID, "xtream", "Box"); !errors.Is(err, ErrInvalidAppLink) {
		t.Errorf("an unknown kind: %v", err)
	}
	for range MaxAppLinks {
		if _, _, err := store.CreateAppLink(ctx, user.ID, AppLinkIPTV, "Box"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := store.CreateAppLink(ctx, user.ID, AppLinkIPTV, "Box"); !errors.Is(err, ErrTooManyAppLinks) {
		t.Errorf("one link too many: %v", err)
	}
}

// A link goes with its account: disabling it, taking Live TV or the
// permission away, from the user or from the group they follow, deletes
// it; an account's end refuses it; deleting the account deletes it.
func TestAppLinksGoWithTheAccount(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	user := iptvViewer(t, store, "alex")
	newLink := func() string {
		t.Helper()
		_, token, err := store.CreateAppLink(ctx, user.ID, AppLinkIPTV, "Box")
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	gone := func(what, token string) {
		t.Helper()
		if _, _, err := store.AppLinkByToken(ctx, AppLinkIPTV, token); !errors.Is(err, ErrAppLinkUnknown) {
			t.Errorf("%s: %v", what, err)
		}
	}
	for _, c := range []struct {
		what        string
		take, given UserChanges
	}{
		{"disabled", UserChanges{IsDisabled: new(true)}, UserChanges{IsDisabled: new(false)}},
		{"without Live TV", UserChanges{LiveTv: new(false)}, UserChanges{LiveTv: new(true)}},
		{"without the permission", UserChanges{IptvPlaylists: new(false)}, UserChanges{IptvPlaylists: new(true)}},
	} {
		token := newLink()
		if _, err := store.UpdateUser(ctx, user.ID, c.take, nil); err != nil {
			t.Fatal(err)
		}
		gone(c.what, token)
		if _, err := store.UpdateUser(ctx, user.ID, c.given, nil); err != nil {
			t.Fatal(err)
		}
		gone(c.what+", given back", token)
	}

	group, err := store.CreateGroup(ctx, "family", &user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if user, err = store.UpdateUser(ctx, user.ID, UserChanges{Group: &group.ID}, nil); err != nil || !user.IptvPlaylists {
		t.Fatalf("in the group: %+v %v", user, err)
	}
	token := newLink()
	if _, err := store.UpdateGroup(ctx, group.ID, GroupChanges{Limits: UserChanges{IptvPlaylists: new(false)}}); err != nil {
		t.Fatal(err)
	}
	gone("the group's permission taken", token)
	if _, err := store.UpdateGroup(ctx, group.ID, GroupChanges{Limits: UserChanges{IptvPlaylists: new(true)}}); err != nil {
		t.Fatal(err)
	}

	token = newLink()
	ends := time.Now().AddDate(0, 0, -1)
	if _, err := store.UpdateUser(ctx, user.ID, UserChanges{Group: &ID{}, EndsOn: &ends}, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AppLinkByToken(ctx, AppLinkIPTV, token); !errors.Is(err, ErrAppLinksOff) {
		t.Errorf("an ended account's link: %v", err)
	}
	if err := store.DeleteUser(ctx, user.ID); err != nil {
		t.Fatal(err)
	}
	gone("the account deleted", token)
}
