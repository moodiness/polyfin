package playlistimport

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/secrets"
)

const (
	ownPlaylist      = "000000000000000000own1"
	sharedPlaylist   = "0000000000000000shared"
	followedPlaylist = "000000000000000follows"
)

// fakeSpotify is Spotify's sign-in and Web API: it gives a code once the
// user allowed Polyfin, tokens for it once the verifier matches its
// challenge, and lists the user's playlists and their songs, 120 of
// them over three pages in the newer "item" form, and liked songs in the
// older "track" form. Playlists the user does not own give 403.
type fakeSpotify struct {
	mu        sync.Mutex
	challenge string
	refreshed int
	// revoked refuses every refresh token.
	revoked bool
	// refreshTokens are those it gave, the last valid.
	refreshTokens []string
}

func (f *fakeSpotify) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/api/token" {
		_ = r.ParseForm()
		if r.PostForm.Get("client_id") != "app" {
			w.WriteHeader(http.StatusBadRequest)
			answer(w, map[string]string{"error": "invalid_client"})
			return
		}
		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			if r.PostForm.Get("code") != "the-code" || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge ||
				r.PostForm.Get("redirect_uri") != "https://polyfin.example/admin/me/account/spotify" {
				w.WriteHeader(http.StatusBadRequest)
				answer(w, map[string]string{"error": "invalid_grant"})
				return
			}
		case "refresh_token":
			if f.revoked || len(f.refreshTokens) == 0 || r.PostForm.Get("refresh_token") != f.refreshTokens[len(f.refreshTokens)-1] {
				w.WriteHeader(http.StatusBadRequest)
				answer(w, map[string]string{"error": "invalid_grant"})
				return
			}
			f.refreshed++
		}
		token := "refresh-" + strconv.Itoa(len(f.refreshTokens))
		f.refreshTokens = append(f.refreshTokens, token)
		answer(w, map[string]any{"access_token": "access-" + token, "refresh_token": token, "expires_in": 3600})
		return
	}
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer access-") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	track := func(n int) map[string]any {
		return map[string]any{"id": fmt.Sprintf("track%017d", n), "type": "track", "name": "Song " + strconv.Itoa(n), "duration_ms": 200000,
			"artists": []any{map[string]string{"name": "Velmor"}, map[string]string{"name": "Amber Club"}}, "album": map[string]string{"name": "Night Ferry"},
			"external_ids": map[string]string{"isrc": fmt.Sprintf("US-AB1-26-%05d", n)}}
	}
	switch r.URL.Path {
	case "/v1/me":
		answer(w, map[string]string{"id": "velmor", "display_name": "Velmor"})
	case "/v1/me/tracks":
		answer(w, map[string]any{"total": 2, "items": []any{map[string]any{"track": track(1)}, map[string]any{"track": nil}}})
	case "/v1/me/playlists":
		answer(w, map[string]any{"total": 3, "items": []any{
			map[string]any{"id": ownPlaylist, "name": "Mine", "owner": map[string]string{"id": "velmor"}, "items": map[string]int{"total": 120}},
			map[string]any{"id": sharedPlaylist, "name": "Ours", "collaborative": true, "owner": map[string]string{"id": "amber", "display_name": "Amber"},
				"tracks": map[string]int{"total": 3}},
			map[string]any{"id": followedPlaylist, "name": "Theirs", "owner": map[string]string{"id": "amber"}},
		}})
	case "/v1/playlists/" + ownPlaylist + "/items":
		var items []any
		for n := offset; n < min(offset+limit, 120); n++ {
			items = append(items, map[string]any{"item": track(n)})
		}
		if offset == 0 {
			items[1] = map[string]any{"item": map[string]any{"type": "episode", "name": "A talk"}}
		}
		answer(w, map[string]any{"total": 120, "items": items})
	case "/v1/playlists/" + followedPlaylist + "/items":
		w.WriteHeader(http.StatusForbidden)
	default:
		http.NotFound(w, r)
	}
}

// A user connects Spotify with its sign-in and PKCE: the refresh token is
// kept sealed. Their liked songs, own and collaborative playlists are
// listed, those they only follow left out; a playlist's songs are read
// over every page with their ISRC, episodes left out, and a playlist
// Spotify does not give them is refused as private. A token that expires
// is renewed with the refresh token, which Spotify may replace; one it
// refuses asks the user to connect again. Disconnect forgets it.
func TestSpotify(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	fake := &fakeSpotify{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	e.s.spotifyAPIURL, e.s.spotifyAccountsURL = server.URL+"/v1", server.URL
	redirect := "https://polyfin.example/admin/me/account/spotify"

	if _, err := e.s.StartSpotify(e.member.ID, redirect); !errors.Is(err, ErrSpotifyUnavailable) {
		t.Errorf("without an app: %v", err)
	}
	settings := e.users.Settings()
	settings.SpotifyClientID = "app"
	if _, err := e.users.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"http://polyfin.example/admin/me/account/spotify", "https://polyfin.example/elsewhere",
		"https://polyfin.example/admin/me/account/spotify?x=1"} {
		if _, err := e.s.StartSpotify(e.member.ID, bad); !errors.Is(err, ErrInvalidRedirect) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if _, err := e.s.StartSpotify(e.member.ID, "http://127.0.0.1:8096/admin/me/account/spotify"); err != nil {
		t.Errorf("the loopback address: %v", err)
	}
	address, err := e.s.StartSpotify(e.member.ID, redirect)
	if err != nil {
		t.Fatal(err)
	}
	authorize, _ := url.Parse(address)
	query := authorize.Query()
	if authorize.Path != "/authorize" || query.Get("code_challenge_method") != "S256" || query.Get("client_id") != "app" ||
		query.Get("scope") != spotifyScopes || query.Get("redirect_uri") != redirect {
		t.Fatalf("sign-in address %s", address)
	}
	fake.mu.Lock()
	fake.challenge = query.Get("code_challenge")
	fake.mu.Unlock()
	if _, err := e.s.FinishSpotify(ctx, e.other, "the-code", query.Get("state")); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("another user's sign-in finished: %v", err)
	}
	address, _ = e.s.StartSpotify(e.member.ID, redirect)
	authorize, _ = url.Parse(address)
	fake.mu.Lock()
	fake.challenge = authorize.Query().Get("code_challenge")
	fake.mu.Unlock()
	status, err := e.s.FinishSpotify(ctx, e.member, "the-code", authorize.Query().Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	if !status.Connected || status.Account != "Velmor" {
		t.Errorf("status %+v", status)
	}
	var stored string
	if err := e.pool.QueryRow(ctx, "SELECT refresh_token FROM spotify_connections WHERE user_id = $1", e.member.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !secrets.Sealed(stored) || strings.Contains(stored, "refresh-0") {
		t.Errorf("the refresh token is stored as %q", stored)
	}
	if _, err := e.s.FinishSpotify(ctx, e.member, "the-code", authorize.Query().Get("state")); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("a sign-in finished twice: %v", err)
	}
	// A sign-in waits spotifySignInTime for its code, no longer.
	address, _ = e.s.StartSpotify(e.member.ID, redirect)
	late, _ := url.Parse(address)
	fake.mu.Lock()
	fake.challenge = late.Query().Get("code_challenge")
	fake.mu.Unlock()
	e.s.now = func() time.Time { return time.Now().Add(spotifySignInTime) }
	_, err = e.s.FinishSpotify(ctx, e.member, "the-code", late.Query().Get("state"))
	e.s.now = time.Now
	if !errors.Is(err, ErrInvalidCode) {
		t.Errorf("a sign-in finished after %v: %v", spotifySignInTime, err)
	}

	list, err := e.s.SpotifyPlaylists(ctx, e.member.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].Kind != "liked" || list[0].Tracks != 2 || list[1].Ref != ownPlaylist || list[1].Tracks != 120 ||
		list[2].Kind != "collaborative" || list[2].Owner != "Amber" || list[2].Tracks != 3 {
		t.Errorf("playlists %+v", list)
	}
	listing, err := e.s.readSpotify(ctx, e.member.ID, "https://open.spotify.com/playlist/"+ownPlaylist+"?si=x")
	if err != nil {
		t.Fatal(err)
	}
	first := Entry{Key: "spotify:track00000000000000000", Title: "Song 0", Artist: "Velmor, Amber Club", Album: "Night Ferry",
		Duration: 200 * time.Second, ISRC: "USAB12600000"}
	if len(listing.Entries) != 119 || listing.Entries[0] != first || listing.Entries[118].Title != "Song 119" {
		t.Errorf("%d songs, first %+v", len(listing.Entries), listing.Entries[0])
	}
	liked, err := e.s.readSpotify(ctx, e.member.ID, SpotifyLiked)
	if err != nil || len(liked.Entries) != 1 {
		t.Errorf("liked songs %+v %v", liked, err)
	}
	if _, err := e.s.readSpotify(ctx, e.member.ID, "spotify:playlist:"+followedPlaylist); problemOf(err) != ProblemPrivate {
		t.Errorf("a playlist the user only follows: %v", err)
	}
	if _, err := e.s.readSpotify(ctx, e.other.ID, SpotifyLiked); problemOf(err) != ProblemNotConnected {
		t.Errorf("a user without Spotify: %v", err)
	}
	if _, err := e.s.Begin(ctx, e.other, Request{Source: SourceSpotify, Ref: SpotifyLiked}); problemOf(err) != ProblemNotConnected {
		t.Errorf("an import without Spotify: %v", err)
	}

	// The token expires: the refresh token, replaced, is kept sealed.
	e.s.spotify.mu.Lock()
	e.s.spotify.tokens = nil
	e.s.spotify.mu.Unlock()
	if _, err := e.s.readSpotify(ctx, e.member.ID, SpotifyLiked); err != nil {
		t.Fatal(err)
	}
	refresh, sealed, ok, err := e.s.spotifyConnection(ctx, e.member.ID)
	if err != nil || !ok || refresh != "refresh-1" || !secrets.Sealed(sealed) || fake.refreshed != 1 {
		t.Errorf("after a refresh: %q stored %q %v %v, %d refreshes", refresh, sealed, ok, err, fake.refreshed)
	}
	// Two reads at once once the token expired refresh it once, as a
	// refresh token serves once: the connection stands.
	forget := func() {
		e.s.spotify.mu.Lock()
		e.s.spotify.tokens = nil
		e.s.spotify.mu.Unlock()
	}
	forget()
	var reads sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		reads.Add(1)
		go func() {
			defer reads.Done()
			_, errs[i] = e.s.readSpotify(ctx, e.member.ID, SpotifyLiked)
		}()
	}
	reads.Wait()
	fake.mu.Lock()
	refreshed := fake.refreshed
	fake.mu.Unlock()
	if status, _ := e.s.SpotifyStatus(ctx, e.member.ID); errs[0] != nil || errs[1] != nil || refreshed != 2 || status.Problem != "" {
		t.Errorf("two reads at once: %v, %v, %d refreshes, status %+v", errs[0], errs[1], refreshed, status)
	}
	// The app is refused (a wrong Client ID or secret): the user's
	// connection stands.
	forget()
	settings.SpotifyClientID = "another-app"
	if _, err := e.users.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.readSpotify(ctx, e.member.ID, SpotifyLiked); problemOf(err) != ProblemUnreachable {
		t.Errorf("a refused app: %v", err)
	}
	if status, _ := e.s.SpotifyStatus(ctx, e.member.ID); status.Problem != "" {
		t.Errorf("a refused app marks the user's connection: %+v", status)
	}
	settings.SpotifyClientID = "app"
	if _, err := e.users.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	// A token the key does not open must be connected again.
	_, sealed, _, _ = e.s.spotifyConnection(ctx, e.member.ID)
	if _, err := e.pool.Exec(ctx, "UPDATE spotify_connections SET refresh_token = 'enc:v1:damaged' WHERE user_id = $1", e.member.ID); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.s.SpotifyStatus(ctx, e.member.ID); !status.Connected || status.Problem != "reconnect" {
		t.Errorf("an unreadable token: %+v", status)
	}
	if _, err := e.pool.Exec(ctx, "UPDATE spotify_connections SET refresh_token = $2 WHERE user_id = $1", e.member.ID, sealed); err != nil {
		t.Fatal(err)
	}
	// Spotify refuses it: the user connects again.
	e.s.spotify.mu.Lock()
	e.s.spotify.tokens = nil
	e.s.spotify.mu.Unlock()
	fake.mu.Lock()
	fake.revoked = true
	fake.mu.Unlock()
	if _, err := e.s.readSpotify(ctx, e.member.ID, SpotifyLiked); problemOf(err) != ProblemNotConnected {
		t.Errorf("a refused refresh token: %v", err)
	}
	if status, _ := e.s.SpotifyStatus(ctx, e.member.ID); status.Problem != "reconnect" {
		t.Errorf("status %+v", status)
	}
	if err := e.s.DisconnectSpotify(ctx, e.member.ID); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.s.SpotifyStatus(ctx, e.member.ID); status.Connected || !status.Available {
		t.Errorf("disconnected %+v", status)
	}
}

// Spotify's playlists are named by their identifier, address or URI.
func TestSpotifyRefs(t *testing.T) {
	t.Parallel()
	for ref, want := range map[string]string{
		ownPlaylist: ownPlaylist, "spotify:playlist:" + ownPlaylist: ownPlaylist,
		"https://open.spotify.com/playlist/" + ownPlaylist + "?si=abc": ownPlaylist,
		"https://open.spotify.com/intl-fr/playlist/" + ownPlaylist:     ownPlaylist,
		"liked": "liked", "https://elsewhere.example/playlist/" + ownPlaylist: "", "short": "", "../" + ownPlaylist: "",
	} {
		if got := spotifyRef(ref); got != want {
			t.Errorf("%s: %q, want %q", ref, got, want)
		}
	}
}
