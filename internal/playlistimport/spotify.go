package playlistimport

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/redirect"
	"github.com/moodiness/polyfin/internal/secrets"
)

// Spotify: the playlists of the account a user connects, through the app
// an administrator registered with Spotify (Settings › Tracking). Since
// February 2026, Spotify's Web API gives a playlist's songs only to its
// owner and its collaborators, signed in: a user connects their account
// with Spotify's sign-in (Authorization Code with PKCE), and imports
// their own and collaborative playlists, and their liked songs. Polyfin
// keeps the refresh token, sealed, for the syncs; Disconnect forgets it.
// Its requests are spaced spotifyGap apart, and wait as long as a refusal
// for the rate (429) asks.

const (
	spotifyAPIURL      = "https://api.spotify.com/v1"
	spotifyAccountsURL = "https://accounts.spotify.com"
	spotifyGap         = 200 * time.Millisecond
	// spotifyScopes are what Polyfin asks to read: the user's playlists,
	// private and collaborative included, and their liked songs.
	spotifyScopes = "playlist-read-private playlist-read-collaborative user-library-read"
	// spotifyPage is how many songs or playlists a request asks for, the
	// most Spotify gives.
	spotifyPage = 50
	// spotifySignInTime is how long a sign-in started waits for its code.
	spotifySignInTime = 10 * time.Minute
	// SpotifyLiked is the ref of a user's liked songs.
	SpotifyLiked = "liked"
	// SpotifyReturnPath ends the address Spotify sends the browser back to:
	// the admin app's page that finishes the sign-in.
	SpotifyReturnPath = "/me/account/spotify"
)

// The errors of Spotify's sign-in.
var (
	// ErrSpotifyUnavailable reports a server without a Spotify app.
	ErrSpotifyUnavailable = errors.New("no Spotify app saved")
	// ErrInvalidRedirect reports a return address Spotify refuses: one
	// that is not https, but for the loopback address 127.0.0.1, or that
	// does not end at the admin app's page for it.
	ErrInvalidRedirect = errors.New("invalid return address for Spotify")
	// ErrInvalidCode reports a code no sign-in under way gave, or that
	// Spotify refused.
	ErrInvalidCode = errors.New("invalid or expired Spotify code")
)

// spotifyIDPattern is a Spotify identifier, in its base 62.
var spotifyIDPattern = regexp.MustCompile(`^[0-9A-Za-z]{22}$`)

// spotifyRef is a Spotify playlist's identifier, given as it is, by its
// address or its URI, or SpotifyLiked; empty for anything else.
func spotifyRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == SpotifyLiked {
		return ref
	}
	if rest, ok := strings.CutPrefix(ref, "spotify:playlist:"); ok {
		ref = rest
	} else if u, err := url.Parse(ref); err == nil && u.Host == "open.spotify.com" {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 2 && parts[len(parts)-2] == "playlist" {
			ref = parts[len(parts)-1]
		}
	}
	if !spotifyIDPattern.MatchString(ref) {
		return ""
	}
	return ref
}

// spotifyFlows are the sign-ins under way, by their state, and the access
// tokens of the users connected, by user. refresh is held from reading a
// stored refresh token to storing the one Spotify gives for it, as a
// refresh token may serve once.
type spotifyFlows struct {
	mu      sync.Mutex
	refresh sync.Mutex
	flows   map[string]spotifyFlow
	tokens  map[accounts.ID]spotifyToken
}

type spotifyFlow struct {
	user               accounts.ID
	verifier, redirect string
	expires            time.Time
}

type spotifyToken struct {
	value   string
	expires time.Time
}

// SpotifyStatus is how a user's Spotify connection stands: whether the
// server offers Spotify, the account connected, and whether it must be
// connected again (Problem).
type SpotifyStatus struct {
	Available   bool
	Connected   bool
	Account     string
	ConnectedAt *time.Time
	Problem     string
}

// SpotifyStatus tells how user's Spotify connection stands.
func (s *Service) SpotifyStatus(ctx context.Context, user accounts.ID) (SpotifyStatus, error) {
	status := SpotifyStatus{Available: s.settings().SpotifyAvailable()}
	var at time.Time
	var stored string
	err := s.db.QueryRow(ctx, "SELECT account, connected_at, problem, refresh_token FROM spotify_connections WHERE user_id = $1", user).
		Scan(&status.Account, &at, &status.Problem, &stored)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return status, nil
	case err != nil:
		return SpotifyStatus{}, err
	}
	// A token the server's key no longer opens serves no request.
	if _, err := s.box.Open(stored); errors.Is(err, secrets.ErrUnreadable) {
		status.Problem = "reconnect"
	}
	status.Connected, status.ConnectedAt = true, &at
	return status, nil
}

// validRedirect reports whether Spotify takes redirect as a return
// address: https, or http to the loopback address 127.0.0.1, ending at
// the admin app's page for it.
func validRedirect(redirect string) bool {
	u, err := url.Parse(redirect)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Path, SpotifyReturnPath) {
		return false
	}
	return u.Scheme == "https" && u.Host != "" || u.Scheme == "http" && u.Hostname() == "127.0.0.1"
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// StartSpotify starts user's sign-in to Spotify: it returns the address
// of Spotify's page where they allow Polyfin, which sends their browser
// back to redirect with a code (see FinishSpotify).
func (s *Service) StartSpotify(user accounts.ID, redirect string) (string, error) {
	settings := s.settings()
	if !settings.SpotifyAvailable() {
		return "", ErrSpotifyUnavailable
	}
	if !validRedirect(redirect) {
		return "", ErrInvalidRedirect
	}
	state, verifier := randomToken(24), randomToken(48)
	challenge := sha256.Sum256([]byte(verifier))
	s.spotify.mu.Lock()
	now := s.now()
	for key, flow := range s.spotify.flows {
		if !now.Before(flow.expires) || flow.user == user {
			delete(s.spotify.flows, key)
		}
	}
	s.spotify.flows[state] = spotifyFlow{user: user, verifier: verifier, redirect: redirect, expires: now.Add(spotifySignInTime)}
	s.spotify.mu.Unlock()
	return s.spotifyAccountsURL + "/authorize?" + url.Values{"client_id": {settings.SpotifyClientID}, "response_type": {"code"},
		"redirect_uri": {redirect}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"state": {state}, "scope": {spotifyScopes}}.Encode(), nil
}

// spotifyTokens is what Spotify's token endpoint answers.
type spotifyTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	Error        string `json:"error"`
}

// FinishSpotify connects user's Spotify account with the code and state
// Spotify sent their browser back with, in place of the one connected.
func (s *Service) FinishSpotify(ctx context.Context, user accounts.User, code, state string) (SpotifyStatus, error) {
	s.spotify.mu.Lock()
	flow, ok := s.spotify.flows[state]
	if ok {
		delete(s.spotify.flows, state)
	}
	s.spotify.mu.Unlock()
	if !ok || flow.user != user.ID || !s.now().Before(flow.expires) || code == "" {
		return SpotifyStatus{}, ErrInvalidCode
	}
	t, err := s.spotifyToken(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {flow.redirect},
		"code_verifier": {flow.verifier}})
	if err != nil {
		return SpotifyStatus{}, err
	}
	s.rememberToken(user.ID, t)
	var me struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	}
	if err := s.spotifyGet(ctx, user.ID, s.spotifyAPIURL+"/me", &me); err != nil {
		return SpotifyStatus{}, err
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO spotify_connections (user_id, refresh_token, account, connected_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id) DO UPDATE SET refresh_token = $2, account = $3, connected_at = $4, problem = ''`,
		user.ID, s.box.Seal(t.RefreshToken), cmpOr(me.DisplayName, me.ID), s.now().UTC().Truncate(time.Second)); err != nil {
		return SpotifyStatus{}, err
	}
	s.logger.Info("A user connected Spotify to import playlists", "user_id", user.ID.String())
	return s.SpotifyStatus(ctx, user.ID)
}

// DisconnectSpotify forgets user's Spotify connection and its tokens.
func (s *Service) DisconnectSpotify(ctx context.Context, user accounts.ID) error {
	s.spotify.mu.Lock()
	delete(s.spotify.tokens, user)
	s.spotify.mu.Unlock()
	_, err := s.db.Exec(ctx, "DELETE FROM spotify_connections WHERE user_id = $1", user)
	return err
}

func (s *Service) rememberToken(user accounts.ID, t spotifyTokens) {
	s.spotify.mu.Lock()
	defer s.spotify.mu.Unlock()
	if s.spotify.tokens == nil {
		s.spotify.tokens = map[accounts.ID]spotifyToken{}
	}
	// A minute early, so that a request never carries one expiring.
	s.spotify.tokens[user] = spotifyToken{value: t.AccessToken, expires: s.now().Add(time.Duration(t.ExpiresIn)*time.Second - time.Minute)}
}

// spotifyToken asks Spotify's token endpoint for tokens: with the app's
// secret when one is saved, else as a public client, as PKCE allows.
func (s *Service) spotifyToken(ctx context.Context, form url.Values) (spotifyTokens, error) {
	settings := s.settings()
	form.Set("client_id", settings.SpotifyClientID)
	if err := s.spotifyPace.wait(ctx); err != nil {
		return spotifyTokens{}, err
	}
	ctx, cancel := context.WithTimeout(redirect.SecretBody(ctx), requestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.spotifyAccountsURL+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return spotifyTokens{}, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("User-Agent", s.userAgent)
	if settings.SpotifyClientSecret != "" {
		request.SetBasicAuth(settings.SpotifyClientID, settings.SpotifyClientSecret)
	}
	response, err := s.client.Do(request)
	if err != nil {
		return spotifyTokens{}, failure(ProblemUnreachable, "%w", err)
	}
	defer response.Body.Close()
	var t spotifyTokens
	decodeErr := json.NewDecoder(http.MaxBytesReader(nil, response.Body, maxAnswer)).Decode(&t)
	switch {
	case response.StatusCode == http.StatusBadRequest && t.Error == "invalid_grant":
		return spotifyTokens{}, ErrInvalidCode
	case response.StatusCode == http.StatusBadRequest || response.StatusCode == http.StatusUnauthorized:
		// The app itself refused (a wrong secret): the users' connections
		// stand.
		return spotifyTokens{}, failure(ProblemUnreachable, "Spotify refused the server's app: %s", t.Error)
	case response.StatusCode != http.StatusOK || decodeErr != nil || t.AccessToken == "":
		return spotifyTokens{}, failure(ProblemUnreachable, "Spotify's sign-in answered %d", response.StatusCode)
	}
	return t, nil
}

// spotifyConnection reads user's connection: its refresh token opened,
// and as stored.
func (s *Service) spotifyConnection(ctx context.Context, user accounts.ID) (string, string, bool, error) {
	var stored string
	err := s.db.QueryRow(ctx, "SELECT refresh_token FROM spotify_connections WHERE user_id = $1 AND problem = ''", user).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	refresh, err := s.box.Open(stored)
	if errors.Is(err, secrets.ErrUnreadable) {
		return "", "", false, nil
	}
	return refresh, stored, err == nil, err
}

// keptToken is user's access token while it lasts.
func (s *Service) keptToken(user accounts.ID) (string, bool) {
	s.spotify.mu.Lock()
	defer s.spotify.mu.Unlock()
	kept, ok := s.spotify.tokens[user]
	return kept.value, ok && s.now().Before(kept.expires)
}

// accessToken is a token to read user's Spotify account with: the one
// kept while it lasts, else a new one for the refresh token. A refresh
// token Spotify refuses marks the connection to be made again. One
// refresh runs at a time, and its updates apply only to the connection
// it read, so that one connected again meanwhile stays as it is.
func (s *Service) accessToken(ctx context.Context, user accounts.ID) (string, error) {
	if token, ok := s.keptToken(user); ok {
		return token, nil
	}
	s.spotify.refresh.Lock()
	defer s.spotify.refresh.Unlock()
	if token, ok := s.keptToken(user); ok {
		return token, nil
	}
	refresh, stored, ok, err := s.spotifyConnection(ctx, user)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", failure(ProblemNotConnected, "no Spotify account connected")
	}
	t, err := s.spotifyToken(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
	if errors.Is(err, ErrInvalidCode) {
		if _, err := s.db.Exec(ctx, "UPDATE spotify_connections SET problem = 'reconnect' WHERE user_id = $1 AND refresh_token = $2", user, stored); err != nil {
			return "", err
		}
		return "", failure(ProblemNotConnected, "Spotify refused the connection: it must be made again")
	}
	if err != nil {
		return "", err
	}
	if t.RefreshToken != "" && t.RefreshToken != refresh {
		tag, err := s.db.Exec(ctx, "UPDATE spotify_connections SET refresh_token = $3 WHERE user_id = $1 AND refresh_token = $2",
			user, stored, s.box.Seal(t.RefreshToken))
		if err != nil {
			return "", err
		}
		if tag.RowsAffected() == 0 {
			// Connected again meanwhile: this token serves this request only.
			return t.AccessToken, nil
		}
	}
	s.rememberToken(user, t)
	return t.AccessToken, nil
}

// spotifyGet reads an address of Spotify's API as user.
func (s *Service) spotifyGet(ctx context.Context, user accounts.ID, address string, v any) error {
	token, err := s.accessToken(ctx, user)
	if err != nil {
		return err
	}
	header := http.Header{"Authorization": {"Bearer " + token}}
	return s.fetch(ctx, &s.spotifyPace, address, header, v, nil)
}

// spotifyPlaylist is a playlist as Spotify lists it: its songs counted
// under "items", or "tracks" before February 2026.
type spotifyPlaylist struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Collaborative bool   `json:"collaborative"`
	Owner         struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"owner"`
	Items  *struct{ Total int } `json:"items"`
	Tracks *struct{ Total int } `json:"tracks"`
}

// SpotifyPlaylists lists what user may import from their Spotify account:
// their liked songs, then their own playlists and those they collaborate
// on. Playlists they only follow are left out: Spotify gives their songs
// to their owner alone.
func (s *Service) SpotifyPlaylists(ctx context.Context, user accounts.ID) ([]SourcePlaylist, error) {
	var me struct {
		ID string `json:"id"`
	}
	if err := s.spotifyGet(ctx, user, s.spotifyAPIURL+"/me", &me); err != nil {
		return nil, err
	}
	var liked struct {
		Total int `json:"total"`
	}
	if err := s.spotifyGet(ctx, user, s.spotifyAPIURL+"/me/tracks?limit=1", &liked); err != nil {
		return nil, err
	}
	found := []SourcePlaylist{{Ref: SpotifyLiked, Tracks: liked.Total, Kind: "liked"}}
	for offset := 0; offset < maxSourcePlaylists; offset += spotifyPage {
		var page struct {
			Items []*spotifyPlaylist `json:"items"`
			Total int                `json:"total"`
		}
		address := s.spotifyAPIURL + "/me/playlists?" + url.Values{"limit": {strconv.Itoa(spotifyPage)}, "offset": {strconv.Itoa(offset)}}.Encode()
		if err := s.spotifyGet(ctx, user, address, &page); err != nil {
			return nil, err
		}
		for _, p := range page.Items {
			if p == nil || !spotifyIDPattern.MatchString(p.ID) {
				continue
			}
			kind := "own"
			switch {
			case p.Owner.ID == me.ID:
			case p.Collaborative:
				kind = "collaborative"
			default:
				continue
			}
			tracks := -1
			if p.Items != nil {
				tracks = p.Items.Total
			} else if p.Tracks != nil {
				tracks = p.Tracks.Total
			}
			found = append(found, SourcePlaylist{Ref: p.ID, Name: p.Name, Owner: cmpOr(p.Owner.DisplayName, p.Owner.ID), Tracks: tracks, Kind: kind})
		}
		if len(page.Items) < spotifyPage || offset+spotifyPage >= page.Total {
			break
		}
	}
	return found, nil
}

// spotifyTrack is a song as Spotify gives it.
type spotifyTrack struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Name       string `json:"name"`
	DurationMS int64  `json:"duration_ms"`
	Artists    []struct {
		Name string `json:"name"`
	} `json:"artists"`
	Album struct {
		Name string `json:"name"`
	} `json:"album"`
	ExternalIDs struct {
		ISRC string `json:"isrc"`
	} `json:"external_ids"`
}

// readSpotify reads, as user, a playlist they own or collaborate on, or
// their liked songs: songs keyed by their Spotify identifier, with their
// ISRC. Podcasts' episodes are left out. A playlist Spotify does not give
// them is refused as private.
func (s *Service) readSpotify(ctx context.Context, user accounts.ID, ref string) (Listing, error) {
	ref = spotifyRef(ref)
	if ref == "" {
		return Listing{}, failure(ProblemNotFound, "no Spotify playlist named")
	}
	base := s.spotifyAPIURL + "/playlists/" + ref + "/items?additional_types=track&"
	if ref == SpotifyLiked {
		base = s.spotifyAPIURL + "/me/tracks?"
	}
	var listing Listing
	for offset := 0; ; offset += spotifyPage {
		var page struct {
			Items []struct {
				Item  *spotifyTrack `json:"item"`
				Track *spotifyTrack `json:"track"`
			} `json:"items"`
			Total int `json:"total"`
		}
		address := base + url.Values{"limit": {strconv.Itoa(spotifyPage)}, "offset": {strconv.Itoa(offset)}}.Encode()
		if err := s.spotifyGet(ctx, user, address, &page); err != nil {
			return Listing{}, err
		}
		if page.Total > MaxEntries {
			return Listing{}, ErrTooManyEntries
		}
		for _, item := range page.Items {
			t := item.Item
			if t == nil {
				t = item.Track
			}
			if t == nil || t.Type != "" && t.Type != "track" || strings.TrimSpace(t.Name) == "" {
				continue
			}
			artists := make([]string, len(t.Artists))
			for i, a := range t.Artists {
				artists[i] = a.Name
			}
			e := Entry{Title: strings.TrimSpace(t.Name), Artist: strings.Join(artists, ", "), Album: strings.TrimSpace(t.Album.Name),
				Duration: time.Duration(t.DurationMS) * time.Millisecond, ISRC: normalISRC(t.ExternalIDs.ISRC)}
			if t.ID != "" {
				e.Key = "spotify:" + t.ID
			}
			listing.Entries = append(listing.Entries, e)
		}
		if len(page.Items) < spotifyPage || offset+spotifyPage >= page.Total {
			break
		}
	}
	return listing, nil
}
