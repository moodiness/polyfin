// Package quickconnect holds Quick Connect requests: a TV or phone app shows
// a code, a signed-in user approves it, and the app then signs in as that
// user with the secret only it knows. Jellyfin apps show a 6-digit code;
// Silo's apps, which sign a TV in through the same requests (see package
// silo), take an 8-digit one.
package quickconnect

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/moodiness/polyfin/internal/accounts"
)

// Lifetime is how long a request stays usable, approved or not.
const Lifetime = 10 * time.Minute

// maxPending bounds the requests the store holds, whatever their state:
// past it, a new request is refused. Requests from outside the local
// network hold all but localReserve of them, which the local network's
// devices keep whoever floods the store.
const (
	maxPending   = 1000
	localReserve = 100
)

// maxPerClient is how many requests one client address holds at a time,
// whatever their state: past it, its oldest gives way to its new one, so
// that one client cannot take the place of the others' requests. An
// approval no app signed in with yet never gives way.
const maxPerClient = 5

// maxPerNetwork is how many requests one network outside the local one, an
// IPv4 /24 or an IPv6 /48 (see networkOf), holds at a time, whatever their
// state: waiting, decided, canceled or used, each holds its place until it
// expires or gives way to its client's next. Past it, a new request from
// there is refused, and none of the others' gives way.
const maxPerNetwork = 10

// maxApproved is how many approvals one user holds that no app signed in
// with yet (see Request.protected): they never give way to new requests,
// so each counts against the store's room.
const maxApproved = 10

var (
	ErrUnknown = errors.New("unknown or expired Quick Connect request")
	// ErrDecided is a request already approved, denied, withdrawn or used:
	// it is decided once, as Jellyfin refuses to authorize a request twice.
	ErrDecided = errors.New("already decided Quick Connect request")
	// ErrFull refuses a request when the store, or the requester's network,
	// holds as many as it may: the app asks again later.
	ErrFull = errors.New("too many Quick Connect requests waiting")
	// ErrTooManyApproved refuses an approval of a user who holds
	// maxApproved approvals no app signed in with yet.
	ErrTooManyApproved = errors.New("too many Quick Connect approvals waiting for their apps")
)

// Kind is the apps a request comes from, which decides its code and how
// often it signs in.
type Kind int

const (
	// Jellyfin apps show a 6-digit code, and sign in with their secret
	// until the request expires.
	Jellyfin Kind = iota
	// Silo's apps take an 8-digit code, and collect their sign-in once.
	Silo
)

// digits is the length of the code of each kind.
var digits = map[Kind]int{Jellyfin: 6, Silo: 8}

// State is where a request stands.
type State int

const (
	Pending State = iota
	// Approved by a signed-in user, for themselves.
	Approved
	// Denied by a signed-in user.
	Denied
	// Canceled by the app that asked.
	Canceled
	// Collected: one of Silo's apps signed in with it.
	Collected
)

// Why a request was refused, as Polyfin's log names it: one the store
// does not hold, or one whose state a sign-in or an approval does not take
// (see Refusal).
const (
	// RefusedExpired is a secret or code the store does not hold: expired,
	// replaced by a newer request of the device or the address, dropped
	// when Quick Connect was turned off or at a restart, or never given.
	RefusedExpired  = "expired or unknown"
	RefusedPending  = "not approved yet"
	RefusedApproved = "already approved"
	RefusedDenied   = "denied or taken back"
	RefusedCanceled = "canceled by the app"
	RefusedUsed     = "already used"
)

// Refusal names request's state, or its absence when err is set, as a
// refusal: of a sign-in, when the request is not approved, or of an
// approval, when it no longer waits for one.
func Refusal(request Request, err error) string {
	if err != nil {
		return RefusedExpired
	}
	switch request.State {
	case Approved:
		return RefusedApproved
	case Denied:
		return RefusedDenied
	case Canceled:
		return RefusedCanceled
	case Collected:
		return RefusedUsed
	}
	return RefusedPending
}

// Origin is where a request was opened from.
type Origin struct {
	// Address is the client's address, as forwarded.Client tells it.
	Address string
	// Local reports whether that address is on the local network, as
	// forwarded.InLocalNetwork tells it.
	Local bool
	// Site is the web page the request came from, as its Origin header
	// names it, such as https://www.imdb.com, or "null" for a page that
	// hides its address; empty for an app, a browser extension or
	// Polyfin's own pages.
	Site string
}

// Request is a pending or decided sign-in.
type Request struct {
	Kind       Kind
	State      State
	Secret     string
	Code       string
	DeviceID   string
	DeviceName string
	// DevicePlatform is the platform Silo's apps name, as tvos.
	DevicePlatform string
	AppName        string
	AppVersion     string
	CreatedAt      time.Time
	// Origin is where the app asked from. The names above are the app's
	// own words; the address is what the server saw.
	Origin Origin
	// User is set once a signed-in user approved the code.
	User *accounts.ID
	// SignedIn is the device ID that signed in with the request first,
	// the only one that signs in with it again (see Redeem).
	SignedIn string

	// client is the client the request counts toward (see ClientOf), and
	// network the network (see networkOf); order is its rank among the
	// requests opened: the lowest is the oldest.
	client, network string
	order           uint64
}

// protected reports whether the request is an approval no app signed in
// with yet, which never gives way to another request.
func (r *Request) protected() bool {
	return r.State == Approved && r.SignedIn == ""
}

// ExpiresAt is when the request ends, decided or not.
func (r Request) ExpiresAt() time.Time {
	return r.CreatedAt.Add(Lifetime)
}

// Store keeps requests in memory: a restart cancels pending sign-ins, which
// apps then simply start again.
type Store struct {
	now func() time.Time

	mu       sync.Mutex
	bySecret map[string]*Request
	byCode   map[string]*Request
	// opened counts the requests ever opened, which orders them.
	opened uint64
}

func New() *Store {
	return NewAt(time.Now)
}

// NewAt is a store whose requests expire by the clock now.
func NewAt(now func() time.Time) *Store {
	return &Store{now: now, bySecret: map[string]*Request{}, byCode: map[string]*Request{}}
}

// ClientOf is what the requests of one client are counted by: its address,
// or the /64 of an IPv6 address, which one client holds whole. The log of
// refused sign-ins counts its clients by it too.
func ClientOf(address string) string {
	parsed, err := netip.ParseAddr(address)
	if err != nil {
		return address
	}
	parsed = parsed.Unmap().WithZone("")
	if parsed.Is6() {
		if prefix, err := parsed.Prefix(64); err == nil {
			return prefix.String()
		}
	}
	return parsed.String()
}

// networkOf is the network the pending requests of address are counted by
// (see maxPerNetwork): the /24 of an IPv4 address, the /48 of an IPv6 one,
// where one household or one provider's customer is.
func networkOf(address string) string {
	parsed, err := netip.ParseAddr(address)
	if err != nil {
		return address
	}
	parsed = parsed.Unmap().WithZone("")
	bits := 24
	if parsed.Is6() {
		bits = 48
	}
	prefix, _ := parsed.Prefix(bits)
	return prefix.String()
}

// SameClient reports whether two addresses are one client's, as the store
// counts clients. An address not known is no one's.
func SameClient(a, b string) bool {
	return a != "" && b != "" && ClientOf(a) == ClientOf(b)
}

// AttemptKey is the key the codes a user tries are counted by in the
// sign-in throttle, beside their client's address: the Jellyfin API, the
// admin app and Silo's apps look codes up in this one store, and count the
// unknown ones together.
func AttemptKey(user accounts.ID) string {
	return "quick-connect:" + user.String()
}

// SameCode reports whether two codes, as typed, are one code: what an
// approval that names its code twice is checked by.
func SameCode(a, b string) bool {
	code := normalized(a)
	return code != "" && code == normalized(b)
}

// Initiate registers a Jellyfin app's request for the device and app
// described, asked from from.
func (s *Store) Initiate(from Origin, deviceID, deviceName, appName, appVersion string) (Request, error) {
	return s.initiate(Request{Kind: Jellyfin, Origin: from, DeviceID: deviceID, DeviceName: deviceName, AppName: appName, AppVersion: appVersion})
}

// InitiateSilo registers the request of one of Silo's apps.
func (s *Store) InitiateSilo(from Origin, deviceID, deviceName, devicePlatform, appName, appVersion string) (Request, error) {
	return s.initiate(Request{Kind: Silo, Origin: from, DeviceID: deviceID, DeviceName: deviceName, DevicePlatform: devicePlatform,
		AppName: appName, AppVersion: appVersion})
}

// initiate registers a request, and makes room for it first: a device has
// one request, its new one replacing its last; a client address has
// maxPerClient, its oldest giving way, but an approval no app signed in
// with yet. No one else's request gives way: past maxPerNetwork requests
// of a network outside the local one, whatever their state, past the
// requests from outside the local network the store holds, or past
// maxPending, a new request is refused with ErrFull.
func (s *Store) initiate(request Request) (Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	request.client, request.network = ClientOf(request.Origin.Address), networkOf(request.Origin.Address)
	held, network, remote := 0, 0, 0
	for _, other := range s.bySecret {
		if other.client == request.client && request.DeviceID != "" && other.DeviceID == request.DeviceID {
			s.remove(other)
			continue
		}
		if other.client == request.client {
			held++
		}
		if other.network == request.network {
			network++
		}
		if !other.Origin.Local {
			remote++
		}
	}
	for ; held >= maxPerClient; held-- {
		oldest := s.oldest(func(other *Request) bool { return other.client == request.client && !other.protected() })
		if oldest == nil {
			return Request{}, ErrFull
		}
		if oldest.network == request.network {
			network--
		}
		if !oldest.Origin.Local {
			remote--
		}
		s.remove(oldest)
	}
	if !request.Origin.Local && (network >= maxPerNetwork || remote >= maxPending-localReserve) || len(s.bySecret) >= maxPending {
		return Request{}, ErrFull
	}
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	request.Secret = strings.ToUpper(hex.EncodeToString(raw))
	request.CreatedAt = s.now()
	s.opened++
	request.order = s.opened
	length := digits[request.Kind]
	limit := big.NewInt(1)
	for range length {
		limit.Mul(limit, big.NewInt(10))
	}
	for {
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return Request{}, err
		}
		request.Code = fmt.Sprintf("%0*d", length, n.Int64())
		if _, taken := s.byCode[request.Code]; !taken {
			break
		}
	}
	s.bySecret[request.Secret] = &request
	s.byCode[request.Code] = &request
	return request, nil
}

// oldest is the request opened first among those counted, nil for none.
func (s *Store) oldest(counted func(*Request) bool) *Request {
	var first *Request
	for _, request := range s.bySecret {
		if counted(request) && (first == nil || request.order < first.order) {
			first = request
		}
	}
	return first
}

func (s *Store) remove(request *Request) {
	delete(s.bySecret, request.Secret)
	delete(s.byCode, request.Code)
}

// BySecret returns the request an app polls with its secret.
func (s *Store) BySecret(secret string) (Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	request, ok := s.bySecret[strings.ToUpper(secret)]
	if !ok {
		return Request{}, ErrUnknown
	}
	return *request, nil
}

// normalized is a code as typed, without the spaces and dashes that group
// its digits.
func normalized(code string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, code)
}

// ByCode returns the request behind a code, so the approving user can see
// which device asked, and where it stands, before deciding.
func (s *Store) ByCode(code string) (Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	request, ok := s.byCode[normalized(code)]
	if !ok {
		return Request{}, ErrUnknown
	}
	return *request, nil
}

// Authorize approves a pending code for a user, who holds maxApproved
// approvals no app signed in with yet at most (ErrTooManyApproved).
func (s *Store) Authorize(code string, user accounts.ID) error {
	return s.decide(code, func(request *Request) error {
		approved := 0
		for _, other := range s.bySecret {
			if other.protected() && *other.User == user {
				approved++
			}
		}
		if approved >= maxApproved {
			return ErrTooManyApproved
		}
		request.State, request.User = Approved, &user
		return nil
	})
}

// Deny turns a pending code down: its app signs in with nothing.
func (s *Store) Deny(code string) error {
	return s.decide(code, func(request *Request) error {
		request.State = Denied
		return nil
	})
}

func (s *Store) decide(code string, decision func(*Request) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	request, ok := s.byCode[normalized(code)]
	switch {
	case !ok:
		return ErrUnknown
	case request.State != Pending:
		return ErrDecided
	}
	return decision(request)
}

// Redeem returns the approved request the device deviceID signs in with.
// The secret is the credential: the device that asked holds it, and no
// one is shown it; a device ID is the app's own word, sent beside the
// secret, and an app may start a request under one and sign in under
// another, as Jellyfin for Android TV does. So the first device to sign in
// with a request is the one presenting its secret, whatever its device ID,
// and the request keeps that ID. A Jellyfin app's request then stays valid
// until it expires, as in Jellyfin, so that an app retrying after a
// network error is not refused, for that device ID only; the request of
// one of Silo's apps signs in once, as their contract hands tokens over
// once.
func (s *Store) Redeem(secret, deviceID string) (Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	request, ok := s.bySecret[strings.ToUpper(secret)]
	if !ok || request.State != Approved || request.SignedIn != "" && request.SignedIn != deviceID {
		return Request{}, ErrUnknown
	}
	request.SignedIn = deviceID
	if request.Kind == Silo {
		request.State = Collected
	}
	return *request, nil
}

// Cancel withdraws the request of an app that no longer waits for it, so
// that its code can no longer be approved, nor its approval used. A request
// already denied or used stays as it is. It returns the request's state.
func (s *Store) Cancel(secret string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	request, ok := s.bySecret[strings.ToUpper(secret)]
	if !ok {
		return 0, ErrUnknown
	}
	if request.State == Pending || request.State == Approved {
		request.State = Canceled
	}
	return request.State, nil
}

// Withdraw takes back every approval a user gave, used or not, when their
// account is signed out everywhere: an approval given before does not
// sign a device in after. The requests stand as denied, so that their
// apps are told, and no one approves them again.
func (s *Store) Withdraw(user accounts.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, request := range s.bySecret {
		if request.State == Approved && *request.User == user {
			request.State, request.User = Denied, nil
		}
	}
}

// Clear cancels every request, when Quick Connect is turned off.
func (s *Store) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.bySecret)
	clear(s.byCode)
}

func (s *Store) expire() {
	now := s.now()
	for _, request := range s.bySecret {
		if !now.Before(request.ExpiresAt()) {
			s.remove(request)
		}
	}
}
