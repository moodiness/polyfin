package accounts

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

// ageSignIns moves every token's sign-in back past SignInOverlap, as if
// that long had passed since.
func ageSignIns(t *testing.T, store *Store) {
	t.Helper()
	if _, err := store.db.Exec(t.Context(), "UPDATE device_tokens SET created_at = created_at - $1 * interval '1 second'",
		int((SignInOverlap + time.Second).Seconds())); err != nil {
		t.Fatal(err)
	}
}

// Sign-ins at once from one device identifier each keep their token, on
// one device.
func TestParallelSignInsFromOneDeviceEachKeepTheirToken(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	alice := mustCreate(t, store, NewUser{Name: "alice", Password: "correct horse"})
	tokens := make([]string, MaxDeviceSignIns)
	devices := make([]Device, len(tokens))
	errs := make([]error, len(tokens))
	var signingIn sync.WaitGroup
	for i := range tokens {
		signingIn.Go(func() { tokens[i], devices[i], errs[i] = store.SignInDevice(ctx, alice.ID, device("tv")) })
	}
	signingIn.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("sign-in %d: %v", i, err)
		}
		if !signedIn(ctx, store, tokens[i]) {
			t.Errorf("the token of sign-in %d is refused", i)
		}
		if devices[i].ID != devices[0].ID {
			t.Errorf("sign-in %d made another device", i)
		}
	}
	if listed, err := store.Devices(ctx, alice.ID); err != nil || len(listed) != 1 {
		t.Errorf("devices: %d, %v", len(listed), err)
	}
}

// A device holds MaxDeviceSignIns tokens: a sign-in past them retires the
// oldest, however recent.
func TestADeviceHoldsBoundedTokens(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	alice := mustCreate(t, store, NewUser{Name: "alice", Password: "correct horse"})
	tokens := make([]string, MaxDeviceSignIns+2)
	for i := range tokens {
		var err error
		if tokens[i], _, err = store.SignInDevice(ctx, alice.ID, device("tv")); err != nil {
			t.Fatal(err)
		}
	}
	for i, token := range tokens {
		if want := i >= 2; signedIn(ctx, store, token) != want {
			t.Errorf("token %d works: %t, want %t", i, !want, want)
		}
	}
}

// A sign-in through the identity provider, which opens the admin app
// without a second step, and one without keep no token of each other:
// neither token takes the other's way of signing in.
func TestSignInsThroughTheProviderAndWithoutKeepNoTokenOfEachOther(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	alice := mustCreate(t, store, NewUser{Name: "alice", Password: "correct horse"})
	viaProvider := device("tv")
	viaProvider.Provider = true
	signIn := func(info DeviceInfo) string {
		t.Helper()
		token, signed, err := store.SignInDevice(ctx, alice.ID, info)
		if err != nil {
			t.Fatal(err)
		}
		if resolved, _, err := store.DeviceByToken(ctx, token, "192.0.2.1"); err != nil || resolved.Provider != info.Provider || signed.Provider != info.Provider {
			t.Fatalf("signed in with provider %t: device %t, resolved %t (%v)", info.Provider, signed.Provider, resolved.Provider, err)
		}
		return token
	}

	password := signIn(device("tv"))
	first, second := signIn(viaProvider), signIn(viaProvider)
	if signedIn(ctx, store, password) || !signedIn(ctx, store, first) || !signedIn(ctx, store, second) {
		t.Error("the sign-ins through the provider kept the one without, or not each other")
	}
	again := signIn(device("tv"))
	if signedIn(ctx, store, first) || signedIn(ctx, store, second) || !signedIn(ctx, store, again) {
		t.Error("a sign-in without the provider kept those through it")
	}
}

// A sign-in that keeps the device's earlier tokens keeps the capabilities
// its app reported; one that keeps none resets them, as the app reports
// them again.
func TestOnlyADeviceSigningInAnewForgetsItsCapabilities(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	alice := mustCreate(t, store, NewUser{Name: "alice", Password: "correct horse"})
	_, tv, err := store.SignInDevice(ctx, alice.ID, device("tv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetCapabilities(ctx, tv.ID, Capabilities{SupportedCommands: []string{"GoHome"}, SupportsMediaControl: true}); err != nil {
		t.Fatal(err)
	}
	if _, tv, err = store.SignInDevice(ctx, alice.ID, device("tv")); err != nil || !tv.Capabilities.SupportsMediaControl {
		t.Errorf("capabilities after a sign-in of the same moment: %+v %v", tv.Capabilities, err)
	}
	ageSignIns(t, store)
	if _, tv, err = store.SignInDevice(ctx, alice.ID, device("tv")); err != nil || tv.Capabilities.SupportsMediaControl || len(tv.Capabilities.SupportedCommands) != 0 {
		t.Errorf("capabilities after a later sign-in: %+v %v", tv.Capabilities, err)
	}
}

// Whatever signs a device out ends every token it holds, and tells of the
// device once. A password changed from the device keeps them all.
func TestSigningADeviceOutEndsEveryToken(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	ctx := t.Context()
	var mu sync.Mutex
	var told []ID
	store.OnSignOut(func(out SignOut) {
		mu.Lock()
		defer mu.Unlock()
		for _, d := range out.Devices {
			told = append(told, d.ID)
		}
	})
	count := 0
	for _, tc := range []struct {
		name    string
		signOut func(user User, tv Device, tvTokens []string, phone Device) error
	}{
		{"the app signing out", func(_ User, _ Device, tvTokens []string, _ Device) error {
			return store.SignOutDevice(ctx, tvTokens[1])
		}},
		{"its user", func(user User, tv Device, _ []string, _ Device) error {
			return store.RevokeDevice(ctx, user.ID, tv.ID, user)
		}},
		{"its device identifier", func(user User, tv Device, _ []string, _ Device) error {
			_, err := store.SignOutDeviceID(ctx, tv.DeviceID, user)
			return err
		}},
		{"a password changed from another device", func(user User, _ Device, _ []string, phone Device) error {
			return store.ChangePasswordFromDevice(ctx, user.ID, "correct horse", "battery staple", phone.ID)
		}},
		{"the account disabled", func(user User, _ Device, _ []string, _ Device) error {
			_, err := store.UpdateUser(ctx, user.ID, UserChanges{IsDisabled: new(true)}, nil)
			return err
		}},
	} {
		count++
		user := mustCreate(t, store, NewUser{Name: fmt.Sprintf("user%d", count), Password: "correct horse"})
		tvTokens := make([]string, 2)
		var tv Device
		for i := range tvTokens {
			var err error
			if tvTokens[i], tv, err = store.SignInDevice(ctx, user.ID, device(fmt.Sprintf("tv%d", count))); err != nil {
				t.Fatal(err)
			}
		}
		_, phone, err := store.SignInDevice(ctx, user.ID, device(fmt.Sprintf("phone%d", count)))
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		told = nil
		mu.Unlock()
		if err := tc.signOut(user, tv, tvTokens, phone); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		for i, token := range tvTokens {
			if signedIn(ctx, store, token) {
				t.Errorf("%s: token %d still works", tc.name, i)
			}
		}
		mu.Lock()
		if n := len(slices.DeleteFunc(slices.Clone(told), func(id ID) bool { return id != tv.ID })); n != 1 {
			t.Errorf("%s: told of %v, want the device once", tc.name, told)
		}
		mu.Unlock()
	}

	alice := mustCreate(t, store, NewUser{Name: "alice", Password: "correct horse"})
	first, tv, _ := store.SignInDevice(ctx, alice.ID, device("tv"))
	second, _, _ := store.SignInDevice(ctx, alice.ID, device("tv"))
	if err := store.ChangePasswordFromDevice(ctx, alice.ID, "correct horse", "battery staple", tv.ID); err != nil {
		t.Fatal(err)
	}
	if !signedIn(ctx, store, first) || !signedIn(ctx, store, second) {
		t.Error("a password changed from the device ended one of its tokens")
	}
}
