package main

import (
	"crypto/tls"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// The ACME client, which trusts a CA file with a TLS configuration of its
// own, keeps Go's key exchanges: the post-quantum hybrid X25519MLKEM768
// with a server that offers it, and P-384 with a classical server, whose
// key share it sends at once, so that the server asks for no other.
func TestACMEClientPrefersPostQuantumThenP384KeyExchange(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		curves []tls.CurveID
		want   tls.CurveID
	}{
		{"post-quantum server", nil, tls.X25519MLKEM768},
		{"classical server", []tls.CurveID{tls.X25519, tls.CurveP384, tls.CurveP256}, tls.CurveP384},
	} {
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintf(w, "%s, another share asked for %v", r.TLS.CurveID, r.TLS.HelloRetryRequest)
		}))
		server.TLS = &tls.Config{CurvePreferences: c.curves}
		server.StartTLS()
		t.Cleanup(server.Close)
		caFile := filepath.Join(t.TempDir(), "ca.pem")
		if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600); err != nil {
			t.Fatal(err)
		}
		client := acmeClient(caFile, slog.New(slog.DiscardHandler))
		response, err := client.Get(server.URL)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		client.CloseIdleConnections()
		if want := fmt.Sprintf("%s, another share asked for false", c.want); err != nil || string(body) != want {
			t.Errorf("%s: %q, %v, want %q", c.name, body, err, want)
		}
	}
}
