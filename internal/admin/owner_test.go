package admin

import (
	"net/http"
	"testing"
)

// A session a Jellyfin token opened stands for the token alone: linking
// the account at the provider, turning two-step sign-in on and changing
// one's own password ask it for the account's password, which no code of
// two-step sign-in replaces. An administrator still sets another user's
// password without their own.
func TestASessionFromATokenAsksForTheOwnersPassword(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 100)
	api.withProvider(nil)
	root := api.createUser("root", true)
	bob := api.createUser("bob", false)
	b := api.browser()
	if status, body := b.exchange(api.jellyfinToken(root)); status != http.StatusOK {
		t.Fatalf("a session from the token: %d %v", status, body)
	}
	if user := b.sessionUser(); user["fromDevice"] != true {
		t.Errorf("the session does not tell it came from a token: %v", user)
	}
	asks := func(what, method, path string, body any, status int, error string) map[string]any {
		t.Helper()
		got, answer, _ := b.call(method, path, body)
		if got != status || (error != "" && answer["error"] != error) {
			t.Fatalf("%s: %d %v, want %d %s", what, got, answer, status, error)
		}
		return answer
	}

	asks("a link without the password", http.MethodPost, "/account/provider/link", nil, http.StatusBadRequest, "password_required")
	asks("a link with a wrong password", http.MethodPost, "/account/provider/link", map[string]string{"password": "wrong horse"},
		http.StatusForbidden, "wrong_password")
	asks("two-step sign-in without the password", http.MethodPost, "/account/two-step/setup", nil, http.StatusBadRequest, "password_required")
	setup := asks("two-step sign-in with the password", http.MethodPost, "/account/two-step/setup", map[string]string{"password": "correct horse"},
		http.StatusOK, "")
	secret, _ := setup["secret"].(string)
	confirmed := asks("two-step sign-in confirmed", http.MethodPost, "/account/two-step/confirm", map[string]string{"code": code(t, secret, 0)},
		http.StatusOK, "")
	recovery := stringList(t, confirmed["recoveryCodes"])
	asks("a link with a recovery code", http.MethodPost, "/account/provider/link", map[string]string{"code": recovery[0]},
		http.StatusBadRequest, "password_required")
	if answer := asks("a link with the password", http.MethodPost, "/account/provider/link", map[string]string{"password": "correct horse"},
		http.StatusOK, ""); answer["address"] == "" {
		t.Errorf("a link with the password: %v", answer)
	}

	asks("another user's password", http.MethodPatch, "/users/"+bob.ID.String(), map[string]string{"password": "battery staple"},
		http.StatusOK, "")
	own := "/users/" + root.ID.String()
	asks("one's own password without the current one", http.MethodPatch, own, map[string]string{"password": "battery staple"},
		http.StatusBadRequest, "password_required")
	asks("one's own password with a wrong one", http.MethodPatch, own,
		map[string]string{"password": "battery staple", "currentPassword": "wrong horse"}, http.StatusForbidden, "wrong_password")
	if ok, err := api.store.CheckPassword(t.Context(), root.ID, "correct horse"); err != nil || !ok {
		t.Fatalf("the password changed without the current one: %v %v", ok, err)
	}
	asks("one's own password with the current one", http.MethodPatch, own,
		map[string]string{"password": "battery staple", "currentPassword": "correct horse"}, http.StatusOK, "")
	if ok, err := api.store.CheckPassword(t.Context(), root.ID, "battery staple"); err != nil || !ok {
		t.Errorf("the password did not change: %v %v", ok, err)
	}
}

// A session opened with the password stands for it: it links the account
// and turns two-step sign-in on without giving it again.
func TestASessionFromThePasswordAsksForNoMore(t *testing.T) {
	t.Parallel()
	api := newTestAPI(t, 100)
	api.withProvider(nil)
	alice := api.signedIn("alice", false)
	if user := alice.sessionUser(); user["fromDevice"] != false {
		t.Errorf("a session from the password tells it came from a token: %v", user)
	}
	alice.startLink()
	turnOnTwoStep(t, alice)
}
