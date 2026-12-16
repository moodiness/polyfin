package media

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
)

// A server Polyfin starts on the loopback interface for FFmpeg and
// ffprobe answers every process of the host, and the addresses of what it
// serves are on their command lines, which every user of the host can
// read. A guarded server answers only the requests that carry its
// credential (see Guard). FFmpeg and ffprobe are given it in their
// environment, which only Polyfin's own user can read: as the password
// of their HTTP proxy, the server itself (see Environ), which they send
// once the server asks for it. Their command lines name no proxy for it
// (see Opens).

// proxyUser is the user name of a guarded server's credential.
const proxyUser = "polyfin"

// guarded holds the credentials of the guarded servers, by their ports.
var guarded = struct {
	sync.Mutex
	credentials map[string]string
}{credentials: map[string]string{}}

// Guard guards the server on the loopback interface listening at addr
// until release is called, with a credential of its own. allowed reports
// whether a request carries it, taken off the request then, and answers
// one that does not with 407 and a Basic challenge, which FFmpeg and
// ffprobe answer with the credential of their proxy (see Environ).
func Guard(addr net.Addr) (allowed func(w http.ResponseWriter, r *http.Request) bool, release func()) {
	_, port, _ := net.SplitHostPort(addr.String())
	var secret [24]byte
	_, _ = rand.Read(secret[:])
	credential := hex.EncodeToString(secret[:])
	guarded.Lock()
	guarded.credentials[port] = credential
	guarded.Unlock()
	want := []byte(proxyUser + ":" + credential)
	allowed = func(w http.ResponseWriter, r *http.Request) bool {
		scheme, encoded, _ := strings.Cut(r.Header.Get("Proxy-Authorization"), " ")
		r.Header.Del("Proxy-Authorization")
		if strings.EqualFold(scheme, "Basic") {
			if got, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded)); err == nil && subtle.ConstantTimeCompare(got, want) == 1 {
				return true
			}
		}
		w.Header().Set("Proxy-Authenticate", `Basic realm="Polyfin"`)
		http.Error(w, http.StatusText(http.StatusProxyAuthRequired), http.StatusProxyAuthRequired)
		return false
	}
	release = func() {
		guarded.Lock()
		defer guarded.Unlock()
		if guarded.credentials[port] == credential {
			delete(guarded.credentials, port)
		}
	}
	return allowed, release
}

// guardedPort returns the port of the server on the loopback interface
// address names, and its credential when it is guarded.
func guardedPort(address string) (port, credential string, ok bool) {
	rest, found := strings.CutPrefix(address, loopback)
	if !found {
		return "", "", false
	}
	port, _, _ = strings.Cut(rest, "/")
	guarded.Lock()
	defer guarded.Unlock()
	credential, ok = guarded.credentials[port]
	return port, credential, ok
}

// Proxy is the HTTP proxy, with its credential, through which the input
// at address on a guarded server is read: the server itself. It is nil
// for another address.
func Proxy(address string) *url.URL {
	port, credential, ok := guardedPort(address)
	if !ok {
		return nil
	}
	return &url.URL{Scheme: "http", User: url.UserPassword(proxyUser, credential), Host: "127.0.0.1:" + port}
}

// Environ is the environment of FFmpeg or ffprobe reading the input at
// address with the options Opens gives: for an address of a guarded
// server, Polyfin's own, with http_proxy naming the server with its
// credential (see Proxy), and no_proxy without its entries for the
// loopback interface, by which FFmpeg would read the server without it
// (see withoutLoopback); its other hosts are read directly, as before.
// It is nil, Polyfin's own environment, for another address.
func Environ(address string) []string {
	proxy := Proxy(address)
	if proxy == nil {
		return nil
	}
	var environ []string
	for _, variable := range os.Environ() {
		// Windows' names are of any case.
		name, value, _ := strings.Cut(variable, "=")
		switch {
		case strings.EqualFold(name, "http_proxy"):
		case strings.EqualFold(name, "no_proxy"):
			if kept := withoutLoopback(value); kept != "" {
				environ = append(environ, name+"="+kept)
			}
		default:
			environ = append(environ, variable)
		}
	}
	return append(environ, "http_proxy="+proxy.String())
}

// withoutLoopback is the list of no_proxy hosts value without those by
// which FFmpeg reads 127.0.0.1 or localhost without its proxy (see
// skipsProxy), "*" among them; the others stay, in their order.
func withoutLoopback(value string) string {
	var kept []string
	for _, entry := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' }) {
		if !skipsProxy(entry, "127.0.0.1") && !skipsProxy(entry, "localhost") {
			kept = append(kept, entry)
		}
	}
	return strings.Join(kept, ",")
}

// skipsProxy reports whether FFmpeg reads host without its proxy for the
// no_proxy entry pattern, as its ff_http_match_no_proxy matches one, in
// any case: "*" is every host; any other pattern, past a leading "*" and
// a leading ".", is the host itself or the end of it after a dot.
func skipsProxy(pattern, host string) bool {
	if pattern == "*" {
		return true
	}
	pattern = strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(pattern, "*"), "."))
	host = strings.ToLower(host)
	return pattern == host || strings.HasSuffix(host, "."+pattern)
}
