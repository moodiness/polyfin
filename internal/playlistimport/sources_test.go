package playlistimport

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
)

// sourceService is a service that reads sources only, at the addresses of
// fake servers, with settings.
func sourceService(t *testing.T, settings accounts.Settings, base string) *Service {
	t.Helper()
	s := &Service{settings: func() accounts.Settings { return settings }, client: newClient(), userAgent: "Polyfin/test", now: time.Now,
		logger: slog.New(slog.DiscardHandler), listenBrainzURL: base, lastFMURL: base + "/2.0/", spotifyAPIURL: base + "/v1",
		spotifyAccountsURL: base}
	for _, p := range []*pace{&s.listenBrainzPace, &s.lastFMPace, &s.spotifyPace} {
		p.now = s.now
	}
	return s
}

func answer(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

const (
	playlistMBID  = "0f0c2d6e-0000-4000-8000-000000000001"
	privateMBID   = "0f0c2d6e-0000-4000-8000-000000000002"
	recordingMBID = "0f0c2d6e-0000-4000-8000-0000000000aa"
)

// fakeListenBrainz serves a user's playlists, 150 of them over two pages
// and one made for them, one public playlist, and one private.
type fakeListenBrainz struct {
	mu       sync.Mutex
	requests []string
	// limited answers the first request telling that none remain for a
	// second.
	limited bool
}

func (f *fakeListenBrainz) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r.URL.Path)
	first := len(f.requests) == 1
	f.mu.Unlock()
	if f.limited && first {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset-In", "1")
	}
	if r.Header.Get("User-Agent") == "" {
		http.Error(w, "no user agent", http.StatusBadRequest)
		return
	}
	playlist := func(n int, public bool) map[string]any {
		id := fmt.Sprintf("0f0c2d6e-0000-4000-8000-%012d", n)
		return map[string]any{"playlist": map[string]any{"title": "List " + strconv.Itoa(n), "identifier": "https://listenbrainz.org/playlist/" + id,
			"creator": "velmor", "extension": map[string]any{"https://musicbrainz.org/doc/jspf#playlist": map[string]any{"public": public}}}}
	}
	switch r.URL.Path {
	case "/1/user/velmor/playlists":
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		count, _ := strconv.Atoi(r.URL.Query().Get("count"))
		var list []map[string]any
		for n := offset; n < min(offset+count, 150); n++ {
			list = append(list, playlist(n+10, n != 3))
		}
		answer(w, map[string]any{"playlists": list, "playlist_count": 150, "offset": offset, "count": count})
	case "/1/user/velmor/playlists/createdfor":
		answer(w, map[string]any{"playlists": []any{playlist(1, true)}, "playlist_count": 1})
	case "/1/user/nobody/playlists":
		http.Error(w, `{"error":"Cannot find user: nobody"}`, http.StatusNotFound)
	case "/1/playlist/" + playlistMBID:
		answer(w, map[string]any{"playlist": map[string]any{"title": "Morning", "track": []any{
			map[string]any{"title": "Paper Lanterns", "creator": "Velmor", "album": "Night Ferry", "duration": 215000,
				"identifier": []string{"https://musicbrainz.org/recording/" + recordingMBID}},
			map[string]any{"title": "Glass Harbour", "creator": "Velmor", "identifier": "https://musicbrainz.org/recording/" + privateMBID},
		}}})
	case "/1/playlist/" + privateMBID:
		http.Error(w, `{"error":"Cannot find playlist"}`, http.StatusNotFound)
	case "/1/playlist/0f0c2d6e-0000-4000-8000-000000000003":
		http.Error(w, "down", http.StatusServiceUnavailable)
	default:
		http.NotFound(w, r)
	}
}

// A ListenBrainz user's public playlists are listed, every page of them,
// then those made for them; a public playlist is read with its songs,
// keyed by recording; a private or missing one, a missing user and a
// failing service are told apart.
func TestListenBrainz(t *testing.T) {
	t.Parallel()
	fake := &fakeListenBrainz{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	s := sourceService(t, accounts.Settings{}, server.URL)
	ctx := t.Context()

	list, err := s.ListenBrainzPlaylists(ctx, "velmor")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 150 || list[0].Kind != "own" || list[148].Name != "List 159" || list[149].Kind != "made_for" ||
		slices.ContainsFunc(list, func(p SourcePlaylist) bool { return p.Name == "List 13" }) {
		t.Errorf("%d playlists: first %+v, last %+v", len(list), list[0], list[len(list)-1])
	}
	if _, err := s.ListenBrainzPlaylists(ctx, "nobody"); problemOf(err) != ProblemNotFound {
		t.Errorf("a missing user: %v", err)
	}
	if _, err := s.ListenBrainzPlaylists(ctx, "../../1/playlist"); problemOf(err) != ProblemNotFound {
		t.Errorf("a name that is no user name: %v", err)
	}

	listing, err := s.readListenBrainz(ctx, "https://listenbrainz.org/playlist/"+playlistMBID+"/")
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{{Key: "mbid:" + recordingMBID, Title: "Paper Lanterns", Artist: "Velmor", Album: "Night Ferry", Duration: 215 * time.Second},
		{Key: "mbid:" + privateMBID, Title: "Glass Harbour", Artist: "Velmor"}}
	if listing.Name != "Morning" || !slices.Equal(listing.Entries, want) {
		t.Errorf("listing %+v", listing)
	}
	for ref, problem := range map[string]string{privateMBID: ProblemNotFound, "0f0c2d6e-0000-4000-8000-000000000003": ProblemUnreachable,
		"not an identifier": ProblemNotFound} {
		if _, err := s.readListenBrainz(ctx, ref); problemOf(err) != problem {
			t.Errorf("%s: %v, want %s", ref, err, problem)
		}
	}
}

// Once ListenBrainz tells that no request remains, the next waits as long
// as it says.
func TestListenBrainzLimitsAreWaitedFor(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(&fakeListenBrainz{limited: true})
	t.Cleanup(server.Close)
	s := sourceService(t, accounts.Settings{}, server.URL)
	if _, err := s.readListenBrainz(t.Context(), playlistMBID); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := s.readListenBrainz(t.Context(), playlistMBID); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(start); waited < 900*time.Millisecond {
		t.Errorf("the second request waited %v", waited)
	}
}

// fakeLastFM serves a user's 2,500 loved tracks over three pages, their
// top tracks, a lone loved track as one object, and Last.fm's errors.
type fakeLastFM struct {
	mu       sync.Mutex
	asked    []string
	refusals int
}

func (f *fakeLastFM) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f.mu.Lock()
	f.asked = append(f.asked, q.Get("method")+" "+q.Get("user")+" "+q.Get("page"))
	refuse := f.refusals > 0
	if refuse {
		f.refusals--
	}
	f.mu.Unlock()
	if refuse {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	if q.Get("api_key") != "key" {
		w.WriteHeader(http.StatusForbidden)
		answer(w, map[string]any{"error": 10, "message": "Invalid API key"})
		return
	}
	track := func(n int) map[string]any {
		return map[string]any{"name": "Song " + strconv.Itoa(n), "duration": "200", "artist": map[string]any{"name": "Velmor"}}
	}
	switch q.Get("user") {
	case "velmor":
	case "single":
		answer(w, map[string]any{"lovedtracks": map[string]any{"track": track(1), "@attr": map[string]string{"totalPages": "1"}}})
		return
	case "hidden":
		answer(w, map[string]any{"error": 17, "message": "Login: User required to be logged in"})
		return
	default:
		w.WriteHeader(http.StatusNotFound)
		answer(w, map[string]any{"error": 6, "message": "User not found"})
		return
	}
	page, _ := strconv.Atoi(q.Get("page"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	root, total := "lovedtracks", 2500
	if q.Get("method") == "user.gettoptracks" {
		root, total = "toptracks", 400
	}
	var list []map[string]any
	for n := (page - 1) * limit; n < min(page*limit, total); n++ {
		list = append(list, track(n))
	}
	pages := (total + limit - 1) / limit
	answer(w, map[string]any{root: map[string]any{"track": list, "@attr": map[string]string{"totalPages": strconv.Itoa(pages)}}})
}

// A Last.fm user's loved tracks are read over every page, their top tracks
// as many as asked; a lone track, a private profile, a missing user, a
// refused key and a server without key are told apart; a refusal for the
// rate is waited for, then asked again.
func TestLastFM(t *testing.T) {
	t.Parallel()
	fake := &fakeLastFM{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	s := sourceService(t, accounts.Settings{LastFMAPIKey: "key"}, server.URL)
	ctx := t.Context()

	loved, err := s.readLastFM(ctx, LastFMRef("velmor", "", 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(loved.Entries) != 2500 || loved.Entries[2499].Title != "Song 2499" || loved.Entries[0].Duration != 200*time.Second {
		t.Errorf("%d loved tracks", len(loved.Entries))
	}
	top, err := s.readLastFM(ctx, LastFMRef("velmor", "1month", 250))
	if err != nil {
		t.Fatal(err)
	}
	if len(top.Entries) != 250 {
		t.Errorf("%d top tracks", len(top.Entries))
	}
	if fake.asked[3] != "user.gettoptracks velmor 1" || len(fake.asked) != 4 {
		t.Errorf("asked %q", fake.asked)
	}
	single, err := s.readLastFM(ctx, LastFMRef("single", "", 0))
	if err != nil || len(single.Entries) != 1 {
		t.Errorf("a lone track: %+v %v", single, err)
	}
	for user, problem := range map[string]string{"hidden": ProblemPrivate, "nobody": ProblemNotFound} {
		if _, err := s.readLastFM(ctx, LastFMRef(user, "", 0)); problemOf(err) != problem {
			t.Errorf("%s: %v, want %s", user, err, problem)
		}
	}
	if _, err := s.readLastFM(ctx, "top:forever:10:velmor"); problemOf(err) != ProblemNotFound {
		t.Errorf("an unknown period: %v", err)
	}
	refused := sourceService(t, accounts.Settings{LastFMAPIKey: "wrong"}, server.URL)
	if _, err := refused.readLastFM(ctx, LastFMRef("velmor", "", 0)); problemOf(err) != ProblemInvalidKey {
		t.Errorf("a refused key: %v", err)
	}
	none := sourceService(t, accounts.Settings{}, server.URL)
	if _, err := none.readLastFM(ctx, LastFMRef("velmor", "", 0)); problemOf(err) != ProblemNoKey {
		t.Errorf("no key: %v", err)
	}

	fake.mu.Lock()
	fake.refusals = 1
	fake.mu.Unlock()
	start := time.Now()
	if _, err := s.readLastFM(ctx, LastFMRef("single", "", 0)); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(start); waited < 900*time.Millisecond {
		t.Errorf("asked again after %v", waited)
	}
}

// Last.fm's requests are spaced a second apart, as its terms allow.
func TestLastFMRequestsAreSpaced(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var times []time.Time
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		times = append(times, time.Now())
		mu.Unlock()
		_, _ = io.WriteString(w, `{"lovedtracks":{"track":[{"name":"A","artist":{"name":"B"}}],"@attr":{"totalPages":"3"}}}`)
	}))
	t.Cleanup(server.Close)
	s := sourceService(t, accounts.Settings{LastFMAPIKey: "key"}, server.URL)
	s.lastFMPace.gap = lastFMGap
	if _, err := s.readLastFM(t.Context(), LastFMRef("velmor", "", 0)); err != nil {
		t.Fatal(err)
	}
	if len(times) != 3 || times[2].Sub(times[0]) < 1900*time.Millisecond {
		t.Errorf("%d requests over %v", len(times), times[len(times)-1].Sub(times[0]))
	}
}

// A redirect to another host gets neither the address holding Last.fm's
// key, in Referer, nor a token request's body.
func TestRedirectsKeepSecrets(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var referers, bodies []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		referers, bodies = append(referers, r.Header.Get("Referer")), append(bodies, string(body))
		mu.Unlock()
		http.NotFound(w, r)
	}))
	t.Cleanup(other.Close)
	// The same server, by another host name.
	elsewhere := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere+"/moved", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(first.Close)
	s := sourceService(t, accounts.Settings{LastFMAPIKey: "the-server-key", SpotifyClientID: "app"}, first.URL)
	ctx := t.Context()
	_, _ = s.readLastFM(ctx, LastFMRef("velmor", "", 0))
	_, _ = s.spotifyToken(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"the-refresh-token"}})
	mu.Lock()
	defer mu.Unlock()
	if len(referers) == 0 {
		t.Fatal("the redirect was not followed")
	}
	for _, referer := range referers {
		if strings.Contains(referer, "the-server-key") {
			t.Errorf("the other host got Referer %q", referer)
		}
	}
	if slices.ContainsFunc(bodies, func(body string) bool { return strings.Contains(body, "the-refresh-token") }) {
		t.Errorf("the other host got the token request's body: %q", bodies)
	}
}
