package playlistimport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/activity"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playlists"
	"github.com/moodiness/polyfin/internal/secrets"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// The tests hash passwords at a small cost: every env creates its users.
func TestMain(m *testing.M) {
	accounts.LowerPasswordCostForTests()
	m.Run()
}

// fakeSongs are the songs of a user's music folders and music addons;
// each addon search takes delay, unless its context ends first.
type fakeSongs struct {
	mu    sync.Mutex
	local []library.Item
	// addon are the songs the addons find, by term.
	addon map[string][]library.Item
	// albums are the albums the addons find, by term.
	albums map[string][]fakeAlbum
	terms  []string
	delay  time.Duration
}

// fakeAlbum is an album an addon's search finds, and its songs.
type fakeAlbum struct {
	title, artist string
	songs         []library.Item
}

func (f *fakeSongs) LocalSongs(_ context.Context, _ accounts.User, keep func(title, isrc string) bool) ([]library.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var kept []library.Item
	for _, s := range f.local {
		if keep(s.Name, s.ISRC) {
			kept = append(kept, s)
		}
	}
	return kept, nil
}

func (f *fakeSongs) AddonSongs(ctx context.Context, _ accounts.User, term string) ([]library.Item, error) {
	f.mu.Lock()
	f.terms = append(f.terms, term)
	found, delay := f.addon[term], f.delay
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return found, nil
}

// AddonAlbumSongs lists the songs of the first album found for term that
// keep keeps; its term is recorded after "album:".
func (f *fakeSongs) AddonAlbumSongs(_ context.Context, _ accounts.User, term string, keep func(title, artist string) bool) ([]library.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.terms = append(f.terms, "album:"+term)
	for _, a := range f.albums[term] {
		if keep(a.title, a.artist) {
			return a.songs, nil
		}
	}
	return nil, nil
}

func (f *fakeSongs) searched() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.terms)
}

// fakeSource is a ListenBrainz playlist whose songs a test changes, or
// makes private; served, when set, runs as it is read.
type fakeSource struct {
	mu      sync.Mutex
	tracks  []map[string]any
	private bool
	served  func()
}

func (f *fakeSource) set(private bool, tracks ...Entry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.private = private
	f.tracks = nil
	for _, e := range tracks {
		f.tracks = append(f.tracks, map[string]any{"title": e.Title, "creator": e.Artist, "duration": e.Duration.Milliseconds(),
			"identifier": []string{"https://musicbrainz.org/recording/" + e.Key}})
	}
}

func (f *fakeSource) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.served != nil {
		f.served()
	}
	switch {
	case r.URL.Path == "/1/playlist/"+playlistMBID && !f.private:
		answer(w, map[string]any{"playlist": map[string]any{"title": "Morning", "track": f.tracks}})
	case r.URL.Path == "/1/playlist/"+privateMBID:
		answer(w, map[string]any{"playlist": map[string]any{"title": "Hidden", "track": f.tracks,
			"extension": map[string]any{"https://musicbrainz.org/doc/jspf#playlist": map[string]any{"public": false}}}})
	default:
		http.Error(w, `{"error":"Cannot find playlist"}`, http.StatusNotFound)
	}
}

type env struct {
	t                    testing.TB
	pool                 *pgxpool.Pool
	users                *accounts.Store
	s                    *Service
	songs                *fakeSongs
	lists                *playlists.Store
	source               *fakeSource
	admin, member, other accounts.User
}

// testKey seals the secrets of the tests.
var testKey = []byte("0123456789abcdef0123456789abcdef")

func newEnv(t testing.TB) env {
	t.Helper()
	pool := migrated.New(t)
	ctx := t.Context()
	users, err := accounts.Open(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	e := env{t: t, pool: pool, users: users, songs: &fakeSongs{addon: map[string][]library.Item{}}, lists: playlists.New(pool),
		source: &fakeSource{}}
	for _, u := range []struct {
		user  *accounts.User
		name  string
		admin bool
	}{{&e.admin, "root", true}, {&e.member, "alex", false}, {&e.other, "sam", false}} {
		if *u.user, err = users.CreateUser(ctx, accounts.NewUser{Name: u.name, Password: "correct horse", IsAdministrator: u.admin}); err != nil {
			t.Fatal(err)
		}
	}
	box, err := secrets.New(testKey)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(e.source)
	t.Cleanup(server.Close)
	logger := slog.New(slog.DiscardHandler)
	e.s = New(Options{DB: pool, Songs: e.songs, Playlists: e.lists, Accounts: users, Activity: activity.New(pool, users.Settings, logger),
		Box: box, Logger: logger, Version: "test"})
	e.s.listenBrainzURL = server.URL
	t.Cleanup(e.s.Close)
	return e
}

func (e env) await(id accounts.ID) Import {
	e.t.Helper()
	return awaitImport(e.t, e.s, id, 10*time.Second)
}

// A sync leaves the import in StateSaved throughout. Wait for the worker
// to release it before reading the result, even if the state looks final.
func awaitImport(t testing.TB, s *Service, id accounts.ID, timeout time.Duration) Import {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for s.current(id) != idle {
		if time.Now().After(deadline) {
			t.Fatalf("import %s still busy after %v", id, timeout)
		}
		time.Sleep(20 * time.Millisecond)
	}
	imp, err := s.load(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if imp.State == StateReading || imp.State == StateMatching {
		t.Fatalf("worker stopped with import still %s", imp.State)
	}
	return imp
}

// items are the songs a playlist holds, in order.
func (e env) items(id accounts.ID) []accounts.ID {
	e.t.Helper()
	p, err := e.lists.Get(e.t.Context(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	items := make([]accounts.ID, len(p.Entries))
	for i, entry := range p.Entries {
		items[i] = entry.Item
	}
	return items
}

// activities are the names of the activity log's entries of a type.
func (e env) activities(kind string) []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.t.Context(), "SELECT name FROM activity_log WHERE type = $1 ORDER BY id", kind)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			e.t.Fatal(err)
		}
		names = append(names, name)
	}
	return names
}

func (e env) allRows(id accounts.ID) []Row {
	e.t.Helper()
	rows, err := e.s.rows(e.t.Context(), id, 0, MaxEntries, false)
	if err != nil {
		e.t.Fatal(err)
	}
	return rows
}

// An entry the first search finds nothing likely for is searched wider,
// one search after the other until one finds a likely song: its title
// without what a dash adds to it, its album, its title alone. A song by
// another artist found so stays out.
func TestEntriesNotFoundAreSearchedWider(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	remaster := song(1, "Paper Lanterns", []string{"Velmor"}, 216*time.Second, "", false)
	e.songs.addon["Velmor Paper Lanterns"] = []library.Item{remaster}
	e.songs.addon["Glass Harbour"] = []library.Item{song(2, "Glass Harbour", []string{"Somebody"}, 180*time.Second, "", false)}
	csv := "Title,Artist,Album,Duration\nPaper Lanterns - Remastered 2011,Velmor,Night Ferry,3:35\nGlass Harbour,Velmor,Night Ferry,3:00\n"
	imp, err := e.s.Begin(t.Context(), e.member, Request{Source: SourceFile, FileName: "wide.csv", File: []byte(csv)})
	if err != nil {
		t.Fatal(err)
	}
	if imp = e.await(imp.ID); imp.State != StateReady || imp.Counts != (Counts{Matched: 1, NotFound: 1}) {
		t.Fatalf("ready %+v", imp)
	}
	if rows := e.allRows(imp.ID); *rows[0].Item != remaster.ID || rows[1].Item != nil || len(rows[1].Candidates) != 0 {
		t.Errorf("rows %+v", rows)
	}
	want := []string{"Velmor Paper Lanterns - Remastered 2011", "Velmor Paper Lanterns", "Velmor Glass Harbour", "album:Velmor Night Ferry", "Glass Harbour"}
	if terms := e.songs.searched(); !slices.Equal(terms, want) {
		t.Errorf("searched %q, want %q", terms, want)
	}
}

// The same search term can name two albums when the first artist is
// the same. The featured artists decide which album's songs are read.
func TestAlbumSearchRespectsAllArtists(t *testing.T) {
	t.Parallel()
	const length = 3 * time.Minute
	first := song(1, "Dawn", []string{"Amber"}, length, "", false)
	second := song(2, "Dusk", []string{"Tide"}, length, "", false)
	source := &fakeSongs{albums: map[string][]fakeAlbum{"Velmor Duets": {
		{title: "Duets", artist: "Amber", songs: []library.Item{first}},
		{title: "Duets", artist: "Tide", songs: []library.Item{second}},
	}}}
	s := Service{songs: source}
	entries := []Entry{
		{Title: first.Name, Artist: "Velmor & Amber", Album: "Duets", Duration: length},
		{Title: second.Name, Artist: "Velmor & Tide", Album: "Duets", Duration: length},
	}
	entries = append(entries, entries[1])
	results, err := s.match(t.Context(), accounts.User{}, entries, func(int) {})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []accounts.ID{first.ID, second.ID, second.ID} {
		if got := results[i]; got.Item == nil || *got.Item != want || got.Status != StatusMatched {
			t.Errorf("entry %d: %+v, want %s", i, got, want)
		}
	}
	var albums int
	for _, term := range source.searched() {
		if term == "album:Velmor Duets" {
			albums++
		}
	}
	if albums != 2 {
		t.Errorf("wanted one album search per set of artists, got %d", albums)
	}
}

func TestAlbumAndSongSearchCanUseTheSameTerm(t *testing.T) {
	t.Parallel()
	entry := Entry{Title: "Velmor Duets", Artist: "Velmor", Album: "Duets", Duration: time.Minute}
	track := song(1, entry.Title, []string{entry.Artist}, entry.Duration, "", false)
	source := &fakeSongs{addon: map[string][]library.Item{entry.Title: {track}}}
	s := Service{songs: source}
	results, err := s.match(t.Context(), accounts.User{}, []Entry{entry}, func(int) {})
	if err != nil || len(results) != 1 || results[0].Status != StatusMatched {
		t.Fatalf("matched %+v, %v, searched %q", results, err, source.searched())
	}
}

func TestMatchingStopsEvenWhenEverySongIsLocal(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	entry := Entry{Title: "Sails", Artist: "Velmor", Duration: time.Minute}
	s := Service{songs: &fakeSongs{local: []library.Item{song(1, entry.Title, []string{entry.Artist}, entry.Duration, "", true)}}}
	done := 0
	_, err := s.match(ctx, accounts.User{}, []Entry{entry, entry}, func(n int) {
		done = n
		cancel()
	})
	if !errors.Is(err, context.Canceled) || done != 1 {
		t.Errorf("after cancellation: %d entries matched, %v", done, err)
	}
}

func BenchmarkImportSongs(b *testing.B) {
	for _, tc := range []struct {
		name            string
		tracks, entries int
	}{
		{"distinct", 1000, 1000},
		{"identicalTitles", 200, 15},
	} {
		b.Run(tc.name, func(b *testing.B) {
			source := &fakeSongs{}
			s := Service{songs: source}
			var entries []Entry
			for i := range tc.tracks {
				title := "Intro"
				if tc.name == "distinct" {
					title = fmt.Sprintf("Night Ferry %d", i)
				}
				track := song(0, title, []string{"Velmor"}, 3*time.Minute, fmt.Sprintf("GBABC26%05d", i), true)
				track.ID = accounts.ID{byte(i + 1), byte((i + 1) >> 8)}
				source.local = append(source.local, track)
				if i < tc.entries {
					entries = append(entries, Entry{Title: title, Artist: "Velmor", Duration: track.Runtime, ISRC: track.ISRC})
				}
			}
			for b.Loop() {
				results, err := s.match(b.Context(), accounts.User{}, entries, func(int) {})
				if err != nil || len(results) != tc.entries || results[tc.entries-1].Status != StatusMatched || *results[tc.entries-1].Item != source.local[tc.entries-1].ID {
					b.Fatalf("match failed: %v", err)
				}
			}
		})
	}
}

// A file is read at once, its songs matched in the background: a music
// folder's song first, the addons searched only for the entries none
// matches strictly. The user's choices are kept until the playlist is
// saved with the songs chosen, in order, and the import is in the
// activity log.
func TestAFileIsPreviewedThenSaved(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	local := song(1, "Paper Lanterns", []string{"Velmor"}, 215*time.Second, "", true)
	e.songs.local = []library.Item{local, song(2, "Glass Harbour", []string{"Velmor"}, 0, "", true)}
	addonCopy := song(3, "Paper Lanterns", []string{"Velmor"}, 215*time.Second, "", false)
	longer := song(4, "Slow Tide", []string{"Velmor"}, 500*time.Second, "", false)
	onAddon := song(5, "Night Bus", []string{"Tide Choir"}, 180*time.Second, "", false)
	e.songs.addon["Velmor Paper Lanterns"] = []library.Item{addonCopy}
	e.songs.addon["Velmor Slow Tide"] = []library.Item{longer}
	e.songs.addon["Tide Choir Night Bus"] = []library.Item{onAddon}
	csv := "Title,Artist,Duration\nPaper Lanterns,Velmor,3:35\nGlass Harbour,Velmor,4:00\nSlow Tide,Velmor,3:00\nNight Bus,Tide Choir,3:01\n"

	imp, err := e.s.Begin(ctx, e.member, Request{Source: SourceFile, FileName: "Road Trip.csv", File: []byte(csv)})
	if err != nil {
		t.Fatal(err)
	}
	if imp.Name != "Road Trip" || imp.Total != 4 || imp.User != e.member.ID {
		t.Errorf("begun %+v", imp)
	}
	imp = e.await(imp.ID)
	if imp.State != StateReady || imp.Counts != (Counts{Matched: 2, Likely: 1, NotFound: 1}) || imp.Done != 4 {
		t.Fatalf("ready %+v", imp)
	}
	if terms := e.songs.searched(); slices.Contains(terms, "Velmor Paper Lanterns") {
		t.Errorf("the addons searched a song a music folder matched: %q", terms)
	}
	rows := e.allRows(imp.ID)
	if *rows[0].Item != local.ID || rows[1].Status != StatusLikely || rows[2].Status != StatusNotFound || rows[2].Item != nil ||
		len(rows[2].Candidates) != 1 || *rows[3].Item != onAddon.ID {
		t.Fatalf("rows %+v", rows)
	}

	// Choices: the possible song for the entry not found, the likely one
	// left out; a song that is no candidate is refused.
	if _, err := e.s.Choose(ctx, e.member, imp.ID, 2, Choice{Item: &longer.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Choose(ctx, e.member, imp.ID, 1, Choice{LeftOut: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Choose(ctx, e.member, imp.ID, 0, Choice{Item: &onAddon.ID}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a song that is no candidate: %v", err)
	}
	if _, err := e.s.Choose(ctx, e.member, imp.ID, 9, Choice{LeftOut: true}); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such entry: %v", err)
	}
	listed, total, err := e.s.Entries(ctx, e.member, imp.ID, FilterLeftOut, 0, 10)
	if err != nil || total != 1 || listed[0].Position != 1 {
		t.Errorf("left out: %+v %d %v", listed, total, err)
	}
	rows = e.allRows(imp.ID)
	if rows[2].Choice != ChoicePicked || *rows[2].Item != longer.ID || rows[1].Choice != ChoiceLeftOut {
		t.Errorf("choices not kept: %+v", rows)
	}
	// Taking the match back: a choice undone chooses what matched.
	if _, err := e.s.Choose(ctx, e.member, imp.ID, 1, Choice{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Choose(ctx, e.member, imp.ID, 1, Choice{LeftOut: true}); err != nil {
		t.Fatal(err)
	}

	if _, err := e.s.Save(ctx, e.member, imp.ID, "", FollowDaily); !errors.Is(err, ErrState) {
		t.Errorf("a file followed: %v", err)
	}
	saved, err := e.s.Save(ctx, e.member, imp.ID, "Summer", FollowNone)
	if err != nil {
		t.Fatal(err)
	}
	if saved.State != StateSaved || saved.Playlist == nil || saved.Name != "Summer" || saved.SyncAdded != 3 || saved.SyncUnmatched != 0 {
		t.Fatalf("saved %+v", saved)
	}
	p, err := e.lists.Get(ctx, *saved.Playlist)
	if err != nil || p.Owner != e.member.ID || p.Name != "Summer" {
		t.Fatalf("playlist %+v %v", p, err)
	}
	if got := e.items(*saved.Playlist); !slices.Equal(got, []accounts.ID{local.ID, longer.ID, onAddon.ID}) {
		t.Errorf("playlist items %v", got)
	}
	if _, err := e.s.Choose(ctx, e.member, imp.ID, 1, Choice{}); !errors.Is(err, ErrState) {
		t.Errorf("a choice once saved: %v", err)
	}
	if _, err := e.s.Save(ctx, e.member, imp.ID, "Again", FollowNone); !errors.Is(err, ErrState) {
		t.Errorf("saved twice: %v", err)
	}
	if _, err := e.s.SyncNow(ctx, e.member, imp.ID); !errors.Is(err, ErrState) {
		t.Errorf("a file synced: %v", err)
	}
	if names := e.activities("PlaylistImported"); !slices.Equal(names, []string{"alex imported the playlist Summer (3 songs)"}) {
		t.Errorf("activity %q", names)
	}
}

// A user reaches the imports of their own playlists only; an
// administrator any, and imports as the playlist of the user they
// choose, which both of them list.
func TestImportsAreTheirUsers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.songs.local = []library.Item{song(1, "Paper Lanterns", []string{"Velmor"}, 215*time.Second, "", true)}
	file := []byte("Paper Lanterns,Velmor,215\n")
	own, err := e.s.Begin(ctx, e.member, Request{Source: SourceFile, FileName: "a.csv", File: file})
	if err != nil {
		t.Fatal(err)
	}
	e.await(own.ID)
	if _, err := e.s.Begin(ctx, e.member, Request{Source: SourceFile, FileName: "a.csv", File: file, User: e.other.ID}); !errors.Is(err, ErrForbidden) {
		t.Errorf("a member importing for another user: %v", err)
	}
	if _, err := e.s.Get(ctx, e.other, own.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's import read: %v", err)
	}
	if _, _, err := e.s.Entries(ctx, e.other, own.ID, "", 0, 10); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's entries read: %v", err)
	}
	if _, err := e.s.Choose(ctx, e.other, own.ID, 0, Choice{LeftOut: true}); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's choice: %v", err)
	}
	if _, err := e.s.Save(ctx, e.other, own.ID, "", FollowNone); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's import saved: %v", err)
	}
	if err := e.s.Delete(ctx, e.other, own.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's import deleted: %v", err)
	}
	if list, err := e.s.List(ctx, e.other); err != nil || len(list) != 0 {
		t.Errorf("another user lists %+v %v", list, err)
	}

	forMember, err := e.s.Begin(ctx, e.admin, Request{Source: SourceFile, FileName: "b.csv", File: file, User: e.member.ID})
	if err != nil {
		t.Fatal(err)
	}
	e.await(forMember.ID)
	saved, err := e.s.Save(ctx, e.admin, forMember.ID, "", FollowNone)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := e.lists.Get(ctx, *saved.Playlist); err != nil || p.Owner != e.member.ID {
		t.Errorf("the playlist is %v's: %v", p.Owner, err)
	}
	mine, _ := e.s.List(ctx, e.member)
	theirs, _ := e.s.List(ctx, e.admin)
	if len(mine) != 2 || len(theirs) != 1 || theirs[0].ID != forMember.ID || theirs[0].UserName != "alex" {
		t.Errorf("the member lists %d, the administrator %+v", len(mine), theirs)
	}
	if _, err := e.s.Get(ctx, e.admin, own.ID); err != nil {
		t.Errorf("an administrator reading a user's import: %v", err)
	}
	if names := e.activities("PlaylistImported"); !slices.Equal(names, []string{"root imported the playlist b for alex (1 songs)"}) {
		t.Errorf("activity %q", names)
	}
	if _, err := e.s.Begin(ctx, e.admin, Request{Source: SourceFile, FileName: "c.csv", File: file, User: accounts.ID{9}}); err == nil {
		t.Error("an import for a user who does not exist")
	}
	if err := e.s.Delete(ctx, e.member, forMember.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.lists.Get(ctx, *saved.Playlist); err != nil {
		t.Errorf("forgetting an import deleted its playlist: %v", err)
	}
}

// A playlist that follows its source adds the songs of its new entries
// after its last and removes those of the entries gone, but keeps what
// the user changed: a song they picked, an entry they left out or removed
// from the playlist, and a song they added. The sync is recorded, and a
// source that fails leaves the playlist as it is.
func TestFollowingPlaylistsSync(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	ids := func(n byte) string {
		return "0f0c2d6e-0000-4000-8000-0000000000" + string("0123456789abcdef"[n/16]) + string("0123456789abcdef"[n%16])
	}
	a := Entry{Key: ids(1), Title: "Alpha", Artist: "Velmor", Duration: 200 * time.Second}
	b := Entry{Key: ids(2), Title: "Beta", Artist: "Velmor", Duration: 200 * time.Second}
	c := Entry{Key: ids(3), Title: "Gamma", Artist: "Velmor", Duration: 200 * time.Second}
	d := Entry{Key: ids(4), Title: "Delta", Artist: "Velmor", Duration: 200 * time.Second}
	f := Entry{Key: ids(5), Title: "Epsilon", Artist: "Velmor", Duration: 200 * time.Second}
	songs := map[string]library.Item{}
	for i, entry := range []Entry{a, b, c, d, f} {
		songs[entry.Title] = song(byte(i+1), entry.Title, []string{"Velmor"}, entry.Duration, "", true)
		e.songs.local = append(e.songs.local, songs[entry.Title])
	}
	gammaLive := song(9, "Gamma (Live)", []string{"Velmor"}, 205*time.Second, "", true)
	e.songs.local = append(e.songs.local, gammaLive)
	e.source.set(false, a, b, c, d)

	imp, err := e.s.Begin(ctx, e.member, Request{Source: SourceListenBrainz, Ref: playlistMBID})
	if err != nil {
		t.Fatal(err)
	}
	imp = e.await(imp.ID)
	if imp.State != StateReady || imp.Name != "Morning" || imp.Counts.Matched != 4 {
		t.Fatalf("ready %+v", imp)
	}
	if _, err := e.s.Choose(ctx, e.member, imp.ID, 1, Choice{LeftOut: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Choose(ctx, e.member, imp.ID, 2, Choice{Item: &gammaLive.ID}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	saved, err := e.s.Save(ctx, e.member, imp.ID, "", FollowDaily)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Follow != FollowDaily || saved.NextSyncAt == nil || saved.NextSyncAt.Sub(start) < 23*time.Hour {
		t.Errorf("following %+v", saved)
	}
	playlist := *saved.Playlist
	if got := e.items(playlist); !slices.Equal(got, []accounts.ID{songs["Alpha"].ID, gammaLive.ID, songs["Delta"].ID}) {
		t.Fatalf("saved %v", got)
	}

	// The user removes Alpha's song and adds one of their own.
	p, _ := e.lists.Get(ctx, playlist)
	if err := e.lists.Remove(ctx, playlist, []accounts.ID{p.Entries[0].ID}); err != nil {
		t.Fatal(err)
	}
	own := accounts.ID{42}
	if err := e.lists.Add(ctx, playlist, []accounts.ID{own}, 10); err != nil {
		t.Fatal(err)
	}
	// Gamma and Delta leave the source, Epsilon comes.
	e.source.set(false, a, b, f)
	if err := e.s.sync(ctx, imp.ID, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	if got := e.items(playlist); !slices.Equal(got, []accounts.ID{gammaLive.ID, own, songs["Epsilon"].ID}) {
		t.Errorf("synced %v", got)
	}
	synced, _ := e.s.load(ctx, imp.ID)
	if synced.SyncAdded != 1 || synced.SyncRemoved != 1 || synced.SyncProblem != "" || synced.Total != 3 ||
		synced.Counts != (Counts{Matched: 1, LeftOut: 2}) {
		t.Errorf("sync %+v", synced)
	}
	// Synced again, the source unchanged: nothing moves.
	if err := e.s.sync(ctx, imp.ID, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	if got := e.items(playlist); !slices.Equal(got, []accounts.ID{gammaLive.ID, own, songs["Epsilon"].ID}) {
		t.Errorf("synced again %v", got)
	}

	// A source that fails: the playlist stays, the problem is told.
	e.source.set(true, a)
	if err := e.s.sync(ctx, imp.ID, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	failed, _ := e.s.load(ctx, imp.ID)
	if failed.SyncProblem != ProblemPlaylistGone || len(e.items(playlist)) != 3 || failed.NextSyncAt == nil {
		t.Errorf("failed sync %+v", failed)
	}
	names := e.activities("PlaylistSynced")
	if len(names) != 1 || !strings.Contains(names[0], "1 songs added, 1 removed") {
		t.Errorf("syncs recorded %q", names)
	}
	if failures := e.activities("PlaylistSyncFailed"); len(failures) != 1 {
		t.Errorf("failures recorded %q", failures)
	}

	// Stop following.
	stopped, err := e.s.Follow(ctx, e.member, imp.ID, FollowNone)
	if err != nil || stopped.Follow != FollowNone || stopped.NextSyncAt != nil {
		t.Errorf("stopped %+v %v", stopped, err)
	}
	weekly, err := e.s.Follow(ctx, e.member, imp.ID, FollowWeekly)
	if err != nil || weekly.NextSyncAt == nil || weekly.NextSyncAt.Sub(*weekly.SyncedAt) != 7*24*time.Hour {
		t.Errorf("weekly %+v %v", weekly, err)
	}
	// Following chosen while a sync runs is kept, and the next sync due.
	if _, err := e.s.Follow(ctx, e.member, imp.ID, FollowNone); err != nil {
		t.Fatal(err)
	}
	e.source.set(false, a, b, f)
	e.source.mu.Lock()
	e.source.served = func() {
		e.source.served = nil
		if _, err := e.s.Follow(ctx, e.member, imp.ID, FollowDaily); err != nil {
			t.Error(err)
		}
	}
	e.source.mu.Unlock()
	if err := e.s.sync(ctx, imp.ID, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	if followed, _ := e.s.load(ctx, imp.ID); followed.Follow != FollowDaily || followed.NextSyncAt == nil {
		t.Errorf("following chosen during a sync: %+v", followed)
	}
	// Deleting the playlist forgets its import.
	if err := e.lists.Delete(ctx, playlist); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.load(ctx, imp.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the import of a deleted playlist: %v", err)
	}
}

// A sync that fails to record itself changes the playlist no more than
// it records: tried again, it adds no song twice. It is recorded as an
// internal problem, due again a period later. A NUL character a source
// gives is dropped.
func TestAFailedSyncChangesNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	alpha := Entry{Key: recordingMBID, Title: "Alpha", Artist: "Velmor"}
	beta := Entry{Key: privateMBID, Title: "Beta", Artist: "Velmor"}
	e.songs.local = []library.Item{song(1, "Alpha", []string{"Velmor"}, 0, "", true), song(2, "Beta", []string{"Velmor"}, 0, "", true)}
	e.source.set(false, alpha)
	imp, err := e.s.Begin(ctx, e.member, Request{Source: SourceListenBrainz, Ref: playlistMBID})
	if err != nil {
		t.Fatal(err)
	}
	e.await(imp.ID)
	saved, err := e.s.Save(ctx, e.member, imp.ID, "", FollowDaily)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `CREATE FUNCTION refuse_beta() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF NEW.title = 'Beta' THEN RAISE EXCEPTION 'refused'; END IF; RETURN NEW; END $$;
		CREATE TRIGGER refuse_beta BEFORE INSERT ON playlist_import_entries FOR EACH ROW EXECUTE FUNCTION refuse_beta()`); err != nil {
		t.Fatal(err)
	}
	e.source.set(false, alpha, beta)
	for try := range 2 {
		if err := e.s.sync(ctx, imp.ID, time.Now(), false); err == nil {
			t.Fatalf("try %d: the sync did not fail", try)
		}
		if got := e.items(*saved.Playlist); len(got) != 1 {
			t.Errorf("try %d: the playlist holds %v", try, got)
		}
	}
	start := time.Now()
	if _, err := e.s.SyncNow(ctx, e.member, imp.ID); err != nil {
		t.Fatal(err)
	}
	if failed := e.await(imp.ID); failed.SyncProblem != ProblemInternal || failed.NextSyncAt == nil || failed.NextSyncAt.Sub(start) < 23*time.Hour {
		t.Errorf("a failed sync recorded %+v", failed)
	}
	if _, err := e.pool.Exec(ctx, "DROP TRIGGER refuse_beta ON playlist_import_entries"); err != nil {
		t.Fatal(err)
	}
	e.source.set(false, alpha, Entry{Key: privateMBID, Title: "Be\x00ta", Artist: "Velmor"})
	if err := e.s.sync(ctx, imp.ID, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	if got := e.items(*saved.Playlist); len(got) != 2 {
		t.Errorf("synced %v", got)
	}
}

// afterRead lets a sync finish after PostgreSQL has returned a row but
// before the service reports whether the client should poll again.
type afterRead struct{}

func (afterRead) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (afterRead) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if finish, ok := ctx.Value(afterRead{}).(func()); ok {
		finish()
	}
}

func TestSyncFinishingDuringAReadKeepsTheClientPolling(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.s.listenBrainzPace.gap = 0
	e.songs.local = []library.Item{song(1, "Alpha", []string{"Velmor"}, 0, "", true)}
	track := Entry{Key: recordingMBID, Title: "Alpha", Artist: "Velmor"}
	e.source.set(false, track)
	imp, err := e.s.Begin(ctx, e.member, Request{Source: SourceListenBrainz, Ref: playlistMBID})
	if err != nil {
		t.Fatal(err)
	}
	e.await(imp.ID)
	saved, err := e.s.Save(ctx, e.member, imp.ID, "", FollowDaily)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Syncing {
		t.Error("saving a playlist reported a sync")
	}

	config := e.pool.Config()
	config.MaxConns = 2 // the read holds one while the sync uses the other
	config.ConnConfig.Tracer = afterRead{}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	e.s.db = pool
	check := func(wantProblem string, read func(context.Context) Import) {
		t.Helper()
		e.source.set(wantProblem == ProblemPlaylistGone, track)
		// Hold the sync until the query has read the previous result.
		for range cap(e.s.runs) {
			e.s.runs <- struct{}{}
		}
		finish := sync.OnceFunc(func() {
			for range cap(e.s.runs) {
				<-e.s.runs
			}
			e.s.wg.Wait() // only this sync runs, the scheduler is off
		})
		defer finish() // release the slots even if the read never reaches PostgreSQL
		started, err := e.s.SyncNow(ctx, e.member, imp.ID)
		if err != nil || !started.Syncing {
			t.Fatalf("queued sync: %+v, %v", started, err)
		}
		during := read(context.WithValue(ctx, afterRead{}, finish))
		if !during.Syncing || during.SyncProblem != started.SyncProblem {
			t.Errorf("previous result must keep polling: syncing %t, problem %q", during.Syncing, during.SyncProblem)
		}
		if after := read(ctx); after.Syncing || after.SyncProblem != wantProblem {
			t.Errorf("final result: syncing %t, problem %q, want %q", after.Syncing, after.SyncProblem, wantProblem)
		}
	}
	// The detail view sees the failure, then the list sees the recovery.
	check(ProblemPlaylistGone, func(ctx context.Context) Import {
		got, err := e.s.Get(ctx, e.member, imp.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	})
	check("", func(ctx context.Context) Import {
		imports, err := e.s.List(ctx, e.member)
		if err != nil || len(imports) != 1 {
			t.Fatalf("list: %+v, %v", imports, err)
		}
		return imports[0]
	})
}

// A user has at most maxPending imports not saved.
func TestPendingImportsAreBounded(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	file := []byte("Paper Lanterns,Velmor,215\n")
	for n := range maxPending {
		if _, err := e.s.Begin(t.Context(), e.member, Request{Source: SourceFile, FileName: "a.csv", File: file}); err != nil {
			t.Fatalf("import %d: %v", n+1, err)
		}
	}
	if _, err := e.s.Begin(t.Context(), e.member, Request{Source: SourceFile, FileName: "a.csv", File: file}); !errors.Is(err, ErrTooManyPending) {
		t.Errorf("import %d: %v", maxPending+1, err)
	}
}

// The count must see imports committed by the owner of the lock while
// another request was waiting to start.
func TestPendingLimitAfterWaitingForAnotherImport(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT FROM users WHERE id = $1 FOR NO KEY UPDATE", e.member.ID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := e.s.Begin(ctx, e.member, Request{Source: SourceFile, FileName: "a.csv", File: []byte("Paper Lanterns,Velmor,215\n")})
		result <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_locks WHERE NOT granted
			AND pg_backend_pid() = ANY(pg_blocking_pids(pid)))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("import never waited for the owner lock")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO playlist_imports (user_id, source, name)
		SELECT $1, 'file', 'pending' FROM generate_series(1, $2::integer)`, e.member.ID, maxPending); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrTooManyPending) {
		t.Fatalf("concurrent import beyond the limit returned %v", err)
	}
}

func TestStoppingFollowSkipsQueuedSyncButAllowsManualSync(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.s.listenBrainzPace.gap = 0
	alpha := Entry{Key: recordingMBID, Title: "Alpha", Artist: "Velmor"}
	e.songs.local = []library.Item{song(1, "Alpha", []string{"Velmor"}, 0, "", true), song(2, "Beta", []string{"Velmor"}, 0, "", true)}
	e.source.set(false, alpha)
	imp, err := e.s.Begin(ctx, e.member, Request{Source: SourceListenBrainz, Ref: playlistMBID})
	if err != nil {
		t.Fatal(err)
	}
	e.await(imp.ID)
	saved, err := e.s.Save(ctx, e.member, imp.ID, "", FollowDaily)
	if err != nil {
		t.Fatal(err)
	}
	e.source.set(false, alpha, Entry{Key: privateMBID, Title: "Beta", Artist: "Velmor"})
	for range cap(e.s.runs) {
		e.s.runs <- struct{}{}
	}
	e.s.goSync(imp.ID, false)
	if _, err := e.s.Follow(ctx, e.member, imp.ID, FollowNone); err != nil {
		t.Fatal(err)
	}
	for range cap(e.s.runs) {
		<-e.s.runs
	}
	e.await(imp.ID)
	if got := e.items(*saved.Playlist); len(got) != 1 {
		t.Fatalf("queued sync changed a playlist after it stopped following: %v", got)
	}
	if _, err := e.s.SyncNow(ctx, e.member, imp.ID); err != nil {
		t.Fatal(err)
	}
	e.await(imp.ID)
	if got := e.items(*saved.Playlist); len(got) != 2 {
		t.Errorf("manual sync failed to add the new song: %v", got)
	}
}

func BenchmarkUnchangedPlaylistSync(b *testing.B) {
	e := newEnv(b)
	ctx := b.Context()
	e.s.listenBrainzPace.gap = 0
	entries := make([]Entry, 100)
	e.songs.local = make([]library.Item, 10_000)
	for i := range e.songs.local {
		title := fmt.Sprintf("Track %d", i)
		e.songs.local[i] = song(byte(i+1), title, []string{"Velmor"}, 200*time.Second, "", true)
		e.songs.local[i].ID[1] = byte((i + 1) >> 8)
		if i < len(entries) {
			entries[i] = Entry{Key: fmt.Sprintf("0f0c2d6e-0000-4000-8000-%012d", i+1), Title: title, Artist: "Velmor", Duration: 200 * time.Second}
		}
	}
	e.source.set(false, entries...)
	imp, err := e.s.Begin(ctx, e.member, Request{Source: SourceListenBrainz, Ref: playlistMBID})
	if err != nil {
		b.Fatal(err)
	}
	if ready := e.await(imp.ID); ready.Counts.Matched != len(entries) {
		b.Fatalf("matched %d tracks", ready.Counts.Matched)
	}
	if _, err := e.s.Save(ctx, e.member, imp.ID, "", FollowDaily); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := e.s.sync(ctx, imp.ID, time.Now(), false); err != nil {
			b.Fatal(err)
		}
	}
}

// The loop syncs the playlists due, in the background.
func TestDueSyncsRun(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	alpha := Entry{Key: recordingMBID, Title: "Alpha", Artist: "Velmor"}
	e.songs.local = []library.Item{song(1, "Alpha", []string{"Velmor"}, 0, "", true), song(2, "Beta", []string{"Velmor"}, 0, "", true)}
	e.source.set(false, alpha)
	imp, err := e.s.Begin(ctx, e.member, Request{Source: SourceListenBrainz, Ref: playlistMBID, Name: "Mine"})
	if err != nil {
		t.Fatal(err)
	}
	e.await(imp.ID)
	saved, err := e.s.Save(ctx, e.member, imp.ID, "", FollowWeekly)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Name != "Mine" {
		t.Errorf("the name given became %q", saved.Name)
	}
	e.source.set(false, alpha, Entry{Key: privateMBID, Title: "Beta", Artist: "Velmor"})
	if _, err := e.pool.Exec(ctx, "UPDATE playlist_imports SET next_sync_at = now() - interval '1 minute' WHERE id = $1", imp.ID); err != nil {
		t.Fatal(err)
	}
	e.s.Start()
	deadline := time.Now().Add(10 * time.Second)
	for len(e.items(*saved.Playlist)) != 2 {
		if time.Now().After(deadline) {
			t.Fatal("the due sync did not run")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A ListenBrainz playlist that says it is private is refused, and the
// import fails telling why.
func TestAPrivatePlaylistIsRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.source.set(false, Entry{Key: recordingMBID, Title: "Alpha", Artist: "Velmor"})
	imp, err := e.s.Begin(t.Context(), e.member, Request{Source: SourceListenBrainz, Ref: privateMBID})
	if err != nil {
		t.Fatal(err)
	}
	if imp = e.await(imp.ID); imp.State != StateFailed || imp.Problem != ProblemPrivate {
		t.Errorf("import %+v", imp)
	}
}

// A Spotify import an administrator made for a member reads the
// administrator's Spotify account: only the administrator may have it
// follow Spotify, or sync it; the member may save it and stop following.
func TestOnlyTheImporterFollowsSpotify(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	file := []byte("Paper Lanterns,Velmor,215\n")
	newImport := func() accounts.ID {
		imp, err := e.s.Begin(ctx, e.admin, Request{Source: SourceFile, FileName: "a.csv", File: file, User: e.member.ID})
		if err != nil {
			t.Fatal(err)
		}
		e.await(imp.ID)
		if _, err := e.pool.Exec(ctx, "UPDATE playlist_imports SET source = 'spotify', source_ref = 'liked' WHERE id = $1", imp.ID); err != nil {
			t.Fatal(err)
		}
		return imp.ID
	}
	first, second := newImport(), newImport()
	if _, err := e.s.Save(ctx, e.member, first, "", FollowDaily); !errors.Is(err, ErrForbidden) {
		t.Errorf("the member saved it following Spotify: %v", err)
	}
	saved, err := e.s.Save(ctx, e.member, first, "", FollowNone)
	if err != nil {
		t.Fatal(err)
	}
	if saved.StartedBy == nil || *saved.StartedBy != e.admin.ID || saved.StartedByName == nil || *saved.StartedByName != "root" {
		t.Errorf("started by %v %v", saved.StartedBy, saved.StartedByName)
	}
	if _, err := e.s.Follow(ctx, e.member, first, FollowWeekly); !errors.Is(err, ErrForbidden) {
		t.Errorf("the member had it follow Spotify: %v", err)
	}
	if _, err := e.s.SyncNow(ctx, e.member, first); !errors.Is(err, ErrForbidden) {
		t.Errorf("the member synced it: %v", err)
	}
	if _, err := e.s.Follow(ctx, e.admin, first, FollowWeekly); err != nil {
		t.Errorf("the administrator had it follow Spotify: %v", err)
	}
	if _, err := e.s.Follow(ctx, e.member, first, FollowNone); err != nil {
		t.Errorf("the member stopped following: %v", err)
	}
	if _, err := e.s.SyncNow(ctx, e.admin, first); err != nil {
		t.Errorf("the administrator synced it: %v", err)
	}
	if _, err := e.s.Save(ctx, e.admin, second, "", FollowDaily); err != nil {
		t.Errorf("the administrator saved it following Spotify: %v", err)
	}
}

// Deleting an import, or its user, stops its matching at once: no addon
// search starts after.
func TestDeletingStopsTheWork(t *testing.T) {
	t.Parallel()
	var file strings.Builder
	for i := range 50 {
		fmt.Fprintf(&file, "Song %d,Velmor,200\n", i)
	}
	for _, how := range []string{"import", "user"} {
		e := newEnv(t)
		e.users.OnDelete(e.s.Leaving)
		e.songs.delay = 100 * time.Millisecond
		imp, err := e.s.Begin(t.Context(), e.member, Request{Source: SourceFile, FileName: "a.csv", File: []byte(file.String())})
		if err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(10 * time.Second); len(e.songs.searched()) < 3; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: no addon search", how)
			}
		}
		if how == "import" {
			err = e.s.Delete(t.Context(), e.member, imp.ID)
		} else {
			err = e.users.DeleteUser(t.Context(), e.member.ID)
		}
		if err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(time.Second); e.s.current(imp.ID) != idle; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("deleting the %s left its import working", how)
			}
		}
		searched := len(e.songs.searched())
		time.Sleep(500 * time.Millisecond)
		if now := len(e.songs.searched()); now != searched {
			t.Errorf("deleting the %s: %d searches, then %d", how, searched, now)
		}
	}
}
