package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVerifyChecksTheReleaseServedAfterMigration(t *testing.T) {
	t.Parallel()
	const (
		status = `{"version":"1.0.0","database":"ready","setupRequired":false,"webClient":true}`
		script = "current script"
		rows   = "1|accounts|aa\n"
	)
	files := releaseFiles{[]migration{{1, "accounts", "aa"}}, sha256.Sum256([]byte(script))}
	src := fmt.Sprintf("polyfin.js?v=%x", files.script[:8])
	page := `<script src="` + src + `"></script>`
	for _, tc := range []struct {
		name, rows, status, page, script, want string
	}{
		{"ok", rows, status, page, script, ""},
		{"bad migration", "1|accounts|bb", status, page, script, "checksum"},
		{"previous release", rows, strings.Replace(status, "1.0.0", "0.9.0", 1), page, script, "version"},
		{"setup lost", rows, strings.Replace(status, "false", "true", 1), page, script, "configured"},
		{"database unavailable", rows, strings.Replace(status, "ready", "offline", 1), page, script, "ready"},
		{"proxy page", rows, "private response", page, script, "/admin/api/status"},
		{"previous index", rows, status, `<script src="polyfin.js?v=old"></script>`, script, "does not link"},
		{"previous script", rows, status, page, "private response", "differs"},
		{"redirect", rows, status, page, "", "302"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Errorf("unexpected authenticated request or method %s", r.Method)
				}
				switch r.RequestURI {
				case "/base/admin/api/status":
					fmt.Fprint(w, tc.status)
				case "/base/web/index.html":
					fmt.Fprint(w, tc.page)
				case "/base/web/" + src:
					if tc.script == "" {
						http.Redirect(w, r, "/other", http.StatusFound)
						return
					}
					fmt.Fprint(w, tc.script)
				default:
					t.Errorf("unexpected URL %s", r.RequestURI)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			err := files.verify(t.Context(), newAPI(server.URL+"/base"), "1.0.0", tc.rows)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private response") {
				t.Fatalf("got %v, want an error containing %q without the response body", err, tc.want)
			}
		})
	}
}

func TestVerifyRejectsCredentialsAndInvalidAddresses(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"", "file:///data", "https://", "https://user:secret@host", "http://host/?key=secret", "http://host/#secret"} {
		err := verifyInstalled(t.Context(), address, "dev", "", strings.NewReader(""))
		if err == nil || !strings.Contains(err.Error(), "base URL") || strings.Contains(err.Error(), "secret") {
			t.Errorf("unexpected address error: %v", err)
		}
	}
}

func TestRejectOversizedVerificationInput(t *testing.T) {
	t.Parallel()
	if _, err := readLimited(strings.NewReader(strings.Repeat("x", 4<<20+1))); err == nil {
		t.Fatal("accepted oversized input")
	}
}
