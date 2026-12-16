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
// wait. A name no account bears waits the same way, and so does a device
// the account signed in from before: its identifier is the app's to tell.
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
	if _, err := store.AuthenticateFrom(t.Context(), "alice", "correct horse", from("phone")); waits(err) != time.Second {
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

// From a client the account blocks, a password is refused right or wrong,
// and takes back its guess of the account's wait either way: the next
// password, from anywhere, waits no more after a wrong one than after the
// right one, so that the wait tells nothing of which was right.
func TestABlockedClientsPasswordsLeaveTheAccountsWaitAlike(t *testing.T) {
	t.Parallel()
	for _, password := range []string{"correct horse", "wrong horse"} {
		t.Run(password, func(t *testing.T) {
			t.Parallel()
			store, now := openGuessed(t)
			mustCreate(t, store, NewUser{Name: "alice", Password: "correct horse"})
			setLoginAttempts(t, store, 3)
			const blocked = "203.0.113.5"
			for i := range 3 {
				if _, err := store.AuthenticateFrom(t.Context(), "alice", "wrong horse", sentFrom(blocked, "")); blockedBy(err) != (i == 2) {
					t.Fatalf("wrong password %d: %v", i+1, err)
				}
			}
			// The wait after the three is over.
			*now = now.Add(time.Minute)
			if _, err := store.AuthenticateFrom(t.Context(), "alice", password, sentFrom(blocked, "")); !errors.Is(err, ErrInvalidCredentials) || blockedBy(err) {
				t.Fatalf("%q from the blocked client: %v", password, err)
			}
			if _, err := store.AuthenticateFrom(t.Context(), "alice", "correct horse", sentFrom("198.51.100.4", "")); err != nil {
				t.Errorf("the right password from elsewhere, right after %q from the blocked client: %v", password, err)
			}
		})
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

// A name no account bears is answered as an account's name is, password
// for password: the same refusals and the same waits, to the nanosecond,
// before the account waits, while it does, once it no longer does, for
// passwords refused before they are checked, and once it forgot them. The
// apps' answers follow from these: 401 for a password checked, 429 with
// Retry-After for a wait or a refusal.
//
//nolint:paralleltest // fills a client's lane of the package's hash queue
func TestAnUnknownNameIsAnsweredAsAnAccountIs(t *testing.T) {
	store, now := openGuessed(t)
	mustCreate(t, store, NewUser{Name: "alice", Password: "correct horse"})
	type answer struct {
		kind string
		wait time.Duration
	}
	answerOf := func(err error) answer {
		switch {
		case errors.Is(err, ErrInvalidCredentials):
			return answer{kind: "checked"}
		case errors.Is(err, ErrTooManyPasswordChecks):
			return answer{kind: "refused unchecked"}
		case waits(err) > 0:
			return answer{kind: "waits", wait: waits(err)}
		}
		return answer{kind: fmt.Sprint(err)}
	}
	checked, refused := answer{kind: "checked"}, answer{kind: "refused unchecked"}
	waiting := func(wait time.Duration) answer { return answer{kind: "waits", wait: wait} }

	// Each password comes from an address of its own, but those refused
	// for their client's full lane.
	const flooding = "198.51.100.77"
	lane := clientLane(flooding)
	fill := func() (release func()) {
		turns := make([]chan struct{}, 0, hashesPerLane)
		for range hashesPerLane {
			turn, err := hashing.enter(lane)
			if err != nil {
				t.Fatalf("filling the lane: %v", err)
			}
			turns = append(turns, turn)
		}
		return func() {
			for _, turn := range turns {
				if turn == nil {
					hashing.done(lane)
				} else {
					hashing.leave(lane, turn)
				}
			}
		}
	}
	address := 0
	try := func(name, password string, full bool) answer {
		from := flooding
		if full {
			release := fill()
			defer release()
		} else {
			address++
			from = fmt.Sprintf("203.0.113.%d", address)
		}
		_, err := store.AuthenticateFrom(t.Context(), name, password, sentFrom(from, ""))
		return answerOf(err)
	}

	type step struct {
		what     string
		elapse   time.Duration
		password string
		full     bool
		want     answer
	}
	steps := []step{
		{"wrong password 1", 0, "wrong horse", false, checked},
		{"wrong password 2", 0, "wrong horse", false, checked},
		{"wrong password 3", 0, "wrong horse", false, checked},
		{"wrong password 4", 0, "wrong horse", false, checked},
		{"the account's password while it waits", 0, "correct horse", false, waiting(time.Second)},
		{"a wrong one half a second on", 500 * time.Millisecond, "wrong horse", false, waiting(500 * time.Millisecond)},
		{"a wrong one once the wait is over", 500 * time.Millisecond, "wrong horse", false, checked},
		{"a wrong one right after", 0, "wrong horse", false, waiting(2 * time.Second)},
	}
	for i := range freeGuesses + 1 {
		elapse := time.Duration(0)
		if i == 0 {
			elapse = 2 * time.Second
		}
		steps = append(steps, step{fmt.Sprintf("refused before it is checked, %d", i+1), elapse, "wrong horse", true, refused})
	}
	steps = append(steps,
		step{"a wrong one checked after those", 0, "wrong horse", false, checked},
		step{"a wrong one right after", 0, "wrong horse", false, waiting(4 * time.Second)},
		step{"a wrong one a quarter of an hour later", 15 * time.Minute, "wrong horse", false, checked},
		step{"another", 0, "wrong horse", false, checked},
		step{"another", 0, "wrong horse", false, checked},
		step{"another", 0, "wrong horse", false, checked},
		step{"one more", 0, "wrong horse", false, waiting(time.Second)},
	)
	for _, s := range steps {
		*now = now.Add(s.elapse)
		account, unknown := try("alice", s.password, s.full), try("nobody", s.password, s.full)
		if account != s.want || unknown != s.want {
			t.Fatalf("%s: the account %+v, the unknown name %+v, want %+v for both", s.what, account, unknown, s.want)
		}
	}
}

// The wrong passwords of two spellings of a name count together exactly
// when the database takes them for one name, as lower() folds them in its
// collation, whatever it is: for a name no account bears as for an
// account's. Letters Go folds otherwise than some collations, a final
// sigma or a capital I with a dot, change nothing.
func TestSpellingsOfANameCountTogetherAsTheDatabaseFoldsThem(t *testing.T) {
	t.Parallel()
	pairs := [][2]string{{"ΟΔΥΣΣΕΑΣ", "οδυσσεας"}, {"İlker", "i̇lker"}, {"ÉLODIE", "élodie"}}
	for _, account := range []bool{false, true} {
		store, _ := openGuessed(t)
		address := 0
		try := func(name string) error {
			address++
			_, err := store.AuthenticateFrom(t.Context(), name, "wrong horse", sentFrom(fmt.Sprintf("203.0.113.%d", address), ""))
			return err
		}
		for _, pair := range pairs {
			var same bool
			if err := store.db.QueryRow(t.Context(), "SELECT lower($1) = lower($2)", pair[0], pair[1]).Scan(&same); err != nil {
				t.Fatal(err)
			}
			if account {
				mustCreate(t, store, NewUser{Name: pair[0], Password: "correct horse"})
			}
			for i := range freeGuesses + 1 {
				if err := try(pair[0]); !errors.Is(err, ErrInvalidCredentials) {
					t.Fatalf("%q, wrong password %d: %v", pair[0], i+1, err)
				}
			}
			err := try(pair[1])
			if waited := waits(err) > 0; waited != same || !waited && !errors.Is(err, ErrInvalidCredentials) {
				t.Errorf("an account %t: %q after %q's wrong passwords: %v, want a wait %t, as the database folds them alike: %t",
					account, pair[1], pair[0], err, same, same)
			}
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
