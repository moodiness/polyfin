package accounts

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/secrets"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// musicListener is a member allowed app passwords, on a server that allows
// Subsonic apps.
func musicListener(t *testing.T, store *Store, name string) User {
	t.Helper()
	settings := store.Settings()
	settings.SubsonicApps = true
	if _, err := store.UpdateSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	user := mustCreate(t, store, NewUser{Name: name, Password: "correct horse"})
	user, err := store.UpdateUser(t.Context(), user.ID, UserChanges{SubsonicApps: new(true)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

// Subsonic apps are off by default, for the server and every user,
// administrators included; the server's setting off refuses the app
// passwords made, without deleting them.
func TestAppPasswordsAreOffByDefault(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	if store.Settings().SubsonicApps {
		t.Error("Subsonic apps are on by default")
	}
	administrator := mustCreate(t, store, NewUser{Name: "admin", Password: "correct horse", IsAdministrator: true})
	if administrator.SubsonicApps {
		t.Error("an administrator may have app passwords by default")
	}
	if _, _, err := store.CreateAppLink(ctx, administrator.ID, AppLinkSubsonic, "Phone"); !errors.Is(err, ErrAppLinksOff) {
		t.Errorf("an app password without the setting: %v", err)
	}
	user := musicListener(t, store, "alex")
	_, password, err := store.CreateAppLink(ctx, user.ID, AppLinkSubsonic, "Phone")
	if err != nil {
		t.Fatal(err)
	}
	settings := store.Settings()
	settings.SubsonicApps = false
	if _, err := store.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AppLinkByPassword(ctx, AppLinkSubsonic, "alex", password); !errors.Is(err, ErrAppLinksOff) {
		t.Errorf("an app password while the server does not allow them: %v", err)
	}
	settings.SubsonicApps = true
	if _, err := store.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AppLinkByPassword(ctx, AppLinkSubsonic, "alex", password); err != nil {
		t.Errorf("the app password once allowed again: %v", err)
	}
}

// An app password is 16 symbols a remote's keyboard types, kept sealed
// with the server's key and found by its hash: an app signs in with it in
// any letter case, grouped or not, hashed with a salt, or as an API key,
// under its user's name in any letter case; the name of another user, a
// password of theirs, a wrong salt and an IPTV app's token sign in no one.
// A key that cannot open the sealed copy refuses only the salted sign-in.
// A revoked app password signs in no more.
func TestAppPasswordsAreSealedAndSignIn(t *testing.T) {
	t.Parallel()
	pool := migrated.New(t)
	ctx := t.Context()
	box, _ := secrets.New(bytes.Repeat([]byte{1}, secrets.KeySize))
	store, err := Open(ctx, pool, Sealing(box))
	if err != nil {
		t.Fatal(err)
	}
	user := musicListener(t, store, "Alex")
	other := musicListener(t, store, "sam")
	link, password, err := store.CreateAppLink(ctx, user.ID, AppLinkSubsonic, "Car")
	if err != nil {
		t.Fatal(err)
	}
	if len(password) != 16 || strings.Trim(password, "0123456789abcdefghjkmnpqrstvwxyz") != "" {
		t.Errorf("app password %q", password)
	}
	if _, theirs, err := store.CreateAppLink(ctx, other.ID, AppLinkSubsonic, "Phone"); err != nil || theirs == password {
		t.Fatalf("another user's app password: %v", err)
	}
	var stored string
	if err := pool.QueryRow(ctx, "SELECT password FROM app_links WHERE id = $1", link.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !secrets.Sealed(stored) || strings.Contains(stored, password) {
		t.Errorf("stored %q for %q", stored, password)
	}
	grouped := GroupedAppPassword(password)
	if grouped != password[:4]+" "+password[4:8]+" "+password[8:12]+" "+password[12:] {
		t.Errorf("grouped %q", grouped)
	}
	// The app hashed the password with made, Polyfin checks with salt.
	salted := func(made, salt string) func(string) bool {
		sum := md5.Sum([]byte(password + made))
		token := hex.EncodeToString(sum[:])
		return func(stored string) bool {
			sum := md5.Sum([]byte(stored + salt))
			return hex.EncodeToString(sum[:]) == token
		}
	}
	for _, c := range []struct{ what, name, given string }{
		{"as it is", "Alex", password},
		{"in another letter case", " alex ", strings.ToUpper(password)},
		{"grouped", "alex", grouped},
		{"with hyphens", "alex", strings.ReplaceAll(grouped, " ", "-")},
	} {
		found, owner, err := store.AppLinkByPassword(ctx, AppLinkSubsonic, c.name, c.given)
		if err != nil || found.ID != link.ID || owner.ID != user.ID || found.LastUsedAt == nil {
			t.Errorf("%s: %+v %v %v", c.what, found, owner.ID, err)
		}
	}
	if found, owner, err := store.AppLinkBySaltedPassword(ctx, AppLinkSubsonic, "alex", salted("c19b2d", "c19b2d")); err != nil ||
		found.ID != link.ID || owner.ID != user.ID {
		t.Errorf("hashed with a salt: %+v %v", found, err)
	}
	if found, owner, err := store.AppLinkByToken(ctx, AppLinkSubsonic, grouped); err != nil || found.ID != link.ID || owner.ID != user.ID {
		t.Errorf("as an API key: %+v %v", found, err)
	}
	changed := password[:15] + "0"
	if password[15] == '0' {
		changed = password[:15] + "1"
	}
	for _, c := range []struct{ what, name, given string }{
		{"another user's name", "sam", password},
		{"no user", "nobody", password},
		{"the account's password", "alex", "correct horse"},
		{"a symbol changed", "alex", changed},
	} {
		if _, _, err := store.AppLinkByPassword(ctx, AppLinkSubsonic, c.name, c.given); !errors.Is(err, ErrAppLinkUnknown) {
			t.Errorf("%s: %v", c.what, err)
		}
	}
	if _, _, err := store.AppLinkBySaltedPassword(ctx, AppLinkSubsonic, "alex", salted("c19b2d", "other")); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("another salt: %v", err)
	}
	settings := store.Settings()
	settings.IptvPlaylists = true
	if _, err := store.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateUser(ctx, user.ID, UserChanges{IptvPlaylists: new(true)}, nil); err != nil {
		t.Fatal(err)
	}
	_, iptv, err := store.CreateAppLink(ctx, user.ID, AppLinkIPTV, "Box")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AppLinkByToken(ctx, AppLinkSubsonic, iptv); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("an IPTV app's token as an API key: %v", err)
	}
	if _, _, err := store.AppLinkByPassword(ctx, AppLinkSubsonic, "alex", iptv); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("an IPTV app's token as a password: %v", err)
	}
	if _, _, err := store.AppLinkByToken(ctx, AppLinkIPTV, password); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("an app password as an IPTV link: %v", err)
	}

	// Another key cannot open the sealed copy: the salted sign-in fails,
	// the password itself, found by its hash, still signs in.
	otherBox, _ := secrets.New(bytes.Repeat([]byte{2}, secrets.KeySize))
	reopened, err := Open(ctx, pool, Sealing(otherBox))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reopened.AppLinkBySaltedPassword(ctx, AppLinkSubsonic, "alex", salted("c19b2d", "c19b2d")); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("opened with another key: %v", err)
	}
	if found, _, err := reopened.AppLinkByPassword(ctx, AppLinkSubsonic, "alex", password); err != nil || found.ID != link.ID {
		t.Errorf("the password with another key: %+v %v", found, err)
	}
	if _, err := store.RevokeAppLink(ctx, link.ID, AppLinkSubsonic, &user.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AppLinkByPassword(ctx, AppLinkSubsonic, "alex", password); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("a revoked app password: %v", err)
	}
	if _, _, err := store.AppLinkByToken(ctx, AppLinkSubsonic, password); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("a revoked API key: %v", err)
	}
	if _, _, err := store.AppLinkByID(ctx, AppLinkSubsonic, link.ID); !errors.Is(err, ErrAppLinkUnknown) {
		t.Errorf("a revoked app password by its identifier: %v", err)
	}
}

// A salted sign-in compares as many app passwords, of their shape, for a
// name no user has, a user without app passwords and a user with one:
// MaxAppLinks, a decoy in place of each the user lacks, so that its time
// tells nothing of the name. A decoy signs no one in.
func TestSaltedSignInTellsNothingOfTheName(t *testing.T) {
	t.Parallel()
	pool := migrated.New(t)
	ctx := t.Context()
	box, _ := secrets.New(bytes.Repeat([]byte{5}, secrets.KeySize))
	store, err := Open(ctx, pool, Sealing(box))
	if err != nil {
		t.Fatal(err)
	}
	user := musicListener(t, store, "alex")
	musicListener(t, store, "sam")
	if _, _, err := store.CreateAppLink(ctx, user.ID, AppLinkSubsonic, "Car"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"alex", "sam", "nobody"} {
		given := 0
		_, _, err := store.AppLinkBySaltedPassword(ctx, AppLinkSubsonic, name, func(password string) bool {
			if _, ok := CanonicalAppPassword(password); !ok {
				t.Errorf("%s: given %q", name, password)
			}
			given++
			return false
		})
		if !errors.Is(err, ErrAppLinkUnknown) || given != MaxAppLinks {
			t.Errorf("%s: %d app passwords compared: %v", name, given, err)
		}
	}
	for _, name := range []string{"sam", "nobody"} {
		if _, _, err := store.AppLinkBySaltedPassword(ctx, AppLinkSubsonic, name, func(string) bool { return true }); !errors.Is(err, ErrAppLinkUnknown) {
			t.Errorf("%s: a decoy signed in: %v", name, err)
		}
	}
}

// Without a key, an app password is stored as the other secrets are, as
// it is, and signs in; the key set later seals it.
func TestAppPasswordsWithoutAKeyAreSealedLater(t *testing.T) {
	t.Parallel()
	pool := migrated.New(t)
	ctx := t.Context()
	store, err := Open(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	user := musicListener(t, store, "alex")
	link, password, err := store.CreateAppLink(ctx, user.ID, AppLinkSubsonic, "Car")
	if err != nil {
		t.Fatal(err)
	}
	plain := func(stored string) bool { return stored == password }
	if _, _, err := store.AppLinkBySaltedPassword(ctx, AppLinkSubsonic, "alex", plain); err != nil {
		t.Fatal(err)
	}
	box, _ := secrets.New(bytes.Repeat([]byte{3}, secrets.KeySize))
	if sealed, err := box.SealStored(ctx, pool); err != nil || sealed != 1 {
		t.Fatalf("sealed %d: %v", sealed, err)
	}
	var stored string
	if err := pool.QueryRow(ctx, "SELECT password FROM app_links WHERE id = $1", link.ID).Scan(&stored); err != nil || !secrets.Sealed(stored) {
		t.Fatalf("stored %q: %v", stored, err)
	}
	keyed, err := Open(ctx, pool, Sealing(box))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := keyed.AppLinkBySaltedPassword(ctx, AppLinkSubsonic, "alex", plain); err != nil {
		t.Errorf("sealed later: %v", err)
	}
	other, _ := secrets.New(bytes.Repeat([]byte{4}, secrets.KeySize))
	report, err := other.Inspect(ctx, pool)
	if err != nil || len(report.Unreadable) != 1 || report.Unreadable[0].AppPassword != "Car" || report.Unreadable[0].User != "alex" {
		t.Errorf("inspected with another key: %+v %v", report, err)
	}
}

// App passwords go with the permission, from the user or their group,
// and with a disabled account.
func TestAppPasswordsGoWithThePermission(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	user := musicListener(t, store, "alex")
	gone := func(what, password string) {
		t.Helper()
		if _, _, err := store.AppLinkByPassword(ctx, AppLinkSubsonic, "alex", password); !errors.Is(err, ErrAppLinkUnknown) {
			t.Errorf("%s: %v", what, err)
		}
	}
	newPassword := func() string {
		t.Helper()
		_, password, err := store.CreateAppLink(ctx, user.ID, AppLinkSubsonic, "Car")
		if err != nil {
			t.Fatal(err)
		}
		return password
	}
	for _, c := range []struct {
		what        string
		take, given UserChanges
	}{
		{"disabled", UserChanges{IsDisabled: new(true)}, UserChanges{IsDisabled: new(false)}},
		{"without the permission", UserChanges{SubsonicApps: new(false)}, UserChanges{SubsonicApps: new(true)}},
	} {
		password := newPassword()
		if _, err := store.UpdateUser(ctx, user.ID, c.take, nil); err != nil {
			t.Fatal(err)
		}
		gone(c.what, password)
		if _, err := store.UpdateUser(ctx, user.ID, c.given, nil); err != nil {
			t.Fatal(err)
		}
		gone(c.what+", given back", password)
	}
	group, err := store.CreateGroup(ctx, "family", &user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if user, err = store.UpdateUser(ctx, user.ID, UserChanges{Group: &group.ID}, nil); err != nil || !user.SubsonicApps {
		t.Fatalf("in the group: %+v %v", user, err)
	}
	password := newPassword()
	if _, err := store.UpdateGroup(ctx, group.ID, GroupChanges{Limits: UserChanges{SubsonicApps: new(false)}}); err != nil {
		t.Fatal(err)
	}
	gone("the group's permission taken", password)
}
