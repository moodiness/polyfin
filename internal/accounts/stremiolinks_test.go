package accounts

import (
	"errors"
	"testing"
)

// stremioUser is a member allowed the Stremio addon, on a server that
// allows it.
func stremioUser(t *testing.T, store *Store, name string) User {
	t.Helper()
	settings := store.Settings()
	settings.StremioAddon = true
	if _, err := store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	user := mustCreate(t, store, NewUser{Name: name, Password: "correct horse"})
	user, err := store.UpdateUser(t.Context(), user.ID, UserChanges{StremioAddon: new(true)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

// The Stremio addon is off by default, for the server and every user,
// administrators included; the server's setting off refuses the links
// made, without deleting them. It needs no Live TV, and IPTV playlists
// allowed do not allow it, nor it them.
func TestStremioLinksAreOffByDefault(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	if store.Settings().StremioAddon {
		t.Error("the Stremio addon is on by default")
	}
	administrator := mustCreate(t, store, NewUser{Name: "admin", Password: "correct horse", IsAdministrator: true})
	if administrator.StremioAddon {
		t.Error("an administrator may have the Stremio addon by default")
	}
	if _, _, err := store.CreateAppLink(ctx, administrator.ID, AppLinkStremio, "Phone"); !errors.Is(err, ErrAppLinksOff) {
		t.Errorf("a link without the setting: %v", err)
	}
	iptv := iptvViewer(t, store, "iptv")
	if _, _, err := store.CreateAppLink(ctx, iptv.ID, AppLinkStremio, "Phone"); !errors.Is(err, ErrAppLinksOff) {
		t.Errorf("a link of a user allowed IPTV playlists only: %v", err)
	}
	user := stremioUser(t, store, "alex")
	if _, _, err := store.CreateAppLink(ctx, user.ID, AppLinkIPTV, "Phone"); !errors.Is(err, ErrAppLinksOff) {
		t.Errorf("a playlist link of a user allowed the Stremio addon only: %v", err)
	}
	if _, err := store.UpdateUser(ctx, user.ID, UserChanges{LiveTv: new(false)}, nil); err != nil {
		t.Fatal(err)
	}
	link, token, err := store.CreateAppLink(ctx, user.ID, AppLinkStremio, "Phone")
	if err != nil || link.Kind != AppLinkStremio {
		t.Fatalf("a link without Live TV: %+v %v", link, err)
	}
	if _, _, err := store.AppLinkByToken(ctx, AppLinkIPTV, token); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("the link for the playlists' routes: %v", err)
	}
	settings := store.Settings()
	settings.StremioAddon = false
	if _, err := store.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AppLinkByToken(ctx, AppLinkStremio, token); !errors.Is(err, ErrAppLinksOff) {
		t.Errorf("a link while the server does not allow them: %v", err)
	}
	settings.StremioAddon = true
	if _, err := store.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if found, owner, err := store.AppLinkByToken(ctx, AppLinkStremio, token); err != nil || found.ID != link.ID || owner.ID != user.ID {
		t.Errorf("the link once allowed again: %+v %v", found, err)
	}
}

// A Stremio link goes when its user loses the permission, from their
// account or from their group, or is disabled; one made for IPTV apps
// beside it stays while the user may keep it.
func TestStremioLinksGoWithThePermission(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	// alex turns the server's addon on; sam may have IPTV playlists too.
	stremioUser(t, store, "alex")
	user := iptvViewer(t, store, "sam")
	if _, err := store.UpdateUser(ctx, user.ID, UserChanges{StremioAddon: new(true)}, nil); err != nil {
		t.Fatal(err)
	}
	newLink := func(kind string) string {
		t.Helper()
		_, token, err := store.CreateAppLink(ctx, user.ID, kind, "Box")
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	gone := func(what, token string) {
		t.Helper()
		if _, _, err := store.AppLinkByToken(ctx, AppLinkStremio, token); !errors.Is(err, ErrAppLinkUnknown) {
			t.Errorf("%s: %v", what, err)
		}
	}
	playlist := newLink(AppLinkIPTV)
	token := newLink(AppLinkStremio)
	if _, err := store.UpdateUser(ctx, user.ID, UserChanges{StremioAddon: new(false)}, nil); err != nil {
		t.Fatal(err)
	}
	gone("without the permission", token)
	if _, _, err := store.AppLinkByToken(ctx, AppLinkIPTV, playlist); err != nil {
		t.Errorf("the playlist link beside it: %v", err)
	}
	if _, err := store.UpdateUser(ctx, user.ID, UserChanges{StremioAddon: new(true)}, nil); err != nil {
		t.Fatal(err)
	}
	gone("given back", token)

	group, err := store.CreateGroup(ctx, "family", &user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if user, err = store.UpdateUser(ctx, user.ID, UserChanges{Group: &group.ID}, nil); err != nil || !user.StremioAddon {
		t.Fatalf("in the group: %+v %v", user, err)
	}
	token = newLink(AppLinkStremio)
	if _, err := store.UpdateGroup(ctx, group.ID, GroupChanges{Limits: UserChanges{StremioAddon: new(false)}}); err != nil {
		t.Fatal(err)
	}
	gone("the group's permission taken", token)
	if _, err := store.UpdateGroup(ctx, group.ID, GroupChanges{Limits: UserChanges{StremioAddon: new(true)}}); err != nil {
		t.Fatal(err)
	}
	token = newLink(AppLinkStremio)
	if _, err := store.UpdateUser(ctx, user.ID, UserChanges{IsDisabled: new(true)}, nil); err != nil {
		t.Fatal(err)
	}
	gone("disabled", token)
}
