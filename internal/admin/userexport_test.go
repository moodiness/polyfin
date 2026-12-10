package admin

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/plays"
	"github.com/moodiness/polyfin/internal/userexport"
)

// The titles the export tests seed, with invented names.
const (
	exportMovie   = "7a000000-0000-4000-8000-000000000001"
	exportSeries  = "7a000000-0000-4000-8000-000000000002"
	exportEpisode = "7a000000-0000-4000-8000-000000000003"
)

// What the export tests seed that no export may hold.
var exportSecrets = []string{
	"tok-SECRET-trakt", "ref-SECRET-trakt", "JBSWY3DPEHPK3PXP", "hooks.example.test", "SECRET-hook-path", "hmac-SECRET",
	"SECRET-config-path", "manifest.json",
}

// exportAPI serves the admin API with the data export, and returns its
// database.
func exportAPI(t *testing.T) (testAPI, *pgxpool.Pool) {
	var pool *pgxpool.Pool
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		pool = deps.pool
		o.UserData = userexport.New(deps.pool, deps.addons.OpenAddress)
	})
	return api, pool
}

// apiID is the identifier id as the API writes it, without dashes.
func apiID(id string) string { return strings.ReplaceAll(id, "-", "") }

// seedExport gives the user what an export holds: watch state, a
// favorite, a playlist, the Watchlist, history, a device, a tracking
// account, a notification target and an addon, each with its secrets;
// mark sets apart the names of each user's own.
func seedExport(t *testing.T, pool *pgxpool.Pool, user accounts.ID, mark string) {
	t.Helper()
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`INSERT INTO items (id, key, kind, data) VALUES
		($1, 'movie|tt7000001', 'movie', '{"kind": "movie", "meta": {"id": "tt7000001", "type": "movie", "name": "The Paper Lantern", "_tmdbId": "7001"}}'),
		($2, 'series|kitsu:4401', 'series', '{"kind": "series", "meta": {"id": "kitsu:4401", "type": "series", "name": "Harbor Lights", "imdb_id": "tt7000002"}}'),
		($3, 'episode|kitsu:4401:3', 'episode', '{"kind": "episode", "seriesId": "kitsu:4401", "season": 1,
			"video": {"id": "kitsu:4401:3", "title": "Third Tide", "season": 1, "episode": 3}}')
		ON CONFLICT DO NOTHING`, exportMovie, exportSeries, exportEpisode)
	exec(`INSERT INTO user_data (user_id, item_id, played, play_count, favorite, rating, last_played_at)
		VALUES ($1, $2, true, 2, true, 10, '2026-11-02T20:00:00Z')`, user, exportMovie)
	exec(`INSERT INTO user_data (user_id, item_id, series_id, position_ticks, runtime_ticks, last_played_at)
		VALUES ($1, $2, $3, 6000000000, 15000000000, '2026-11-03T21:00:00Z')`, user, exportEpisode, exportSeries)
	var playlist accounts.ID
	if err := pool.QueryRow(ctx, "INSERT INTO playlists (owner_id, name) VALUES ($1, $2) RETURNING id", user, "Rainy Sunday "+mark).Scan(&playlist); err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO playlist_entries (playlist_id, item_id, position) VALUES ($1, $2, 0), ($1, $3, 1)", playlist, exportMovie, exportEpisode)
	exec(`INSERT INTO playlist_entries (playlist_id, item_id, title_id, position)
		SELECT id, $2, $2, 0 FROM playlists WHERE owner_id = $1 AND watchlist`, user, exportMovie)
	exec(`INSERT INTO playback_history (user_id, item_id, kind, name, series_id, series_name, season, episode, app, device,
			started_at, ended_at, played_seconds, position_seconds, method)
		VALUES ($1, $2, 'episode', 'Third Tide', $3, 'Harbor Lights', 1, 3, 'Polyfin Test App', $4,
			'2026-11-03T20:30:00Z', '2026-11-03T21:00:00Z', 1500, 600, 'direct_play')`, user, exportEpisode, exportSeries, "Den TV "+mark)
	exec(`INSERT INTO devices (user_id, device_id, device_name, client, client_version, remote_address)
		VALUES ($1, $2, $3, 'Polyfin Test App', '1.0', '192.0.2.7')`, user, "device-"+mark, "Hall TV "+mark)
	exec(`UPDATE users SET two_step_secret = 'JBSWY3DPEHPK3PXP' WHERE id = $1`, user)
	exec(`INSERT INTO tracking_connections (user_id, service, token, refresh_token, account, connected_at)
		VALUES ($1, 'trakt', 'tok-SECRET-trakt', 'ref-SECRET-trakt', $2, now())`, user, mark+"_on_trakt")
	exec(`INSERT INTO notification_targets (user_id, kind, name, address, secret, events)
		VALUES ($1, 'webhook', 'Home hook', 'https://hooks.example.test/SECRET-hook-path', 'hmac-SECRET', '{NewEpisode}')`, user)
	exec(`INSERT INTO addons (owner_id, manifest_url, manifest, position)
		VALUES ($1, 'https://addon.example.test/SECRET-config-path/manifest.json', $2, 0)`, user,
		`{"id": "test.lantern.`+mark+`", "name": "Lantern Addon `+mark+`", "version": "1.0.0", "resources": [], "types": [], "catalogs": []}`)
}

// fetchExport fetches path with b, and returns its status, body and response.
func fetchExport(t *testing.T, b browser, path string) (int, []byte, *http.Response) {
	t.Helper()
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, b.api.url+"/admin/api"+path, nil)
	response, err := b.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, body, response
}

type exportedTitle struct {
	ID      string            `json:"id"`
	Kind    string            `json:"kind"`
	Name    string            `json:"name"`
	Series  string            `json:"series"`
	Season  *int              `json:"season"`
	Episode *int              `json:"episode"`
	IDs     map[string]string `json:"ids"`
}

type exported struct {
	Format     int       `json:"format"`
	ExportedAt time.Time `json:"exportedAt"`
	Server     struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"server"`
	Account struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Role string `json:"role"`
	} `json:"account"`
	Preferences struct {
		InterfaceSize string `json:"interfaceSize"`
	} `json:"preferences"`
	WatchState []struct {
		Title         exportedTitle `json:"title"`
		Played        bool          `json:"played"`
		PlayCount     int           `json:"playCount"`
		ResumeSeconds int64         `json:"resumeSeconds"`
		Favorite      bool          `json:"favorite"`
		Rating        *float64      `json:"rating"`
	} `json:"watchState"`
	Playlists []struct {
		Name      string          `json:"name"`
		Watchlist bool            `json:"watchlist"`
		Titles    []exportedTitle `json:"titles"`
	} `json:"playlists"`
	PlaybackHistory []struct {
		Title         exportedTitle `json:"title"`
		App           string        `json:"app"`
		Device        string        `json:"device"`
		PlayedSeconds int           `json:"playedSeconds"`
		Started       time.Time     `json:"started"`
	} `json:"playbackHistory"`
	Devices []struct {
		App    string `json:"app"`
		Device string `json:"device"`
	} `json:"devices"`
	TrackingServices []struct {
		Service string `json:"service"`
		Account string `json:"account"`
	} `json:"trackingServices"`
	NotificationTargets []struct {
		Kind   string   `json:"kind"`
		Events []string `json:"events"`
	} `json:"notificationTargets"`
	Addons []struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	} `json:"addons"`
}

// exportKeys are the keys every export holds.
var exportKeys = []string{"format", "exportedAt", "server", "account", "preferences", "watchState", "hiddenTitles", "playlists",
	"collections", "smartLists", "playbackHistory", "musicHistory", "devices", "trackingServices", "notificationTargets", "addons"}

func exportActivity(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.WithoutCancel(t.Context()), "SELECT name FROM activity_log WHERE type = 'UserDataExported' ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return names
}

func TestExportMyDataHoldsTheUsersDataAndNoSecret(t *testing.T) {
	t.Parallel()
	api, pool := exportAPI(t)
	sam := api.signedIn("sam", false)
	api.signedIn("kit", false)
	samID, kitID := api.userID("sam"), api.userID("kit")
	seedExport(t, pool, samID, "sam")
	seedExport(t, pool, kitID, "kit")

	status, body, response := fetchExport(t, sam, "/account/export")
	if status != http.StatusOK {
		t.Fatalf("export: %d %s", status, body)
	}
	if kind := response.Header.Get("Content-Type"); !strings.HasPrefix(kind, "application/json") {
		t.Errorf("Content-Type = %q", kind)
	}
	_, params, err := mime.ParseMediaType(response.Header.Get("Content-Disposition"))
	if want := "polyfin-sam-" + time.Now().Format(time.DateOnly) + ".json"; err != nil || params["filename"] != want {
		t.Errorf("Content-Disposition = %q, want the file %s", response.Header.Get("Content-Disposition"), want)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(body, &keys); err != nil {
		t.Fatalf("the export is not JSON: %v\n%s", err, body)
	}
	for _, key := range exportKeys {
		if _, ok := keys[key]; !ok {
			t.Errorf("the export has no %q", key)
		}
	}
	var got exported
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Format != 1 || got.Server.Version != "1.2.3" || got.Account.Name != "sam" || got.Account.ID != samID.String() ||
		got.Account.Role != "member" || got.ExportedAt.IsZero() {
		t.Errorf("head = %+v %+v %+v", got.Format, got.Server, got.Account)
	}

	// Watch state, with the identifiers that name each title elsewhere.
	if len(got.WatchState) != 2 {
		t.Fatalf("watch state = %+v", got.WatchState)
	}
	episode, movie := got.WatchState[0], got.WatchState[1]
	if movie.Title.Name != "The Paper Lantern" || movie.Title.Kind != "movie" || !movie.Played || movie.PlayCount != 2 || !movie.Favorite ||
		movie.Rating == nil || *movie.Rating != 10 || movie.Title.IDs["imdb"] != "tt7000001" || movie.Title.IDs["tmdb"] != "7001" ||
		movie.Title.IDs["addon"] != "tt7000001" {
		t.Errorf("movie = %+v", movie)
	}
	if episode.Title.Name != "Third Tide" || episode.Title.Series != "Harbor Lights" || episode.Title.Season == nil || *episode.Title.Season != 1 ||
		episode.Title.Episode == nil || *episode.Title.Episode != 3 || episode.ResumeSeconds != 600 || episode.Title.IDs["kitsu"] != "4401" ||
		episode.Title.IDs["imdb"] != "tt7000002" || episode.Title.IDs["addon"] != "kitsu:4401:3" {
		t.Errorf("episode = %+v", episode)
	}

	// Playlists in order, the Watchlist first.
	if len(got.Playlists) != 2 || !got.Playlists[0].Watchlist || len(got.Playlists[0].Titles) != 1 ||
		got.Playlists[0].Titles[0].ID != apiID(exportMovie) || got.Playlists[1].Name != "Rainy Sunday sam" || len(got.Playlists[1].Titles) != 2 ||
		got.Playlists[1].Titles[0].ID != apiID(exportMovie) || got.Playlists[1].Titles[1].ID != apiID(exportEpisode) {
		t.Errorf("playlists = %+v", got.Playlists)
	}
	if len(got.PlaybackHistory) != 1 || got.PlaybackHistory[0].Device != "Den TV sam" || got.PlaybackHistory[0].App != "Polyfin Test App" ||
		got.PlaybackHistory[0].PlayedSeconds != 1500 || got.PlaybackHistory[0].Title.Series != "Harbor Lights" ||
		got.PlaybackHistory[0].Title.IDs["kitsu"] != "4401" || !got.PlaybackHistory[0].Started.Equal(time.Date(2026, 11, 3, 20, 30, 0, 0, time.UTC)) {
		t.Errorf("history = %+v", got.PlaybackHistory)
	}
	if len(got.Devices) != 1 || got.Devices[0].Device != "Hall TV sam" {
		t.Errorf("devices = %+v", got.Devices)
	}
	if len(got.TrackingServices) != 1 || got.TrackingServices[0].Service != "trakt" || got.TrackingServices[0].Account != "sam_on_trakt" {
		t.Errorf("tracking = %+v", got.TrackingServices)
	}
	if len(got.NotificationTargets) != 1 || got.NotificationTargets[0].Kind != "webhook" || !slices.Equal(got.NotificationTargets[0].Events, []string{"NewEpisode"}) {
		t.Errorf("notification targets = %+v", got.NotificationTargets)
	}
	if len(got.Addons) != 1 || got.Addons[0].Name != "Lantern Addon sam" || got.Addons[0].Address != "https://addon.example.test" {
		t.Errorf("addons = %+v", got.Addons)
	}

	// Nothing of the secrets, nor of the other user.
	for _, secret := range append(exportSecrets, kitID.String(), "kit_on_trakt", "Rainy Sunday kit", "Den TV kit", "Hall TV kit", "Lantern Addon kit") {
		if strings.Contains(string(body), secret) {
			t.Errorf("the export holds %q", secret)
		}
	}
	for _, cookie := range sam.client.Jar.Cookies(response.Request.URL) {
		if strings.Contains(string(body), cookie.Value) {
			t.Errorf("the export holds the session cookie %s", cookie.Name)
		}
	}
	var hash string
	if err := pool.QueryRow(t.Context(), "SELECT password_hash FROM users WHERE id = $1", samID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), hash) {
		t.Error("the export holds the password hash")
	}
	if names := exportActivity(t, pool); !slices.Equal(names, []string{"sam downloaded their data"}) {
		t.Errorf("activity = %q", names)
	}
}

func TestExportDataIsForAdministratorsOrTheUserThemself(t *testing.T) {
	t.Parallel()
	api, pool := exportAPI(t)
	alex := api.signedIn("alex", true)
	sam := api.signedIn("sam", false)
	api.signedIn("kit", false)
	samID, kitID := api.userID("sam"), api.userID("kit")
	seedExport(t, pool, kitID, "kit")

	for _, id := range []accounts.ID{kitID, samID} {
		if status, body, _ := fetchExport(t, sam, "/users/"+id.String()+"/export"); status != http.StatusForbidden {
			t.Errorf("a member's export of the user %s: %d %s", id, status, body)
		}
	}
	status, body, _ := fetchExport(t, alex, "/users/"+kitID.String()+"/export")
	if status != http.StatusOK {
		t.Fatalf("an administrator's export: %d %s", status, body)
	}
	var got exported
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("the export is not JSON: %v", err)
	}
	if got.Account.Name != "kit" || len(got.WatchState) != 2 || len(got.PlaybackHistory) != 1 {
		t.Errorf("export = %+v", got)
	}
	if status, _, _ := fetchExport(t, alex, "/users/7a000000-0000-4000-8000-0000000000ff/export"); status != http.StatusNotFound {
		t.Errorf("an unknown user's export: %d", status)
	}
	if names := exportActivity(t, pool); !slices.Equal(names, []string{"alex downloaded the data of kit"}) {
		t.Errorf("activity = %q", names)
	}
}

func TestExportFileNameKeepsTheNameSafe(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)
	for name, want := range map[string]string{
		"sam":              "polyfin-sam-2026-12-10.json",
		"Zoé Martin":       "polyfin-Zoé-Martin-2026-12-10.json",
		"../../etc/passwd": "polyfin-etc-passwd-2026-12-10.json",
		`a"b\c:d`:          "polyfin-a-b-c-d-2026-12-10.json",
		"...":              "polyfin-user-2026-12-10.json",
	} {
		if got := exportFileName(name, at); got != want {
			t.Errorf("exportFileName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestExportDispositionGivesAnASCIIName(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)
	for name, want := range map[string]struct{ header, ascii, file string }{
		"sam": {`attachment; filename="polyfin-sam-2026-12-10.json"`, "", "polyfin-sam-2026-12-10.json"},
		"Zoé Martin": {`attachment; filename="polyfin-Zoe-Martin-2026-12-10.json"; filename*=UTF-8''polyfin-Zo%C3%A9-Martin-2026-12-10.json`,
			"polyfin-Zoe-Martin-2026-12-10.json", "polyfin-Zoé-Martin-2026-12-10.json"},
		"さくら": {`attachment; filename="polyfin-user-2026-12-10.json"; filename*=UTF-8''polyfin-%E3%81%95%E3%81%8F%E3%82%89-2026-12-10.json`,
			"polyfin-user-2026-12-10.json", "polyfin-さくら-2026-12-10.json"},
	} {
		header := exportDisposition(name, at)
		if header != want.header {
			t.Errorf("exportDisposition(%q) = %s, want %s", name, header, want.header)
		}
		// A browser reading filename* gets the name as written.
		if _, params, err := mime.ParseMediaType(header); err != nil || params["filename"] != want.file {
			t.Errorf("%s reads as %q (%v), want %q", header, params["filename"], err, want.file)
		}
	}
}

// Streamed downloads take one of few places: while every place is taken,
// the data export and the CSV of the history answer 503 busy, and a place
// given back serves the next one, which gives it back in turn; and one
// user holds one place at most.
func TestStreamedDownloadsWaitForAPlace(t *testing.T) {
	t.Parallel()
	slots := make(chan struct{}, 1)
	slots <- struct{}{}
	api := newTestAPI(t, 10, func(o *Options, deps testDeps) {
		o.UserData = userexport.New(deps.pool, deps.addons.OpenAddress)
		o.Plays = plays.NewHistory(deps.pool, o.Accounts.Settings, slog.New(slog.DiscardHandler))
		o.downloadSlots = slots
	})
	sam := api.signedIn("sam", false)
	for _, path := range []string{"/account/export", "/account/history/export"} {
		status, body, response := fetchExport(t, sam, path)
		if status != http.StatusServiceUnavailable || !strings.Contains(string(body), `"busy"`) || response.Header.Get("Content-Disposition") != "" {
			t.Errorf("%s while every place is taken: %d %s", path, status, body)
		}
	}
	<-slots
	for _, path := range []string{"/account/export", "/account/history/export"} {
		if status, body, _ := fetchExport(t, sam, path); status != http.StatusOK {
			t.Errorf("%s with a place: %d %s", path, status, body)
		}
	}
	if len(slots) != 0 {
		t.Errorf("%d places still taken after the downloads", len(slots))
	}

	// One user holds one place at most: a second download of theirs is
	// busy while another user still finds the place left.
	h := &handler{downloads: make(chan struct{}, maxStreamedDownloads), downloading: map[accounts.ID]bool{}}
	as := func(id accounts.ID) *http.Request {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/admin/api/account/export", nil)
		return r.WithContext(context.WithValue(r.Context(), sessionKey{}, accounts.AdminSession{User: accounts.User{ID: id}}))
	}
	hold := func(id accounts.ID) (func(), int) {
		w := httptest.NewRecorder()
		release, ok := h.holdDownload(w, as(id))
		if ok {
			return release, http.StatusOK
		}
		return nil, w.Code
	}
	samID, kitID := accounts.ID{1}, accounts.ID{2}
	releaseSam, status := hold(samID)
	if status != http.StatusOK {
		t.Fatalf("sam's first download: %d", status)
	}
	if _, status := hold(samID); status != http.StatusServiceUnavailable {
		t.Errorf("sam's second download at once: %d, want 503", status)
	}
	releaseKit, status := hold(kitID)
	if status != http.StatusOK {
		t.Errorf("kit's download beside sam's: %d", status)
	}
	releaseSam()
	if release, status := hold(samID); status != http.StatusOK {
		t.Errorf("sam's download once the first ended: %d", status)
	} else {
		release()
	}
	if releaseKit != nil {
		releaseKit()
	}
	if len(h.downloads) != 0 || len(h.downloading) != 0 {
		t.Errorf("%d places and %d users still held", len(h.downloads), len(h.downloading))
	}
}
