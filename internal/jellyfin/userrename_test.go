package jellyfin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/moodiness/polyfin/internal/accounts"
)

// A member renames themselves five times an hour at most, free names and
// taken ones alike, a hidden account's included: the next answers 429,
// before the name is looked at, and the name stays. An administrator
// renames themselves as often as they like.
func TestAMemberRenamesThemselvesFiveTimesAnHour(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, 10)
	s.user("root", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
	s.user("ghost", func(c *accounts.UserChanges) { c.IsHidden = new(true) })
	member := s.user("morgan", nil)
	rename := func(who, device string, want ...int) {
		t.Helper()
		header := app(device, s.signIn(who, device))
		status, body := s.call(http.MethodGet, "/Users/Me", header, nil)
		var me UserDto
		if status != http.StatusOK || json.Unmarshal(body, &me) != nil {
			t.Fatalf("%s: %d %s", who, status, body)
		}
		id := me.Id
		for i, status := range want {
			me.Name = fmt.Sprintf("%s-%d", who, i)
			if status == http.StatusBadRequest {
				me.Name = "ghost"
			}
			if got, body := s.call(http.MethodPost, "/Users/"+id, header, me); got != status {
				t.Errorf("%s's rename %d to %q: %d %s, want %d", who, i+1, me.Name, got, body, status)
			}
		}
	}
	rename("morgan", "laptop", http.StatusNoContent, http.StatusBadRequest, http.StatusNoContent, http.StatusBadRequest, http.StatusNoContent,
		http.StatusTooManyRequests)
	if got, err := s.store.User(t.Context(), member.ID); err != nil || got.Name != "morgan-4" {
		t.Errorf("the member's name: %q, %v", got.Name, err)
	}
	rename("root", "desk", http.StatusNoContent, http.StatusNoContent, http.StatusNoContent, http.StatusNoContent, http.StatusNoContent,
		http.StatusNoContent, http.StatusNoContent)
}

// A member renames their own account, as jellyfin-web's profile page
// does, to the name or the verified email the identity provider gives for
// someone who never signed in through it. The name does not make the
// account that person's: their first sign-in through the provider is
// refused, with accounts created or not, and the member's account is
// neither linked nor given the rights of the provider's administrators,
// even while an administrator's permission to link it waits for the
// member's own email.
func TestAMemberRenamedAsSomeoneIsNotLinkedToThemByTheProvider(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		rename   string
		identity accounts.ProviderIdentity
		allowed  bool
	}{
		{"by the name claim", "dana.admin", accounts.ProviderIdentity{Issuer: "https://idp.example", Subject: "sub-dana",
			Name: "dana.admin", Email: "dana@corp.example", Administrator: true}, false},
		// The name claim names no account: the verified email is tried.
		{"by the verified email", "dana@corp.example", accounts.ProviderIdentity{Issuer: "https://idp.example", Subject: "sub-dana",
			Name: `CORP\dana`, Email: "dana@corp.example", Administrator: true}, false},
		{"by the name claim, a link allowed", "dana.admin", accounts.ProviderIdentity{Issuer: "https://idp.example", Subject: "sub-dana",
			Name: "dana.admin", Email: "dana@corp.example", Administrator: true}, true},
		{"by the name claim alone, a link allowed", "dana.admin", accounts.ProviderIdentity{Issuer: "https://idp.example", Subject: "sub-dana",
			Name: "dana.admin", Administrator: true}, true},
		{"by the verified email, a link allowed", "dana@corp.example", accounts.ProviderIdentity{Issuer: "https://idp.example", Subject: "sub-dana",
			Name: `CORP\dana`, Email: "dana@corp.example", Administrator: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newTestServer(t, 10)
			s.user("root", func(c *accounts.UserChanges) { c.IsAdministrator = new(true) })
			member := s.user("morgan", func(c *accounts.UserChanges) {
				if tc.allowed {
					c.ProviderLinkEmail = new("morgan@corp.example")
				}
			})
			header := app("laptop", s.signIn("morgan", "laptop"))

			status, body := s.call(http.MethodGet, "/Users/Me", header, nil)
			var me UserDto
			if status != http.StatusOK || json.Unmarshal(body, &me) != nil {
				t.Fatalf("me: %d %s", status, body)
			}
			me.Name = tc.rename
			if status, body := s.call(http.MethodPost, "/Users/"+member.ID.String(), header, me); status != http.StatusNoContent {
				t.Fatalf("renaming oneself %q: %d %s", tc.rename, status, body)
			}

			for _, create := range []bool{false, true} {
				user, created, err := s.store.ProviderUser(t.Context(), tc.identity, create)
				if !errors.Is(err, accounts.ErrNoProviderAccount) {
					t.Fatalf("the person's sign-in through the provider, create %v: account %q, created %v, %v; want ErrNoProviderAccount",
						create, user.Name, created, err)
				}
			}
			got, err := s.store.User(t.Context(), member.ID)
			if err != nil || got.Name != tc.rename || got.IsAdministrator || got.ProviderIssuer != "" {
				t.Fatalf("the member's account afterwards: %q, administrator %v, linked at %q, %v", got.Name, got.IsAdministrator, got.ProviderIssuer, err)
			}
			if status, _ := s.call(http.MethodGet, "/Auth/Keys", header, nil); status != http.StatusForbidden {
				t.Errorf("the member lists API keys: %d, want 403", status)
			}
			status, body = s.call(http.MethodPost, "/Users/AuthenticateByName", app("phone", ""),
				map[string]string{"Username": tc.rename, "Pw": "correct horse"})
			var result AuthenticationResult
			if status != http.StatusOK || json.Unmarshal(body, &result) != nil || result.User.Policy.IsAdministrator {
				t.Errorf("the member's password afterwards: %d %s", status, body)
			}
		})
	}
}
