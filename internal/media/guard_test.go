package media

import (
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// An input of a guarded server names no proxy on its command line: its
// environment does, the server itself with its credential, whatever
// proxy the server's own names, and keeps the server's no_proxy hosts
// but the loopback interface's. The server asks for the credential and
// takes it off the request. Another server's inputs, and the server's
// once released, are given the options of any other.
//
//nolint:paralleltest // sets http_proxy and no_proxy
func TestAGuardedServerIsTheProxyOfItsEnvironment(t *testing.T) {
	t.Setenv("http_proxy", "http://192.0.2.1:3128")
	t.Setenv("no_proxy", "127.0.0.1,localhost, media.lan .home.arpa")
	listen := func() net.Addr {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { listener.Close() })
		return listener.Addr()
	}
	addr, other := listen(), listen()
	address := "http://" + addr.String() + "/0123abcd.mp3"
	unguarded := "http://" + other.String() + "/0123abcd.mp3"
	allowed, release := Guard(addr)

	options := Opens(address, File)
	if got := option(options, "-http_proxy"); got != "" {
		t.Errorf("the command line names the proxy %q", got)
	}
	if option(options, "-protocol_whitelist") != "http,tcp" || option(options, "-format_whitelist") != oneFile {
		t.Errorf("the options of a guarded server's input = %q, want the loopback interface's but the proxy", options)
	}
	proxy := Proxy(address)
	credential, _ := proxy.User.Password()
	if proxy.Host != addr.String() || len(credential) < 32 || strings.Contains(strings.Join(options, " "), credential) {
		t.Fatalf("the proxy is %v", proxy)
	}
	split := func(environ []string) (proxies, direct []string) {
		for _, variable := range environ {
			name, value, _ := strings.Cut(variable, "=")
			switch {
			case strings.EqualFold(name, "http_proxy"):
				proxies = append(proxies, value)
			case strings.EqualFold(name, "no_proxy"):
				direct = append(direct, value)
			}
		}
		return proxies, direct
	}
	proxies, direct := split(Environ(address))
	if !slices.Equal(proxies, []string{"http://polyfin:" + credential + "@" + addr.String()}) {
		t.Errorf("the environment names the proxies %q", proxies)
	}
	if !slices.Equal(direct, []string{"media.lan,.home.arpa"}) {
		t.Errorf("the environment reads directly %q", direct)
	}
	// A run of several inputs: the guarded server's credential, and the
	// hosts of the other http and https inputs read directly, as before,
	// rather than asked of the server, which would refuse them.
	proxies, direct = split(EnvironOf([]string{"ffmpeg", "-i", "https://subs.example/movie.sup", "-f", "lavfi", "-i", "anullsrc",
		"-i", address, "-i", unguarded}))
	if !slices.Equal(proxies, []string{"http://polyfin:" + credential + "@" + addr.String()}) ||
		!slices.Equal(direct, []string{"media.lan,.home.arpa,subs.example"}) {
		t.Errorf("several inputs: the proxies %q, read directly %q", proxies, direct)
	}
	if environ := EnvironOf([]string{"ffmpeg", "-i", unguarded, "-i", "https://subs.example/movie.sup"}); environ != nil {
		t.Errorf("a run without a guarded server's input is given %q", environ)
	}

	ask := func(authorization string) (bool, *httptest.ResponseRecorder, *http.Request) {
		r := httptest.NewRequest(http.MethodGet, address, nil)
		if authorization != "" {
			r.Header.Set("Proxy-Authorization", authorization)
		}
		w := httptest.NewRecorder()
		return allowed(w, r), w, r
	}
	basic := func(userPassword string) string {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(userPassword))
	}
	for _, authorization := range []string{"", basic("polyfin:" + strings.Repeat("0", len(credential))), basic("other:" + credential),
		"Bearer " + credential, basic(credential)} {
		if ok, w, _ := ask(authorization); ok || w.Code != http.StatusProxyAuthRequired || !strings.HasPrefix(w.Header().Get("Proxy-Authenticate"), "Basic ") {
			t.Errorf("a request with %q: allowed %t, %d %q", authorization, ok, w.Code, w.Header().Get("Proxy-Authenticate"))
		}
	}
	if ok, w, r := ask(basic("polyfin:" + credential)); !ok || w.Code != http.StatusOK || r.Header.Get("Proxy-Authorization") != "" {
		t.Errorf("a request with the credential: allowed %t, %d, kept %q", ok, w.Code, r.Header.Get("Proxy-Authorization"))
	}

	if got := option(Opens(unguarded, File), "-http_proxy"); got != "http://"+other.String() || Proxy(unguarded) != nil || Environ(unguarded) != nil {
		t.Errorf("another server's input is given the proxy %q", got)
	}
	release()
	if got := option(Opens(address, File), "-http_proxy"); got != "http://"+addr.String() || Proxy(address) != nil || Environ(address) != nil {
		t.Errorf("a released server's input is given the proxy %q", got)
	}
}

// A guarded server's input keeps of no_proxy the hosts FFmpeg reads
// directly that are not the loopback interface's, as FFmpeg matches them:
// those by which it would read 127.0.0.1 or localhost without the
// server's credential go, "*" and the ends of those names after a dot
// among them.
func TestAGuardedServerKeepsTheOtherHostsReadDirectly(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]string{
		"":                               "",
		"127.0.0.1":                      "",
		"localhost,127.0.0.1":            "",
		"*":                              "",
		"LocalHost, .localhost *.0.0.1":  "",
		"media.lan":                      "media.lan",
		"127.0.0.1,media.lan,.home.arpa": "media.lan,.home.arpa",
		"localhost 192.168.1.20 ,, nas":  "192.168.1.20,nas",
		// Neither names 127.0.0.1 or localhost as FFmpeg reads them.
		"127.0.0.10,27.0.0.1,127.0.0.0/8,::1,host.localhost.lan": "127.0.0.10,27.0.0.1,127.0.0.0/8,::1,host.localhost.lan",
	} {
		if got := withoutLoopback(value); got != want {
			t.Errorf("withoutLoopback(%q) = %q, want %q", value, got, want)
		}
	}
}
