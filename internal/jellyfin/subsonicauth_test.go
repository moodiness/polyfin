package jellyfin

import (
	"encoding/hex"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// An app signs in with the user's name and an app password, as it is, in
// hexadecimal, hashed with a salt, or alone as an API key, by GET or by a
// POST form; the answer tells the server, as OpenSubsonic asks. The
// account's own password, a Jellyfin sign-in token, an IPTV app's link
// and a revoked app password sign in no one, each with the code the
// Subsonic API gives it, as do missing or conflicting parameters and
// versions Polyfin does not speak.
func TestSubsonicSignsInWithAppPasswordsOnly(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, false)
	alex, password := s.listener("Alex", "Car", nil)
	jellyfinToken := s.signIn("Alex", "phone")
	s.setting(t, func(settings *accounts.Settings) { settings.IptvPlaylists = true })
	if _, err := s.store.UpdateUser(t.Context(), alex.ID, accounts.UserChanges{IptvPlaylists: new(true)}, nil); err != nil {
		t.Fatal(err)
	}
	_, iptv, err := s.store.CreateAppLink(t.Context(), alex.ID, accounts.AppLinkIPTV, "Box")
	if err != nil {
		t.Fatal(err)
	}
	base := url.Values{"v": {"1.16.1"}, "c": {"Test app"}}
	with := func(pairs ...string) url.Values {
		values := url.Values{}
		for k, v := range base {
			values[k] = v
		}
		for i := 0; i+1 < len(pairs); i += 2 {
			values.Set(pairs[i], pairs[i+1])
		}
		return values
	}
	salt := "c19b2d"
	for _, c := range []struct {
		what   string
		params url.Values
	}{
		{"plain", with("u", "Alex", "p", password)},
		{"the name in another letter case", with("u", "alex", "p", password)},
		{"hexadecimal", with("u", "Alex", "p", "enc:"+hex.EncodeToString([]byte(password)))},
		{"token and salt", with("u", "Alex", "t", tokenOf(password, salt), "s", salt)},
		{"token in capitals", with("u", "Alex", "t", hexUpper(tokenOf(password, salt)), "s", salt)},
		{"API key", with("apiKey", password)},
		{"grouped, in capitals", with("u", "Alex", "p", strings.ToUpper(accounts.GroupedAppPassword(password)))},
		{"with hyphens, as an API key", with("apiKey", strings.ReplaceAll(accounts.GroupedAppPassword(password), " ", "-"))},
		{"token of the grouped form", with("u", "Alex", "t", tokenOf(accounts.GroupedAppPassword(password), salt), "s", salt)},
		{"token of the form in capitals", with("u", "Alex", "t", tokenOf(strings.ToUpper(password), salt), "s", salt)},
	} {
		answer := s.call("ping", c.params)
		if answer.status != http.StatusOK || answer.response["status"] != "ok" {
			t.Errorf("%s: %d %s", c.what, answer.status, answer.body)
			continue
		}
		if answer.response["version"] != subsonicVersion || answer.response["type"] != "polyfin" ||
			answer.response["serverVersion"] != "1.2.3" || answer.response["openSubsonic"] != true {
			t.Errorf("%s: the envelope %v", c.what, answer.response)
		}
	}
	// The same as a POST form, the credentials in the body only.
	form := signedIn("Alex", password)
	form.Set("f", "json")
	if answer := s.request(http.MethodPost, "ping.view", url.Values{}, form); answer.response["status"] != "ok" {
		t.Errorf("a POST form: %d %s", answer.status, answer.body)
	}

	for _, c := range []struct {
		what   string
		method string
		params url.Values
		code   int
	}{
		{"no version", "ping", url.Values{"u": {"Alex"}, "p": {password}}, ssMissing},
		{"a version to come", "ping", with("u", "Alex", "p", password, "v", "1.17.0"), ssServerOld},
		{"another major version", "ping", with("u", "Alex", "p", password, "v", "2.0.0"), ssServerOld},
		{"an old major version", "ping", with("u", "Alex", "p", password, "v", "0.9"), ssClientOld},
		{"no user", "ping", with("p", password), ssMissing},
		{"no password", "ping", with("u", "Alex"), ssMissing},
		{"a token without salt", "ping", with("u", "Alex", "t", tokenOf(password, salt)), ssMissing},
		{"a password and a token", "ping", with("u", "Alex", "p", password, "t", tokenOf(password, salt), "s", salt), ssConflicting},
		{"an API key and a user", "ping", with("apiKey", password, "u", "Alex"), ssConflicting},
		{"a wrong password", "ping", with("u", "Alex", "p", password+"x"), ssWrongSignIn},
		{"another user's name", "ping", with("u", "Sam", "p", password), ssWrongSignIn},
		{"a token of another salt", "ping", with("u", "Alex", "t", tokenOf(password, "other"), "s", salt), ssWrongSignIn},
		{"the account's password", "ping", with("u", "Alex", "p", "correct horse"), ssWrongSignIn},
		{"the account's password hashed", "ping", with("u", "Alex", "t", tokenOf("correct horse", salt), "s", salt), ssWrongSignIn},
		{"a Jellyfin sign-in token as the password", "ping", with("u", "Alex", "p", jellyfinToken), ssWrongSignIn},
		{"a Jellyfin sign-in token as an API key", "ping", with("apiKey", jellyfinToken), ssWrongAPIKey},
		{"an IPTV app's link as an API key", "ping", with("apiKey", iptv), ssWrongAPIKey},
		{"an IPTV app's link as the password", "ping", with("u", "Alex", "p", iptv), ssWrongSignIn},
		{"a wrong API key", "ping", with("apiKey", "nothing"), ssWrongAPIKey},
		{"bad hexadecimal", "ping", with("u", "Alex", "p", "enc:zz"), ssWrongSignIn},
		{"a salt over 64 characters", "ping", with("u", "Alex", "t", tokenOf(password, strings.Repeat("s", 65)), "s", strings.Repeat("s", 65)),
			ssWrongSignIn},
		{"a token that is no MD5", "ping", with("u", "Alex", "t", "abc", "s", salt), ssWrongSignIn},
		{"a password over 128 characters", "ping", with("u", "Alex", "p", strings.Repeat("a", 129)), ssWrongSignIn},
		{"another user", "getUser", with("u", "Alex", "p", password, "username", "Sam"), ssUnauthorized},
		{"an unknown method", "getVideoInfo", with("u", "Alex", "p", password), ssNotFound},
	} {
		answer := s.call(c.method, c.params)
		if answer.response["status"] != "failed" || answer.errorCode() != c.code {
			t.Errorf("%s: %d %s, want code %d", c.what, answer.status, answer.body, c.code)
		}
	}
	if answer := s.call("getVideoInfo", with("u", "Alex", "p", password)); answer.status != http.StatusNotFound {
		t.Errorf("an unknown method's status: %d", answer.status)
	}
	// As XML, an error is the error element.
	root := s.xmlCall("ping", with("u", "Alex", "p", "wrong"))
	if errs := root.children("error"); root.attr("status") != "failed" || len(errs) != 1 || errs[0].attr("code") != "40" || errs[0].attr("message") == "" {
		t.Errorf("an XML error: %+v", root)
	}

	// The account's limits: its hours, and the server's setting off.
	s.handler.now = func() time.Time { return time.Date(2026, 12, 3, 3, 0, 0, 0, time.UTC) }
	if _, err := s.store.UpdateUser(t.Context(), alex.ID, accounts.UserChanges{AccessSchedules: &[]accounts.AccessSchedule{
		{Day: "Everyday", StartHour: 8, EndHour: 20}}}, nil); err != nil {
		t.Fatal(err)
	}
	if answer := s.call("ping", signedIn("Alex", password)); answer.errorCode() != ssUnauthorized {
		t.Errorf("outside the allowed hours: %s", answer.body)
	}
	s.handler.now = time.Now
	if _, err := s.store.UpdateUser(t.Context(), alex.ID, accounts.UserChanges{AccessSchedules: &[]accounts.AccessSchedule{}}, nil); err != nil {
		t.Fatal(err)
	}
	s.setting(t, func(settings *accounts.Settings) { settings.SubsonicApps = false })
	if answer := s.call("ping", signedIn("Alex", password)); answer.errorCode() != ssUnauthorized {
		t.Errorf("with Subsonic apps off: %s", answer.body)
	}
	s.setting(t, func(settings *accounts.Settings) { settings.SubsonicApps = true })
	if answer := s.call("ping", signedIn("Alex", password)); answer.response["status"] != "ok" {
		t.Errorf("with Subsonic apps on again: %s", answer.body)
	}

	// Revoked, an app password signs in no more, in any way.
	links, err := s.store.AppLinks(t.Context(), alex.ID, accounts.AppLinkSubsonic)
	if err != nil || len(links) != 1 {
		t.Fatalf("app passwords: %+v %v", links, err)
	}
	if _, err := s.store.RevokeAppLink(t.Context(), links[0].ID, accounts.AppLinkSubsonic, &alex.ID); err != nil {
		t.Fatal(err)
	}
	if answer := s.call("ping", signedIn("Alex", password)); answer.errorCode() != ssWrongSignIn {
		t.Errorf("a revoked app password: %s", answer.body)
	}
	if answer := s.call("ping", with("apiKey", password)); answer.errorCode() != ssWrongAPIKey {
		t.Errorf("a revoked API key: %s", answer.body)
	}
}

// hexUpper writes hexadecimal digits in capitals.
func hexUpper(text string) string {
	upper := []byte(text)
	for i, c := range upper {
		if c >= 'a' && c <= 'f' {
			upper[i] = c - 'a' + 'A'
		}
	}
	return string(upper)
}

// Wrong app passwords are counted per client: past its failures, a client
// is told to wait, while a valid app password signs in.
func TestSubsonicRefusesAClientPastItsFailures(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 3, false)
	_, password := s.listener("alex", "Car", nil)
	for i := range 3 {
		if answer := s.call("ping", signedIn("alex", "wrong")); answer.status != http.StatusOK || answer.errorCode() != ssWrongSignIn {
			t.Fatalf("failure %d: %d %s", i+1, answer.status, answer.body)
		}
	}
	if answer := s.call("ping", signedIn("alex", "wrong")); answer.status != http.StatusTooManyRequests || answer.errorCode() != ssWrongSignIn {
		t.Errorf("past the failures: %d %s", answer.status, answer.body)
	}
	if answer := s.call("ping", url.Values{"apiKey": {"wrong"}, "v": {"1.16.1"}, "c": {"x"}}); answer.status != http.StatusTooManyRequests {
		t.Errorf("a wrong API key past the failures: %d %s", answer.status, answer.body)
	}
	if answer := s.call("ping", signedIn("alex", password)); answer.status != http.StatusOK || answer.response["status"] != "ok" {
		t.Errorf("a valid app password past the failures: %d %s", answer.status, answer.body)
	}
}

// getOpenSubsonicExtensions answers without a sign-in, as OpenSubsonic
// asks, and no other method does; tokenInfo names the user of an API key.
// Browser apps are answered across origins, a preflight included.
func TestSubsonicAnswersOpenSubsonicAppsAndBrowsers(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, false)
	_, password := s.listener("Alex", "Car", nil)
	extensions := listAt(s.ok("getOpenSubsonicExtensions", url.Values{}), "openSubsonicExtensions")
	if names := fieldOf(extensions, "name"); len(names) == 0 || names[0] != "apiKeyAuthentication" {
		t.Errorf("extensions without a sign-in: %v", extensions)
	}
	if root := s.xmlCall("getOpenSubsonicExtensions.view", url.Values{}); len(root.children("openSubsonicExtensions")) == 0 {
		t.Errorf("extensions as XML without a sign-in: %+v", root)
	}
	if answer := s.call("getLicense", url.Values{"v": {"1.16.1"}}); answer.errorCode() != ssMissing {
		t.Errorf("another method without a sign-in: %s", answer.body)
	}
	if info := object(s.ok("tokenInfo", url.Values{"apiKey": {password}, "v": {"1.16.1"}}), "tokenInfo"); info["username"] != "Alex" {
		t.Errorf("tokenInfo: %v", info)
	}
	if root := s.xmlCall("tokenInfo", url.Values{"apiKey": {password}, "v": {"1.16.1"}}); len(root.children("tokenInfo")) != 1 ||
		root.children("tokenInfo")[0].attr("username") != "Alex" {
		t.Errorf("tokenInfo as XML: %+v", root)
	}

	preflight, err := http.NewRequestWithContext(t.Context(), http.MethodOptions, s.api+"ping.view", nil)
	if err != nil {
		t.Fatal(err)
	}
	preflight.Header.Set("Origin", "https://music.example")
	preflight.Header.Set("Access-Control-Request-Method", "POST")
	preflight.Header.Set("Access-Control-Request-Headers", "content-type")
	response, err := http.DefaultClient.Do(preflight)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent || response.Header.Get("Access-Control-Allow-Origin") != "*" ||
		response.Header.Get("Access-Control-Allow-Methods") != "POST" || response.Header.Get("Access-Control-Allow-Headers") != "content-type" {
		t.Errorf("a preflight: %d %v", response.StatusCode, response.Header)
	}
	ping, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.api+"ping?"+with(signedIn("Alex", password), "f", "json").Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ping.Header.Set("Origin", "https://music.example")
	response, err = http.DefaultClient.Do(ping)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("a request from a page: %d %v", response.StatusCode, response.Header)
	}
}

// A user who may not connect from outside the local network is refused
// from outside it, while another user signs in from there.
func TestSubsonicKeepsToTheLocalNetwork(t *testing.T) {
	t.Parallel()
	s := newSubsonicSuite(t, 100, false)
	_, homePassword := s.listener("home", "Car", func(c *accounts.UserChanges) { c.RemoteAccess = new(false) })
	_, awayPassword := s.listener("away", "Phone", nil)
	api := s.handler.SubsonicAPI()
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = net.JoinHostPort("203.0.113.5", "1234")
		api.ServeHTTP(w, r)
	}))
	t.Cleanup(outside.Close)
	from := subsonicSuite{testServer: s.testServer, t: t, api: outside.URL + "/rest/"}
	if answer := from.call("ping", signedIn("home", homePassword)); answer.errorCode() != ssUnauthorized {
		t.Errorf("from outside the local network: %s", answer.body)
	}
	if answer := from.call("ping", signedIn("away", awayPassword)); answer.response["status"] != "ok" {
		t.Errorf("a user allowed outside: %s", answer.body)
	}
	if answer := s.call("ping", signedIn("home", homePassword)); answer.response["status"] != "ok" {
		t.Errorf("from the local network: %s", answer.body)
	}
}
