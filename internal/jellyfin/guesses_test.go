package jellyfin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
)

// While an account waits after wrong passwords from anywhere, its sign-ins
// answer 429 with the wait, from every address, the right password
// included, unchecked; they count as no failed attempt of their address,
// whose own limit is ten.
func TestAnAccountThatWaitsAsksEveryAddressToWait(t *testing.T) {
	t.Parallel()
	s := newProbingServer(t, 10, "ffprobe-not-installed", func(options *Options, pool *pgxpool.Pool) {
		var err error
		// The first wrong password has the account wait a second.
		if options.Accounts, err = accounts.Open(t.Context(), pool, accounts.FreeGuesses(0)); err != nil {
			t.Fatal(err)
		}
	})
	s.user("alice", nil)
	signIn := func(address, password string) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"Username": "alice", "Pw": password})
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/Users/AuthenticateByName", bytes.NewReader(body))
		request.RemoteAddr = address
		request.Header.Set("Authorization", app("laptop", ""))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		s.handler.ServeHTTP(recorder, request)
		return recorder
	}
	if answer := signIn("203.0.113.1:50000", "wrong horse"); answer.Code != http.StatusUnauthorized {
		t.Fatalf("a wrong password: %d", answer.Code)
	}
	for i := range 11 {
		answer := signIn("198.51.100.1:50000", "correct horse")
		if answer.Code != http.StatusTooManyRequests || answer.Header().Get("Retry-After") != "1" {
			t.Fatalf("the right password %d from another address: %d, Retry-After %q, want 429 and 1", i+1, answer.Code,
				answer.Header().Get("Retry-After"))
		}
	}
}
