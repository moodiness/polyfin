package playlistimport

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/activity"
	"github.com/moodiness/polyfin/internal/addons"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localfiles"
	"github.com/moodiness/polyfin/internal/playlists"
	"github.com/moodiness/polyfin/internal/stremio"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// statements counts the statements a pool sends.
type statements struct{ n atomic.Int64 }

func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	s.n.Add(1)
	return ctx
}

func (s *statements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// fakeAddon is an Eclipse music addon whose search finds the songs and
// albums set for the term, and counts its searches and the album pages
// read.
type fakeAddon struct {
	mu    sync.Mutex
	songs map[string][]map[string]any
	// found are the albums a search finds, by term; albums their pages,
	// by identifier.
	found    map[string][]map[string]any
	albums   map[string]map[string]any
	searches atomic.Int64
	pages    atomic.Int64
}

func (f *fakeAddon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch id, album := strings.CutPrefix(r.URL.Path, "/album/"); {
	case r.URL.Path == "/manifest.json":
		answer(w, map[string]any{"id": "tunes", "name": "Tunes", "version": "1", "contentType": "music", "resources": []string{"search", "stream"}})
	case r.URL.Path == "/search":
		f.searches.Add(1)
		answer(w, map[string]any{"tracks": f.songs[r.URL.Query().Get("q")], "albums": f.found[r.URL.Query().Get("q")]})
	case album && f.albums[id] != nil:
		f.pages.Add(1)
		answer(w, f.albums[id])
	default:
		http.NotFound(w, r)
	}
}

// realEnv is a service on Polyfin's library, with a music folder whose
// songs tests write, and an Eclipse music addon.
type realEnv struct {
	t       *testing.T
	pool    *pgxpool.Pool
	lib     *library.Service
	folders *localfiles.Service
	folder  accounts.ID
	addon   *fakeAddon
	s       *Service
	member  accounts.User
	counted *statements
	// polls counts the statements await sent.
	polls *atomic.Int64
}

// newRealEnv makes a realEnv whose music folder is dir, scanned with the
// ffprobe beside ffmpeg when it is not empty.
func newRealEnv(t *testing.T, dir, ffmpeg string) realEnv {
	t.Helper()
	ctx := t.Context()
	base := migrated.New(t)
	counted := &statements{}
	config := base.Config()
	config.ConnConfig.Tracer = counted
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	users, err := accounts.Open(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	member, err := users.CreateUser(ctx, accounts.NewUser{Name: "alex", Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	client := stremio.NewClient("test")
	store := addons.New(pool, client)
	lib := library.New(pool, store, client, logger, users.Settings)
	folders := localfiles.New(pool, store, lib, logger, users.Settings, nil)
	t.Cleanup(folders.Close)
	lib.UseLocal(folders)
	if ffmpeg != "" {
		folders.UseTools(filepath.Join(filepath.Dir(ffmpeg), "ffprobe"), ffmpeg)
	}
	folder, err := folders.Add(ctx, localfiles.NewFolder{Name: "Records", Path: dir, Kind: localfiles.KindMusic})
	if err != nil {
		t.Fatal(err)
	}
	// The scan adding a folder starts is waited for, then the folder is
	// scanned once more: a scan forgets the tracks a test wrote without
	// their files.
	if err := folders.Scan(ctx, folder.ID); err != nil {
		t.Fatal(err)
	}
	fake := &fakeAddon{songs: map[string][]map[string]any{}, found: map[string][]map[string]any{}, albums: map[string]map[string]any{}}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	if _, err := store.Install(ctx, addons.Shared(), server.URL+"/manifest.json", false); err != nil {
		t.Fatal(err)
	}
	s := New(Options{DB: pool, Songs: lib, Playlists: playlists.New(pool), Accounts: users, Activity: activity.New(pool, users.Settings, logger),
		Logger: logger, Version: "test"})
	t.Cleanup(s.Close)
	return realEnv{t: t, pool: pool, lib: lib, folders: folders, folder: folder.ID, addon: fake, s: s, member: member, counted: counted,
		polls: &atomic.Int64{}}
}

// track writes a song of the music folder, as a scan would.
func (e realEnv) track(path, title, artist, album string, seconds float64, isrc string) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.t.Context(), `INSERT INTO local_tracks (addon_id, path, size, modified, title, artist, album, album_artist,
			artists, album_artists, album_id, duration, isrc)
		VALUES ($1, $2, 1, now(), $3, $4, $5, $4, ARRAY[$4], ARRAY[$4], $5, $6, $7)`, e.folder, path, title, artist, album, seconds, isrc); err != nil {
		e.t.Fatal(err)
	}
}

func (e realEnv) await(id accounts.ID) Import {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Minute)
	for {
		e.polls.Add(1)
		imp, err := e.s.load(e.t.Context(), id)
		if err != nil {
			e.t.Fatal(err)
		}
		if imp.State != StateReading && imp.State != StateMatching && !e.s.isWorking(id) {
			return imp
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("import still %s", imp.State)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A song named after its album, and a song whose title is an emoji the
// addon writes with another symbol, are seldom among the songs the
// addon's search finds: they are found on the page of the album the
// search finds, read once for both.
func TestSongsAreFoundOnTheirAlbumsPage(t *testing.T) {
	t.Parallel()
	e := newRealEnv(t, t.TempDir(), "")
	ctx := t.Context()
	e.addon.songs["Velmor Night Ferry"] = []map[string]any{{"id": "a1", "title": "Paper Lanterns", "artist": "Velmor", "album": "Night Ferry",
		"duration": 215}}
	e.addon.found["Velmor Night Ferry"] = []map[string]any{{"id": "b1", "title": "Night Ferry", "artist": "Somebody Else"},
		{"id": "b2", "title": "Night Ferry (Deluxe Edition)", "artist": "Velmor"}}
	e.addon.albums["b2"] = map[string]any{"title": "Night Ferry (Deluxe Edition)", "artist": "Velmor", "tracks": []map[string]any{
		{"id": "a2", "title": "Night Ferry", "duration": 43}, {"id": "a3", "title": "♡", "artist": "Velmor & Amber Club", "duration": 189},
		{"id": "a1", "title": "Paper Lanterns", "duration": 215}}}
	csv := "Title,Artist,Album,Duration\nNight Ferry,Velmor;Amber Club,Night Ferry,0:42\n❤️,Velmor;Amber Club,Night Ferry,3:09\n"
	imp, err := e.s.Begin(ctx, e.member, Request{Source: SourceFile, FileName: "ferry.csv", File: []byte(csv)})
	if err != nil {
		t.Fatal(err)
	}
	if imp = e.await(imp.ID); imp.State != StateReady || imp.Counts != (Counts{Matched: 1, Likely: 1}) {
		t.Fatalf("import %+v", imp)
	}
	rows, err := e.s.rows(ctx, imp.ID, 0, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Status != StatusMatched || rows[0].Candidates[0].Title != "Night Ferry" || rows[0].Candidates[0].Artist != "Velmor" ||
		rows[1].Status != StatusLikely || rows[1].Candidates[0].Title != "♡" {
		t.Fatalf("rows %+v", rows)
	}
	items, err := e.lib.Items(ctx, e.member, []accounts.ID{*rows[0].Item})
	if err != nil || len(items) != 1 || items[0].Album != "Night Ferry (Deluxe Edition)" {
		t.Errorf("the song found on its album: %+v %v", items, err)
	}
	// "Velmor Night Ferry" and "Velmor ❤️".
	if searches, pages := e.addon.searches.Load(), e.addon.pages.Load(); searches != 2 || pages != 1 {
		t.Errorf("%d searches and %d album pages", searches, pages)
	}
}

// With Polyfin's library, a music folder's song is chosen before an
// addon's, by its ISRC too; the addon is searched only for the entries no
// local song matches strictly, and the songs it finds become items a
// playlist holds.
func TestImportsMatchTheLibrary(t *testing.T) {
	t.Parallel()
	e := newRealEnv(t, t.TempDir(), "")
	ctx := t.Context()
	e.track("Velmor/Night Ferry/01.flac", "Paper Lanterns", "Velmor", "Night Ferry", 215, "")
	e.track("Velmor/Night Ferry/02.flac", "Lanternes", "Velmor", "Night Ferry", 190, "USAB12600009")
	e.addon.songs["Velmor Paper Lanterns"] = []map[string]any{{"id": "a1", "title": "Paper Lanterns", "artist": "Velmor", "duration": 215}}
	e.addon.songs["Tide Choir Night Bus"] = []map[string]any{{"id": "a2", "title": "Night Bus", "artist": "Tide Choir", "duration": 181,
		"isrc": "USAB12600010"}}
	csv := "Title,Artist,Duration,ISRC\nPaper Lanterns,Velmor,3:35,\nSomething Else,Velmor,3:10,USAB12600009\nNight Bus,Tide Choir,3:01,\n"
	imp, err := e.s.Begin(ctx, e.member, Request{Source: SourceFile, FileName: "mix.csv", File: []byte(csv)})
	if err != nil {
		t.Fatal(err)
	}
	if imp = e.await(imp.ID); imp.State != StateReady || imp.Counts.Matched != 3 {
		t.Fatalf("import %+v", imp)
	}
	rows, err := e.s.rows(ctx, imp.ID, 0, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if !rows[0].Candidates[0].Local || rows[0].Candidates[0].Title != "Paper Lanterns" || !rows[1].Candidates[0].Local ||
		rows[1].Candidates[0].Title != "Lanternes" || rows[2].Candidates[0].Local || rows[2].Candidates[0].Title != "Night Bus" {
		t.Errorf("rows %+v", rows)
	}
	if n := e.addon.searches.Load(); n != 1 {
		t.Errorf("%d searches of the addon", n)
	}
	saved, err := e.s.Save(ctx, e.member, imp.ID, "", FollowNone)
	if err != nil {
		t.Fatal(err)
	}
	items, err := e.lib.Items(ctx, e.member, []accounts.ID{*rows[0].Item, *rows[2].Item})
	if err != nil || len(items) != 2 || items[0].Name != "Paper Lanterns" || !items[0].LocalFolder || items[1].Name != "Night Bus" {
		t.Errorf("the songs saved: %+v %v", items, err)
	}
	if saved.SyncAdded != 3 {
		t.Errorf("saved %+v", saved)
	}
}
