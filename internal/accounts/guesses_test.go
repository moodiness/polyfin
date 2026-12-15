package accounts

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// openGuessed opens a store whose accounts slow down their wrong passwords
// from anywhere, as the server's do, on a clock the test moves.
func openGuessed(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	store, err := Open(t.Context(), migrated.New(t))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	return store, &now
}

// waits reports how long err has its account wait, 0 for an error of
// another kind.
func waits(err error) time.Duration {
	if delayed, ok := errors.AsType[*DelayError](err); ok {
		return delayed.Wait
	}
	return 0
}

// Wrong passwords for one account from as many addresses as there are
// passwords slow the account down after three: the next password waits,
// the right one too, and is not checked; then each wrong one doubles the
// wait. A name no account bears waits the same way, and a device the
// account signed in from before does not wait for the others.
func TestWrongPasswordsFromManyAddressesSlowTheAccountDown(t *testing.T) {
	t.Parallel()
	store, now := openGuessed(t)
	alice := mustCreate(t, store, NewUser{Name: "alice", Password: "correct horse"})
	if _, _, err := store.SignInDevice(t.Context(), alice.ID, DeviceInfo{DeviceID: "phone", DeviceName: "Phone", Client: "Test App",
		ClientVersion: "1.0.0"}); err != nil {
		t.Fatal(err)
	}
	address := 0
	from := func(device string) DeviceInfo {
		address++
		return sentFrom(fmt.Sprintf("203.0.113.%d", address), device)
	}
	for _, name := range []string{"alice", "nobody"} {
		for i := range 4 {
			if _, err := store.AuthenticateFrom(t.Context(), name, "wrong horse", from("")); !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("%s, wrong password %d: %v", name, i+1, err)
			}
		}
		if _, err := store.AuthenticateFrom(t.Context(), name, "correct horse", from("")); waits(err) != time.Second {
			t.Fatalf("%s, a password a second after the fourth wrong one: %v", name, err)
		}
	}
	if user, err := store.AuthenticateFrom(t.Context(), "alice", "correct horse", from("phone")); err != nil || user.ID != alice.ID {
		t.Fatalf("alice from her phone, while the others wait: %v", err)
	}
	*now = now.Add(time.Second)
	if _, err := store.AuthenticateFrom(t.Context(), "alice", "correct horse", from("")); err != nil {
		t.Fatalf("the right password once the wait is over: %v", err)
	}
	// The right password took back its own guess: the next wrong one is
	// the fifth, which waits twice as long as the fourth.
	if _, err := store.AuthenticateFrom(t.Context(), "alice", "wrong horse", from("")); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("a fifth wrong password: %v", err)
	}
	if _, err := store.AuthenticateFrom(t.Context(), "alice", "correct horse", from("")); waits(err) != 2*time.Second {
		t.Fatalf("a password after the fifth wrong one: %v", err)
	}
	// The account forgets its wrong passwords a quarter of an hour after
	// the last.
	*now = now.Add(15 * time.Minute)
	for i := range 4 {
		if _, err := store.AuthenticateFrom(t.Context(), "alice", "wrong horse", from("")); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("wrong password %d a quarter of an hour later: %v", i+1, err)
		}
	}
}

// A password refused before it is checked, while its client has
// hashesPerLane hashes under way or waiting, takes back its guess, for a
// name no account bears as for an account's: the account does not wait
// after it, so that the wait tells nothing of which names exist.
//
//nolint:paralleltest // fills a client's lane of the package's hash queue
func TestAPasswordNeverCheckedTakesBackItsGuess(t *testing.T) {
	store, _ := openGuessed(t)
	mustCreate(t, store, NewUser{Name: "alice", Password: "correct horse"})
	const flooding = "198.51.100.77"
	lane := clientLane(flooding)
	for _, name := range []string{"alice", "nobody"} {
		func() {
			turns := make([]chan struct{}, 0, hashesPerLane)
			defer func() {
				for _, turn := range turns {
					if turn == nil {
						hashing.done(lane)
					} else {
						hashing.leave(lane, turn)
					}
				}
			}()
			for range hashesPerLane {
				turn, err := hashing.enter(lane)
				if err != nil {
					t.Fatalf("filling the lane: %v", err)
				}
				turns = append(turns, turn)
			}
			for i := range freeGuesses + 1 {
				if _, err := store.AuthenticateFrom(t.Context(), name, "wrong horse", sentFrom(flooding, "")); !errors.Is(err, ErrTooManyPasswordChecks) {
					t.Fatalf("%s, password %d while the lane is full: %v, want it refused", name, i+1, err)
				}
			}
		}()
		if _, err := store.AuthenticateFrom(t.Context(), name, "wrong horse", sentFrom("192.0.2.1", "")); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%s, a wrong password after %d never checked: %v, want it checked", name, freeGuesses+1, err)
		}
	}
}

// A wrong current password, to change it or to confirm a choice, slows the
// account down as one at sign-in does, under the same count.
func TestWrongCurrentPasswordsSlowTheAccountDownAsAtSignIn(t *testing.T) {
	t.Parallel()
	store, _ := openGuessed(t)
	alice := mustCreate(t, store, NewUser{Name: "alice", Password: "correct horse"})
	for i := range 2 {
		if err := store.ChangePasswordAt(t.Context(), alice.ID, "wrong horse", "battery staple", nil, fmt.Sprintf("198.51.100.%d", i+1)); !errors.Is(err,
			ErrWrongPassword) {
			t.Fatalf("wrong current password %d: %v", i+1, err)
		}
	}
	for i := range 2 {
		if right, err := store.CheckPassword(t.Context(), alice.ID, "wrong horse"); right || err != nil {
			t.Fatalf("wrong confirmation %d: %v %v", i+1, right, err)
		}
	}
	if _, err := store.AuthenticateFrom(t.Context(), "alice", "correct horse", sentFrom("192.0.2.1", "")); waits(err) != time.Second {
		t.Errorf("a sign-in after four wrong current passwords: %v", err)
	}
	if err := store.ChangePasswordAt(t.Context(), alice.ID, "correct horse", "battery staple", nil, "192.0.2.1"); waits(err) != time.Second {
		t.Errorf("a password change after four wrong current passwords: %v", err)
	}
	if _, err := store.CheckPassword(t.Context(), alice.ID, "correct horse"); waits(err) != time.Second {
		t.Errorf("a confirmation after four wrong current passwords: %v", err)
	}
}
