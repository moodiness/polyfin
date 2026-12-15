package playback

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"time"

	"github.com/moodiness/polyfin/internal/basepath"
	"github.com/moodiness/polyfin/internal/cache"
)

// A request a player sends to the source by a redirect may hold a token
// in its address, which a player following a redirect may send on as its
// Referer, as Go's HTTP client sends the address it left. Such a request
// is sent there in two steps (see SendAway): to Polyfin's own /r/{ticket}
// first, an address holding nothing of the request's, which sends the
// player on to the source. The source so sees, as Referer, at most the
// ticket's address, which leads nowhere but to the source itself.
const (
	// hopLife is how long a ticket sends players on: while a player
	// follows the redirects, which it does at once. A player may ask for
	// it more than once, as one that asks HEAD then GET, or tries again.
	hopLife = 30 * time.Second
	// maxHops bounds the tickets kept at once: past them, the oldest go.
	maxHops = 4096
	// HopPath starts the addresses of the tickets, below Polyfin's base
	// path.
	HopPath = "/r/"
)

// newHops returns the store of the tickets players are sent on with.
func newHops() *cache.Cache[string, string] {
	return cache.New[string, string](maxHops, hopLife)
}

// HopWhen has SendAway send a request on through a ticket when hop tells:
// its address holds a token.
func (s *Service) HopWhen(hop func(r *http.Request) bool) {
	s.hopWhen.Store(&hop)
}

// SendAway redirects r to target, an address away from Polyfin: at once,
// or, when r's address holds a token (see HopWhen), through a ticket
// Polyfin answers at HopPath (see ServeHop). Neither redirect has a
// browser send a Referer on.
func (s *Service) SendAway(w http.ResponseWriter, r *http.Request, target string) {
	if hop := s.hopWhen.Load(); hop != nil && (*hop)(r) {
		ticket := make([]byte, 16)
		_, _ = rand.Read(ticket)
		name := base64.RawURLEncoding.EncodeToString(ticket)
		s.hops.Put(name, target)
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, basepath.Of(r)+HopPath+name, http.StatusFound)
		return
	}
	http.Redirect(w, r, target, http.StatusFound)
}

// ServeHop answers the address of a ticket SendAway gave: a redirect to
// the address it holds while it is valid, else 404.
func (s *Service) ServeHop(w http.ResponseWriter, r *http.Request, ticket string) {
	target, ok := s.hops.Get(ticket)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, target, http.StatusFound)
}
