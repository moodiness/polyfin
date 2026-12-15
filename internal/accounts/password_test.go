package accounts

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

// state tells the turns no hash holds, the hashes waiting and the lanes
// with hashes under way or waiting.
func (q *hashQueue) state() (free, waiting, lanes int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, l := range q.lanes {
		waiting += len(l.waiting)
	}
	return q.free, waiting, len(q.lanes)
}

// At most as many password hashes run at once as there are turns,
// whatever asks for them: sign-ins of an unknown name, sign-ins of a
// known one and password changes, more of each than there are turns, are
// in flight together, each sign-in from a client of its own, and the
// hashes under way are counted where Argon2id runs. The others wait for a
// turn, every one of them ends, and the right passwords sign in, the new
// ones after a change.
//
//nolint:paralleltest // replaces the package's Argon2id, which every test hashes with
func TestPasswordHashesAtOnceAreBounded(t *testing.T) {
	store := newStore(t)
	ctx := t.Context()
	bound, _, _ := hashing.state()
	if bound < 2 {
		t.Fatalf("%d password hashes at once, want two at least", bound)
	}
	each := bound + 1
	mustCreate(t, store, NewUser{Name: "known", Password: "correct horse"})
	changing := make([]User, each)
	for i := range changing {
		changing[i] = mustCreate(t, store, NewUser{Name: fmt.Sprintf("changing-%d", i), Password: "correct horse"})
	}

	// Each hash is counted from its start to its end. Until the test lets
	// the hashes go, each tells that it started, and is held there.
	checks := 3 * each
	var mu sync.Mutex
	running, peak := 0, 0
	started := make(chan struct{}, checks)
	release := make(chan struct{})
	hash := argonKey
	argonKey = func(password, salt []byte, passes, memory uint32, threads uint8, keyLen uint32) []byte {
		mu.Lock()
		running++
		peak = max(peak, running)
		mu.Unlock()
		defer func() {
			mu.Lock()
			running--
			mu.Unlock()
		}()
		select {
		case started <- struct{}{}:
			<-release
		case <-release:
		}
		return hash(password, salt, passes, memory, threads, keyLen)
	}
	t.Cleanup(func() { argonKey = hash })

	var wg sync.WaitGroup
	for i := range each {
		wg.Go(func() {
			from := DeviceInfo{RemoteAddress: fmt.Sprintf("192.0.2.%d", i)}
			if _, err := store.AuthenticateFrom(ctx, "nobody-here", "a guess", from); !errors.Is(err, ErrInvalidCredentials) {
				t.Errorf("sign-in of an unknown name: %v", err)
			}
		})
		wg.Go(func() {
			from := DeviceInfo{RemoteAddress: fmt.Sprintf("198.51.100.%d", i)}
			if user, err := store.AuthenticateFrom(ctx, "known", "correct horse", from); err != nil || user.Name != "known" {
				t.Errorf("sign-in with the right password: %q, %v", user.Name, err)
			}
		})
		wg.Go(func() {
			if err := store.ChangePassword(ctx, changing[i].ID, "correct horse", "battery staple", nil); err != nil {
				t.Errorf("password change %d: %v", i, err)
			}
		})
	}
	for range bound {
		<-started
	}
	// The hashes under way hold every turn, so the other checks wait for
	// one. Were a turn left, nothing would hold them: the test waits for
	// their hashes to start too, and the count below tells.
	if free, _, _ := hashing.state(); free > 0 {
		for range checks - bound {
			<-started
		}
	}
	close(release)
	wg.Wait()

	mu.Lock()
	atOnce, left := peak, running
	mu.Unlock()
	if atOnce != bound {
		t.Errorf("%d password hashes ran at once, want %d: one for each turn, the others waiting", atOnce, bound)
	}
	if free, waiting, lanes := hashing.state(); left != 0 || free != bound || waiting != 0 || lanes != 0 {
		t.Errorf("after the checks: %d hashes under way, %d turns free of %d, %d waiting in %d lanes, want none", left, free, bound, waiting, lanes)
	}
	if _, err := store.Authenticate(ctx, "known", "correct horse"); err != nil {
		t.Errorf("the right password after the checks: %v", err)
	}
	for _, user := range changing {
		if _, err := store.Authenticate(ctx, user.Name, "battery staple"); err != nil {
			t.Errorf("%s: the new password: %v", user.Name, err)
		}
		if _, err := store.Authenticate(ctx, user.Name, "correct horse"); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%s: the old password: %v", user.Name, err)
		}
	}
}

// The lanes with hashes waiting take turns, one hash each: a client with
// many waiting delays another's by one hash, however many it has, and its
// own take their turns in order.
func TestPasswordHashesTakeTurnsByLane(t *testing.T) {
	t.Parallel()
	q := newHashQueue(1)
	if turn, err := q.enter("client a"); err != nil || turn != nil {
		t.Fatalf("the first hash: %v, want it under way at once", err)
	}
	enter := func(lane hashLane) chan struct{} {
		t.Helper()
		turn, err := q.enter(lane)
		if err != nil || turn == nil {
			t.Fatalf("a hash of %s: %v, want it waiting", lane, err)
		}
		return turn
	}
	flood := []chan struct{}{enter("client flood"), enter("client flood"), enter("client flood")}
	other := enter("client b")
	waiting := []chan struct{}{flood[0], flood[1], flood[2], other}
	came := map[chan struct{}]bool{}
	for i, step := range []struct {
		ends hashLane
		next chan struct{}
	}{{"client a", flood[0]}, {"client flood", other}, {"client b", flood[1]}, {"client flood", flood[2]}} {
		q.done(step.ends)
		came[step.next] = true
		for j, turn := range waiting {
			select {
			case <-turn:
				if !came[turn] {
					t.Fatalf("after %d hashes ended, waiting hash %d took its turn too early", i+1, j)
				}
			default:
				if came[turn] {
					t.Fatalf("after %d hashes ended, waiting hash %d still waits", i+1, j)
				}
			}
		}
	}
	q.done("client flood")
	if free, waiting, lanes := q.state(); free != 1 || waiting != 0 || lanes != 0 {
		t.Errorf("after every hash: %d turns free, %d waiting in %d lanes, want 1 and none", free, waiting, lanes)
	}
}

// A client has hashesPerLane hashes under way and waiting at most, IPv6
// addresses counting by their /48, and so has a user: the next is
// refused, theirs alone. The server's own lane refuses none.
func TestALaneHoldsABoundedNumberOfHashes(t *testing.T) {
	t.Parallel()
	q := newHashQueue(1)
	enter := func(lane hashLane) error {
		_, err := q.enter(lane)
		return err
	}
	for i := range hashesPerLane {
		if err := enter(clientLane("203.0.113.7")); err != nil {
			t.Fatalf("an address's hash %d: %v", i, err)
		}
		if err := enter(clientLane(fmt.Sprintf("2001:db8:1:%x::1", i))); err != nil {
			t.Fatalf("a /48's hash %d: %v", i, err)
		}
		if err := enter(userLane(ID{1})); err != nil {
			t.Fatalf("a user's hash %d: %v", i, err)
		}
	}
	for _, lane := range []hashLane{clientLane("::ffff:203.0.113.7"), clientLane("2001:db8:1:ffff::9"), userLane(ID{1})} {
		if err := enter(lane); !errors.Is(err, ErrTooManyPasswordChecks) {
			t.Errorf("one more hash of %s: %v, want it refused", lane, err)
		}
	}
	for _, lane := range []hashLane{clientLane("203.0.113.8"), clientLane("2001:db8:2::1"), userLane(ID{2})} {
		if err := enter(lane); err != nil {
			t.Errorf("a hash of %s: %v", lane, err)
		}
	}
	for i := range 3 * hashesPerLane {
		if err := enter(serverLane); err != nil {
			t.Fatalf("the server's hash %d: %v", i, err)
		}
	}
}

// A hash whose request ends while it waits leaves its lane at once, and
// one whose turn came as its request ended gives the turn on.
func TestAPasswordCheckWhoseRequestEndsLeavesItsTurn(t *testing.T) {
	t.Parallel()
	q := newHashQueue(1)
	if err := q.take(t.Context(), "client a"); err != nil {
		t.Fatal(err)
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	for range 2 * hashesPerLane {
		if err := q.take(ended, "client b"); !errors.Is(err, context.Canceled) {
			t.Fatalf("a hash whose request ended: %v", err)
		}
	}
	if free, waiting, lanes := q.state(); free != 0 || waiting != 0 || lanes != 1 {
		t.Fatalf("after the ended requests: %d turns free, %d waiting in %d lanes, want the first hash alone", free, waiting, lanes)
	}
	turn, _ := q.enter("client b")
	next, _ := q.enter("client c")
	q.done("client a")
	<-turn
	q.leave("client b", turn)
	select {
	case <-next:
	default:
		t.Fatal("the turn given up did not go on")
	}
	q.done("client c")
	if free, waiting, lanes := q.state(); free != 1 || waiting != 0 || lanes != 0 {
		t.Errorf("after every hash: %d turns free, %d waiting in %d lanes, want 1 and none", free, waiting, lanes)
	}
}
