package accounts

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/argon2"
)

// Argon2id parameters from the OWASP password storage recommendations:
// 19 MiB of memory, two passes, one lane.
const (
	argonMemory  = 19 * 1024
	argonTime    = 2
	argonThreads = 1
	argonKeyLen  = 32
	argonSaltLen = 16
)

// passwordCost is the cost of the hashes made: OWASP's, except in the
// test binaries that lower it (see LowerPasswordCostForTests). A hash
// records its own, which verifyPassword reads.
var passwordCost = argonCost{memory: argonMemory, time: argonTime, threads: argonThreads}

// argonCost is the cost of an Argon2id hash: its memory in KiB, its
// passes and its lanes.
type argonCost struct {
	memory, time uint32
	threads      uint8
}

// LowerPasswordCostForTests hashes the passwords of this test binary at a
// small fraction of OWASP's cost: every test user and every sign-in hashes
// one, and a hash at the server's cost takes a quarter of a second under
// the race detector. Called from a TestMain, before any test runs. The
// hashes made then still verify as the server's do, since each records
// its cost. It panics outside a test binary: the server always hashes at
// OWASP's cost.
func LowerPasswordCostForTests() {
	if !testing.Testing() {
		panic("accounts: LowerPasswordCostForTests called outside a test binary")
	}
	passwordCost = argonCost{memory: 64, time: 1, threads: 1}
	unknownUserHash = serverHash("polyfin-unknown-user")
}

// Each Argon2id hash under way in the process, made or verified, keeps a
// processor busy and holds its memory, 19 MiB at the server's cost, until
// it ends: hashing runs one for each two of the processors Go runs on, two
// at least. The others wait their turn in a lane: a client's for its
// sign-ins (see clientLane), a user's for the passwords and secrets a
// signed-in user gives or is given (see userLane), or the server's own.
// The lanes with hashes waiting take turns, one hash each, so that many
// waiting in one lane delay another's by one hash a turn, not by all of
// them. A lane holds hashesPerLane under way and waiting at most, the
// server's aside: past them, a hash is refused with
// ErrTooManyPasswordChecks. A hash waiting leaves its lane once its
// request ends.
var hashing = newHashQueue(max(2, runtime.GOMAXPROCS(0)/2))

// hashesPerLane bounds the hashes of a lane under way and waiting.
const hashesPerLane = 4

// ErrTooManyPasswordChecks refuses a password, or a secret such as a PIN,
// to check or to hash for a client or a user that has hashesPerLane under
// way or waiting already.
var ErrTooManyPasswordChecks = errors.New("too many passwords being checked")

// hashLane is the lane a hash waits its turn in (see hashing).
type hashLane string

// serverLane is the server's own lane, which refuses no hash: the
// accounts that administrators, invites and identity providers make, and
// the hashes the server makes for itself. Invites and providers make
// theirs one at a time, under their lock.
const serverLane hashLane = ""

// clientLane is the lane of the sign-ins sent from address: the address,
// an IPv6 one by its /48, the network a site is given, so that a site's
// addresses share one lane. An address that does not read as one is a
// lane as it is written.
func clientLane(address string) hashLane {
	parsed, err := netip.ParseAddr(address)
	if err != nil {
		return hashLane("client " + address)
	}
	parsed = parsed.Unmap().WithZone("")
	if parsed.Is6() {
		return hashLane("client " + netip.PrefixFrom(parsed, 48).Masked().String())
	}
	return hashLane("client " + parsed.String())
}

// userLane is the lane of the passwords and secrets user gives, or is
// given, once signed in.
func userLane(user ID) hashLane {
	return hashLane("user " + user.String())
}

// hashQueue gives the hashes their turns (see hashing).
type hashQueue struct {
	mu sync.Mutex
	// free counts the turns no hash holds: none while hashes wait.
	free  int
	lanes map[hashLane]*hashLaneState
	// turns are the lanes with hashes waiting, in the order of their next
	// turns.
	turns []hashLane
}

// hashLaneState is a lane with hashes under way or waiting.
type hashLaneState struct {
	// held counts its hashes under way and waiting.
	held int
	// waiting are its hashes waiting, oldest first, each closed once its
	// turn comes.
	waiting []chan struct{}
}

func newHashQueue(turns int) *hashQueue {
	return &hashQueue{free: turns, lanes: map[hashLane]*hashLaneState{}}
}

// take waits for the turn of a hash in lane, until ctx ends. A hash that
// takes its turn ends with done.
func (q *hashQueue) take(ctx context.Context, lane hashLane) error {
	turn, err := q.enter(lane)
	if err != nil || turn == nil {
		return err
	}
	select {
	case <-turn:
		return nil
	case <-ctx.Done():
		q.leave(lane, turn)
		return ctx.Err()
	}
}

// enter enters a hash in lane, and returns the channel closed once its
// turn comes, nil when it takes one at once.
func (q *hashQueue) enter(lane hashLane) (chan struct{}, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	l := q.lanes[lane]
	if l == nil {
		l = &hashLaneState{}
		q.lanes[lane] = l
	}
	if lane != serverLane && l.held >= hashesPerLane {
		return nil, ErrTooManyPasswordChecks
	}
	l.held++
	if q.free > 0 {
		q.free--
		return nil, nil
	}
	turn := make(chan struct{})
	if len(l.waiting) == 0 {
		q.turns = append(q.turns, lane)
	}
	l.waiting = append(l.waiting, turn)
	return turn, nil
}

// leave takes a hash whose request ended out of lane: waiting, it waits no
// more; its turn come meanwhile, it gives the turn on.
func (q *hashQueue) leave(lane hashLane, turn chan struct{}) {
	q.mu.Lock()
	l := q.lanes[lane]
	i := slices.Index(l.waiting, turn)
	if i < 0 {
		q.mu.Unlock()
		q.done(lane)
		return
	}
	l.waiting = slices.Delete(l.waiting, i, i+1)
	if len(l.waiting) == 0 {
		q.turns = slices.DeleteFunc(q.turns, func(waiting hashLane) bool { return waiting == lane })
	}
	q.release(lane, l)
	q.mu.Unlock()
}

// done ends a hash of lane that took its turn, and gives the turn to the
// next lane's hash waiting.
func (q *hashQueue) done(lane hashLane) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.release(lane, q.lanes[lane])
	if len(q.turns) == 0 {
		q.free++
		return
	}
	next := q.turns[0]
	q.turns = slices.Delete(q.turns, 0, 1)
	l := q.lanes[next]
	turn := l.waiting[0]
	l.waiting = slices.Delete(l.waiting, 0, 1)
	if len(l.waiting) > 0 {
		q.turns = append(q.turns, next)
	}
	close(turn)
}

// release counts a hash of lane out. The caller holds q.mu.
func (q *hashQueue) release(lane hashLane, l *hashLaneState) {
	if l.held--; l.held == 0 {
		delete(q.lanes, lane)
	}
}

// argonKey is argon2.IDKey, which a test replaces to count the hashes
// under way.
var argonKey = argon2.IDKey

// hashInTurn is argon2.IDKey, once its turn comes in lane (see hashing).
func hashInTurn(ctx context.Context, lane hashLane, password, salt []byte, passes, memory uint32, threads uint8, keyLen uint32) ([]byte, error) {
	if err := hashing.take(ctx, lane); err != nil {
		return nil, err
	}
	defer hashing.done(lane)
	return argonKey(password, salt, passes, memory, threads, keyLen), nil
}

var errMalformedHash = errors.New("malformed password hash")

// hashPassword returns a PHC-formatted Argon2id hash, at passwordCost,
// made in its turn in lane.
func hashPassword(ctx context.Context, lane hashLane, password string) (string, error) {
	return hashAt(ctx, lane, passwordCost, password)
}

// serverHash is hashPassword in the server's own lane, which refuses no
// hash, for a hash no request waits for.
func serverHash(password string) string {
	hash, _ := hashPassword(context.Background(), serverLane, password)
	return hash
}

// hashAt returns a PHC-formatted Argon2id hash of password at cost, made
// in its turn in lane.
func hashAt(ctx context.Context, lane hashLane, cost argonCost, password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	_, _ = rand.Read(salt)
	key, err := hashInTurn(ctx, lane, []byte(password), salt, cost.time, cost.memory, cost.threads, argonKeyLen)
	if err != nil {
		return "", err
	}
	encode := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, cost.memory, cost.time, cost.threads, encode(salt), encode(key)), nil
}

// verifyPassword checks password against a hash produced by hashPassword,
// honoring the parameters recorded in the hash, in its turn in lane.
func verifyPassword(ctx context.Context, lane hashLane, password, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errMalformedHash
	}
	var version int
	var memory, passes uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errMalformedHash
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &passes, &threads); err != nil {
		return false, errMalformedHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, errMalformedHash
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false, errMalformedHash
	}
	got, err := hashInTurn(ctx, lane, []byte(password), salt, passes, memory, threads, uint32(len(want)))
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// HashSecret returns a hash of secret as a password's (see hashPassword),
// for a secret of user's that Polyfin checks without keeping it, such as
// the PIN of their Moonfin profile. It is made in the user's turn, and
// refused with ErrTooManyPasswordChecks as their passwords are.
func HashSecret(ctx context.Context, user ID, secret string) (string, error) {
	return hashPassword(ctx, userLane(user), secret)
}

// VerifySecret checks secret against a hash HashSecret made for user, in
// the user's turn.
func VerifySecret(ctx context.Context, user ID, secret, encoded string) (bool, error) {
	return verifyPassword(ctx, userLane(user), secret, encoded)
}

// unknownUserHash is verified when a name matches no account, so a failed
// sign-in takes as long whether or not the account exists.
var unknownUserHash = serverHash("polyfin-unknown-user")
