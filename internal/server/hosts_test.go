package server

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// The server answers to IP addresses, localhost, the names of the local
// network and the names of its settings, and to no other name: a name
// a page points at its address after it opened, DNS rebinding, is refused.
func TestTheServerAnswersToItsOwnNamesOnly(t *testing.T) {
	t.Parallel()
	names := []string{"media.example.org", "*.ts.net", "*.home"}
	for _, host := range []string{
		"", "192.168.1.10", "192.168.1.10:8096", "[::1]:8096", "[2001:db8::1]", "localhost:8096", "LOCALHOST", "localhost.",
		"nas", "nas:8096", "polyfin.local", "nas.lan.", "box.home.arpa", "host.internal", "app.localhost",
		"media.example.org", "Media.Example.org:443", "nas.tail1234.ts.net", "a.b.ts.net", "nas.home",
	} {
		if !answered(host, names) {
			t.Errorf("%q is refused", host)
		}
	}
	for _, host := range []string{
		"rebind.example.com", "rebind.example.com:8096", "ts.net", "example.org", "media.example.org.attacker.example",
		"192.168.1.10.nip.io", "polyfin.local.attacker.example", "1.2.3.4.5",
	} {
		if answered(host, names) {
			t.Errorf("%q is answered", host)
		}
	}
}

// A request for a name the server does not answer to gets 403 and a page
// that names it, in the server's language, and never reaches a route; the
// name is logged once an hour.
func TestARefusedNameIsNamedAndLoggedOnce(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	reached := 0
	h := New(Options{
		Database: database{},
		Admin:    fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Polyfin</title>")}},
		AdminAPI: owner("admin api"),
		Jellyfin: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			reached++
			_, _ = io.WriteString(w, "jellyfin")
		}),
		HostNames: func() []string { return []string{"media.example.org"} },
		Language:  func() string { return "fr" },
		Logger:    slog.New(slog.NewTextHandler(&log, nil)),
	})
	ask := func(host string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/System/Info/Public", nil)
		request.Host = host
		recorder := httptest.NewRecorder()
		h.ServeHTTP(recorder, request)
		return recorder
	}
	for range 3 {
		answer := ask("rebind.example.com:8096")
		if answer.Code != http.StatusForbidden || !strings.Contains(answer.Body.String(), "rebind.example.com") ||
			!strings.Contains(answer.Body.String(), "Autres noms du serveur") {
			t.Fatalf("a refused name: %d %q", answer.Code, answer.Body.String())
		}
	}
	if reached != 0 {
		t.Errorf("a refused name reached a route %d times", reached)
	}
	if n := strings.Count(log.String(), "host=rebind.example.com"); n != 1 {
		t.Errorf("the refused name was logged %d times:\n%s", n, log.String())
	}
	if answer := ask("media.example.org"); answer.Code != http.StatusOK || answer.Body.String() != "jellyfin" || reached != 1 {
		t.Errorf("a name of the settings: %d %q", answer.Code, answer.Body.String())
	}
}
