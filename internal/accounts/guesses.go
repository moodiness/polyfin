package accounts

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/moodiness/polyfin/internal/throttle"
)

// The wrong passwords an account takes from anywhere, wherever they come
// from, before it slows the next ones down: after freeGuesses in a row,
// each one has the account wait before the next password is checked,
// firstGuessWait, then twice as long after each further one, at most
// longestGuessWait. The account forgets them guessesForgotten after the
// last one. The blocks of each client (see passwordChecked) and the
// failed attempts of each address (throttle.Failures) still apply: this
// bounds the guesses that many addresses make together at one account,
// where those bound each address's, and it never keeps the owner out for
// longer than longestGuessWait at a time.
const (
	freeGuesses      = 3
	firstGuessWait   = time.Second
	longestGuessWait = time.Minute
	guessesForgotten = 15 * time.Minute
)

func newGuesses() *throttle.Delays {
	return throttle.NewDelays(freeGuesses, firstGuessWait, longestGuessWait, guessesForgotten)
}

// FreeGuesses has the store take free wrong passwords in a row for one
// account, from anywhere, before it slows the next ones down, in place of
// freeGuesses.
func FreeGuesses(free int) Option {
	return func(s *Store) {
		s.guesses = throttle.NewDelays(free, firstGuessWait, longestGuessWait, guessesForgotten)
	}
}

// DelayError refuses a password while the account it was given for waits
// after wrong passwords (see Store.AuthenticateFrom): it was not checked,
// and counts as no wrong password. Wait is how long the account still
// waits.
type DelayError struct {
	Wait time.Duration
}

func (e *DelayError) Error() string {
	return fmt.Sprintf("too many wrong passwords for the account lately: wait %s", e.Wait)
}

// guessKey is the key the wrong passwords given for a name count under:
// a hash of folded, the name trimmed and folded as the database folds
// names (lower), so that a name no account bears waits as an account's
// does, the spellings the database takes for one name together, and a
// long one takes no more room than a short one. Every app counts there,
// whatever device it names: a device's identifier is the app's to tell.
func guessKey(folded string) string {
	sum := sha256.Sum256([]byte(folded))
	return base64.RawStdEncoding.EncodeToString(sum[:16])
}

// RenamesPerHour is how many names a user who is not an administrator
// tries for their own account in an hour (see Store.ReserveRename).
const RenamesPerHour = 5

// ReserveRename counts a rename that user, not an administrator, asks of
// their own account, a free name or a taken one alike, before the name is
// looked at: past RenamesPerHour in an hour, it answers false and how long
// to wait. A taken name tells that an account bears it, a hidden one too,
// so that a member tries no more names than that.
func (s *Store) ReserveRename(user ID) (bool, time.Duration) {
	attempt, wait := s.renames.Reserve("rename " + user.String())
	if attempt == nil {
		return false, wait
	}
	attempt.Fail()
	return true, 0
}

// guess counts a password given for the name folded, as the database folds
// it (see guessKey), which waits while it has had too many wrong ones
// lately: it then answers a *DelayError, before the password is checked.
// The guess counts as a wrong password until it is settled (see
// throttle.Delayed).
func (s *Store) guess(folded string) (*throttle.Delayed, error) {
	guess, wait := s.guesses.Reserve(guessKey(folded), s.now())
	if guess == nil {
		return nil, &DelayError{Wait: wait}
	}
	return guess, nil
}
