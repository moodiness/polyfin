// Package playlistimport imports playlists from music services and files
// as Polyfin playlists, and keeps those that follow their source in step.
//
// An import reads its source in the background: a CSV or XSPF file, a
// public ListenBrainz playlist, a Last.fm user's loved or top tracks, or
// a playlist of the Spotify account the user connected. It then matches
// each entry to a song, those of the user's music folders first, then
// those their music addons' searches find (see match.go), a batch at a
// time, its progress kept in the database. The user previews the
// matches, picks another candidate or leaves an entry out, and saves the
// playlist, theirs or, for an administrator, another user's.
//
// A saved playlist may follow its source, daily or weekly: a sync reads
// the source again, adds the songs of its new entries after the
// playlist's last, and removes those of the entries gone. What the user
// changed is kept: a song they picked, an entry they left out or removed
// from the playlist, and the songs they added themselves.
package playlistimport

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/activity"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playlists"
	"github.com/moodiness/polyfin/internal/redirect"
	"github.com/moodiness/polyfin/internal/secrets"
)

// Songs finds the songs entries are matched to (see library.LocalSongs,
// library.AddonSongs and library.AddonAlbumSongs), and those a user finds
// by hand (see library.SearchMusic and library.ItemsOf, and entrysearch.go).
type Songs interface {
	LocalSongs(ctx context.Context, user accounts.User, keep func(title, isrc string) bool) ([]library.Item, error)
	AddonSongs(ctx context.Context, user accounts.User, term string) ([]library.Item, error)
	AddonAlbumSongs(ctx context.Context, user accounts.User, term string, keep func(title, artist string) bool) ([]library.Item, error)
	SearchMusic(ctx context.Context, user accounts.User, term string, kinds []library.Kind, limit int) ([]library.Item, error)
	ItemsOf(ctx context.Context, user accounts.User, ids []accounts.ID, kinds []library.Kind) ([]library.Item, error)
}

// Options are what a Service needs.
type Options struct {
	DB        *pgxpool.Pool
	Songs     Songs
	Playlists *playlists.Store
	Accounts  *accounts.Store
	// Activity records imports and syncs; nil records none.
	Activity *activity.Store
	// Box seals the tokens of Spotify connections.
	Box     *secrets.Box
	Logger  *slog.Logger
	Version string
	// Client sends the requests to the services; nil is a client of its
	// own.
	Client *http.Client
}

const (
	// runsAtOnce is how many imports and syncs match at once.
	runsAtOnce = 2
	// matchBatch is how many entries are matched, then written, at a time.
	matchBatch = 1000
	// progressEvery is how many entries matched write the progress.
	progressEvery = 25
	// maxPending bounds the imports a user has not saved.
	maxPending = 20
	// syncCheck is how often the playlists due to sync are looked for.
	syncCheck = time.Minute
)

// ErrForbidden reports a change the user may not make: an import for
// another user by a user who is not an administrator.
var ErrForbidden = errors.New("not allowed")

// ErrTooManyPending reports a user with maxPending imports not saved.
var ErrTooManyPending = errors.New("too many imports not saved")

// ErrState reports a change the import's state does not allow: choosing
// songs once saved, saving twice, following a file.
var ErrState = errors.New("not possible in the import's state")

// Service imports playlists.
type Service struct {
	db        *pgxpool.Pool
	songs     Songs
	playlists *playlists.Store
	accounts  *accounts.Store
	activity  *activity.Store
	box       *secrets.Box
	logger    *slog.Logger
	settings  func() accounts.Settings
	client    *http.Client
	userAgent string
	now       func() time.Time
	batch     int

	listenBrainzURL, lastFMURL, spotifyAPIURL, spotifyAccountsURL string
	listenBrainzPace, lastFMPace, spotifyPace                     pace

	runs   chan struct{}
	wake   chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	working map[accounts.ID]job
	// spotify are the Spotify sign-ins under way (see spotify.go).
	spotify spotifyFlows
}

// newClient is the services' client: it follows redirects by Polyfin's
// rule (see package redirect), which sends no address holding Last.fm's
// key in Referer, and no token request's body to another host.
func newClient() *http.Client {
	return &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone(), CheckRedirect: redirect.Follow(redirect.Default)}
}

// New returns a service; Start starts its work.
func New(o Options) *Service {
	client := o.Client
	if client == nil {
		client = newClient()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{db: o.DB, songs: o.Songs, playlists: o.Playlists, accounts: o.Accounts, activity: o.Activity, box: o.Box,
		logger: o.Logger, settings: o.Accounts.Settings, client: client,
		userAgent: "Polyfin/" + o.Version + " (+https://github.com/moodiness/polyfin)", now: time.Now, batch: matchBatch,
		listenBrainzURL: listenBrainzURL, lastFMURL: lastFMURL, spotifyAPIURL: spotifyAPIURL, spotifyAccountsURL: spotifyAccountsURL,
		runs: make(chan struct{}, runsAtOnce), wake: make(chan struct{}, 1), ctx: ctx, cancel: cancel, working: map[accounts.ID]job{},
		spotify: spotifyFlows{flows: map[string]spotifyFlow{}}}
	for _, p := range []*pace{&s.listenBrainzPace, &s.lastFMPace, &s.spotifyPace} {
		p.now = s.now
	}
	s.listenBrainzPace.gap, s.lastFMPace.gap, s.spotifyPace.gap = listenBrainzGap, lastFMGap, spotifyGap
	return s
}

// Start goes on with the imports a stop interrupted, and syncs the
// playlists that follow their source as they are due, until Close.
func (s *Service) Start() {
	rows, err := s.db.Query(s.ctx, "SELECT id FROM playlist_imports WHERE state IN ('reading', 'matching') ORDER BY created_at")
	if err == nil {
		var ids []accounts.ID
		if ids, err = pgx.CollectRows(rows, pgx.RowTo[accounts.ID]); err == nil {
			for _, id := range ids {
				s.goRun(id)
			}
		}
	}
	if err != nil {
		s.logger.Warn("The playlist imports under way could not be resumed", "error", err)
	}
	s.wg.Go(s.syncLoop)
}

// Close stops the imports and syncs under way, which the next Start
// resumes.
func (s *Service) Close() {
	s.cancel()
	s.wg.Wait()
}

// Request is an import to start: of which source and what there (Ref,
// see the sources), or of a file (FileName, File); as whose playlist
// (User, the zero identifier for the user starting it), named Name, or
// as the source names it.
type Request struct {
	Source   string
	Ref      string
	Name     string
	User     accounts.ID
	FileName string
	File     []byte
}

// Begin starts an import for by: of a file, read now, its songs matched
// in the background; of a service, read and matched in the background.
// An administrator may import as another user's playlist.
func (s *Service) Begin(ctx context.Context, by accounts.User, r Request) (Import, error) {
	owner := by
	if r.User != (accounts.ID{}) && r.User != by.ID {
		if !by.IsAdministrator {
			return Import{}, ErrForbidden
		}
		var err error
		if owner, err = s.accounts.User(ctx, r.User); err != nil {
			return Import{}, err
		}
	}
	var entries []Entry
	state, ref := StateReading, ""
	switch r.Source {
	case SourceFile:
		listing, err := ReadFile(r.FileName, r.File)
		if err != nil {
			return Import{}, err
		}
		entries, state = listing.Entries, StateMatching
		entryKeys(entries)
		r.Name = cmpOr(strings.TrimSpace(r.Name), listing.Name)
	case SourceListenBrainz:
		if ref = listenBrainzRef(r.Ref); ref == "" {
			return Import{}, failure(ProblemNotFound, "no ListenBrainz playlist named")
		}
	case SourceLastFM:
		if _, ok := parseLastFMRef(r.Ref); !ok {
			return Import{}, failure(ProblemNotFound, "no Last.fm user named")
		}
		if s.settings().LastFMAPIKey == "" {
			return Import{}, failure(ProblemNoKey, "the server has no Last.fm API key")
		}
		ref = r.Ref
	case SourceSpotify:
		if ref = spotifyRef(r.Ref); ref == "" {
			return Import{}, failure(ProblemNotFound, "no Spotify playlist named")
		}
		if _, _, ok, err := s.spotifyConnection(ctx, by.ID); err != nil || !ok {
			return Import{}, cmpOr(err, failure(ProblemNotConnected, "no Spotify account connected"))
		}
	default:
		return Import{}, ErrState
	}
	name := truncate(cmpOr(strings.TrimSpace(r.Name), r.Source), playlists.MaxNameLength)
	var id accounts.ID
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Count in a new statement after taking the lock, so the count
		// sees imports committed while we waited for another request.
		if _, err := tx.Exec(ctx, "SELECT FROM users WHERE id = $1 FOR NO KEY UPDATE", owner.ID); err != nil {
			return err
		}
		var pending int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM playlist_imports WHERE user_id = $1 AND state <> 'saved'", owner.ID).Scan(&pending); err != nil {
			return err
		}
		if pending >= maxPending {
			return ErrTooManyPending
		}
		if err := tx.QueryRow(ctx, `INSERT INTO playlist_imports (user_id, started_by, source, source_ref, name, state, total)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, owner.ID, by.ID, r.Source, ref, name, state, len(entries)).Scan(&id); err != nil {
			return err
		}
		return insertEntries(ctx, tx, id, entries, 0)
	})
	if err != nil {
		return Import{}, err
	}
	s.goRun(id)
	return s.load(ctx, id)
}

// goRun runs an import in the background, unless it runs already.
func (s *Service) goRun(id accounts.ID) {
	ctx, ok := s.claim(id, importing)
	if !ok {
		return
	}
	s.wg.Go(func() {
		defer s.release(id)
		s.run(ctx, id)
	})
}

// Saving and syncing both hold the import until after its state is saved.
// Only a sync should tell a client to keep polling for a new sync result.
type operation uint8

const (
	idle operation = iota
	importing
	saving
	syncing
)

type job struct {
	op     operation
	cancel context.CancelFunc
}

// claim marks an import as worked on in this process, false when it is;
// its work runs under the context returned, which stop cancels.
func (s *Service) claim(id accounts.ID, op operation) (context.Context, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, busy := s.working[id]; busy {
		return nil, false
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.working[id] = job{op: op, cancel: cancel}
	return ctx, true
}

func (s *Service) release(id accounts.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j, ok := s.working[id]; ok {
		j.cancel()
	}
	delete(s.working, id)
}

// stop cancels the work under way on the imports ids.
func (s *Service) stop(ids ...accounts.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		if j, ok := s.working[id]; ok {
			j.cancel()
		}
	}
}

func (s *Service) current(id accounts.ID) operation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.working[id].op
}

func (s *Service) addSyncs(ids map[accounts.ID]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, j := range s.working {
		if j.op == syncing {
			ids[id] = true
		}
	}
}

// Leaving stops the imports and syncs of user's playlists, as user is
// being deleted, and forgets their Spotify tokens and sign-ins, once the
// deletion is committed (see accounts.Store.OnDelete).
func (s *Service) Leaving(ctx context.Context, tx pgx.Tx, user accounts.ID) (func(), error) {
	rows, err := tx.Query(ctx, "SELECT id FROM playlist_imports WHERE user_id = $1", user)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[accounts.ID])
	if err != nil {
		return nil, err
	}
	return func() {
		s.stop(ids...)
		s.spotify.mu.Lock()
		defer s.spotify.mu.Unlock()
		delete(s.spotify.tokens, user)
		for state, flow := range s.spotify.flows {
			if flow.user == user {
				delete(s.spotify.flows, state)
			}
		}
	}, nil
}

// turn waits for one of the runsAtOnce places, and returns what frees it.
func (s *Service) turn(ctx context.Context) (func(), error) {
	select {
	case s.runs <- struct{}{}:
		return func() { <-s.runs }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// run reads an import's source, then matches its entries, and leaves it
// ready to preview, or failed. A stop leaves it as it was, for the next
// Start.
func (s *Service) run(ctx context.Context, id accounts.ID) {
	ctx = library.Background(ctx)
	free, err := s.turn(ctx)
	if err != nil {
		return
	}
	defer free()
	imp, err := s.load(ctx, id)
	if err != nil {
		if !errors.Is(err, ErrNotFound) && ctx.Err() == nil {
			s.logger.Warn("A playlist import could not be read", "import", id.String(), "error", err)
		}
		return
	}
	err = s.work(ctx, imp)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		problem := problemOf(err)
		if problem == ProblemInternal {
			s.logger.Warn("A playlist could not be imported", "import", id.String(), "source", imp.Source, "error", err)
		}
		if _, err := s.db.Exec(ctx, "UPDATE playlist_imports SET state = 'failed', problem = $2 WHERE id = $1", id, problem); err != nil {
			s.logger.Warn("A playlist import's failure could not be kept", "import", id.String(), "error", err)
		}
	}
}

// work reads the source of an import being read, then matches the
// entries not matched yet.
func (s *Service) work(ctx context.Context, imp Import) error {
	owner, err := s.accounts.User(ctx, imp.User)
	if err != nil {
		return err
	}
	if imp.State == StateReading {
		listing, err := s.read(ctx, imp, imp.StartedBy)
		if err != nil {
			return err
		}
		if len(listing.Entries) == 0 {
			return failure(ProblemEmpty, "the source lists no song")
		}
		err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "DELETE FROM playlist_import_entries WHERE import_id = $1", imp.ID); err != nil {
				return err
			}
			if err := insertEntries(ctx, tx, imp.ID, listing.Entries, 0); err != nil {
				return err
			}
			// A name the user gave is kept; else the source's.
			_, err := tx.Exec(ctx, `UPDATE playlist_imports SET state = 'matching', total = $2, done = 0,
				name = CASE WHEN name = source AND $3 <> '' THEN $3 ELSE name END WHERE id = $1`,
				imp.ID, len(listing.Entries), truncate(listing.Name, playlists.MaxNameLength))
			return err
		})
		if err != nil {
			return err
		}
	}
	for {
		rows, err := s.rows(ctx, imp.ID, 0, s.batch, true)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		entries := make([]Entry, len(rows))
		for i, r := range rows {
			entries[i] = r.Entry
		}
		// Entries matched so far: an interrupted batch's progress counted
		// some it matches again.
		var done int
		if err := s.db.QueryRow(ctx, "SELECT count(*) FROM playlist_import_entries WHERE import_id = $1 AND status IS NOT NULL", imp.ID).Scan(&done); err != nil {
			return err
		}
		results, err := s.match(ctx, owner, entries, func(n int) {
			if n%progressEvery == 0 {
				if _, err := s.db.Exec(ctx, "UPDATE playlist_imports SET done = $2 WHERE id = $1", imp.ID, done+n); err != nil && ctx.Err() == nil {
					s.logger.Debug("A playlist import's progress could not be kept", "error", err)
				}
			}
		})
		if err != nil {
			return err
		}
		for i := range rows {
			rows[i].Status, rows[i].Item, rows[i].Candidates = results[i].Status, results[i].Item, results[i].Candidates
		}
		err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			if err := writeMatches(ctx, tx, imp.ID, rows); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "UPDATE playlist_imports SET done = $2 WHERE id = $1", imp.ID, done+len(rows))
			return err
		})
		if err != nil {
			return err
		}
	}
	_, err = s.db.Exec(ctx, "UPDATE playlist_imports SET state = 'ready', done = total WHERE id = $1 AND state = 'matching'", imp.ID)
	return err
}

// read reads an import's source, its entries keyed; a Spotify source with
// the account of the user who started the import.
func (s *Service) read(ctx context.Context, imp Import, startedBy *accounts.ID) (Listing, error) {
	var listing Listing
	var err error
	switch imp.Source {
	case SourceListenBrainz:
		listing, err = s.readListenBrainz(ctx, imp.Ref)
	case SourceLastFM:
		listing, err = s.readLastFM(ctx, imp.Ref)
	case SourceSpotify:
		if startedBy == nil {
			return Listing{}, failure(ProblemNotConnected, "the account that started the import is gone")
		}
		listing, err = s.readSpotify(ctx, *startedBy, imp.Ref)
	default:
		return Listing{}, failure(ProblemNotFound, "a file is not read again")
	}
	if err != nil {
		return Listing{}, err
	}
	if len(listing.Entries) > MaxEntries {
		return Listing{}, ErrTooManyEntries
	}
	listing.Name = strings.ReplaceAll(listing.Name, "\x00", "")
	entryKeys(listing.Entries)
	return listing, nil
}

// matched is how an entry matched: its status, the song chosen, and the
// candidates.
type matched struct {
	Status     string
	Item       *accounts.ID
	Candidates []Candidate
}

// match matches entries for owner: the songs of their music folders
// first, all read at once; then, for each entry none of them matches
// strictly, their music addons' searches, one term at a time, and the
// wider searches (see widerSearches) while none found a likely song.
// done is told how many entries were matched so far.
func (s *Service) match(ctx context.Context, owner accounts.User, entries []Entry, done func(int)) ([]matched, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	// The owner's view of the library is built once in a while, not for
	// every search.
	ctx = library.PerRequest(ctx)
	ws := make([]wanted, len(entries))
	titles, isrcs := map[string]bool{}, map[string]bool{}
	for i, e := range entries {
		ws[i] = wantedOf(e)
		titles[ws[i].loose] = true
		if ws[i].isrc != "" {
			isrcs[ws[i].isrc] = true
		}
	}
	locals, err := s.songs.LocalSongs(ctx, owner, func(title, isrc string) bool {
		return isrc != "" && isrcs[strings.ToUpper(isrc)] || titles[looseKey(title)]
	})
	if err != nil {
		return nil, err
	}
	// Both indexes refer to the same songs. A local song can be found
	// by both keys and can be a candidate for many entries.
	byTitle, byISRC := map[string][]*library.Item{}, map[string][]*library.Item{}
	for i := range locals {
		song := &locals[i]
		title := looseKey(song.Name)
		byTitle[title] = append(byTitle[title], song)
		if song.ISRC != "" {
			isrc := strings.ToUpper(song.ISRC)
			byISRC[isrc] = append(byISRC[isrc], song)
		}
	}
	// Album searches apply sameAlbum before returning any tracks. The
	// term only names the first artist, but the filter uses all of them.
	type searchKey struct {
		term, album, artists string
		byAlbum              bool
	}
	searched := map[searchKey][]library.Item{}
	search := func(w wanted, artist string, wide widerSearch) ([]library.Item, error) {
		key := searchKey{term: strings.ToLower(wide.term), byAlbum: wide.album}
		if wide.album {
			key.album, key.artists = w.looseAlbum, artist
		}
		if songs, ok := searched[key]; ok {
			return songs, nil
		}
		var songs []library.Item
		var err error
		if wide.album {
			songs, err = s.songs.AddonAlbumSongs(ctx, owner, wide.term, w.sameAlbum)
		} else {
			songs, err = s.songs.AddonSongs(ctx, owner, wide.term)
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			s.logger.Debug("The music addons could not search a song of a playlist import", "error", err)
		}
		searched[key] = songs
		return songs, nil
	}
	results := make([]matched, len(entries))
	for i, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		w := ws[i]
		// Appending ISRC or addon matches must not change the shared index.
		songs := append(slices.Clip(byTitle[w.loose]), byISRC[w.isrc]...)
		found := w.candidates(songs)
		if len(found) == 0 || found[0].rank < rankMatched {
			for j, wide := range append([]widerSearch{{term: searchTerm(e)}}, widerSearches(e)...) {
				if j > 0 && len(found) > 0 && found[0].rank >= rankLikely {
					break
				}
				addon, err := search(w, e.Artist, wide)
				if err != nil {
					return nil, err
				}
				if len(addon) == 0 {
					continue
				}
				for k := range addon {
					songs = append(songs, &addon[k])
				}
				found = w.candidates(songs)
			}
		}
		results[i] = matchedOf(found)
		done(i + 1)
	}
	return results, nil
}

// matchedOf is how an entry matched, with its candidates found: the
// first chosen when it matched or likely.
func matchedOf(found []candidate) matched {
	m := matched{Status: StatusNotFound, Candidates: make([]Candidate, len(found))}
	for i, c := range found {
		artists := make([]string, len(c.song.Artists))
		for j, a := range c.song.Artists {
			artists[j] = a.Name
		}
		m.Candidates[i] = Candidate{Item: c.song.ID, Title: c.song.Name, Artist: strings.Join(artists, ", "), Album: c.song.Album,
			DurationMS: c.song.Runtime.Milliseconds(), Local: c.song.LocalFolder, Match: rankNames[c.rank]}
	}
	if len(found) > 0 && found[0].rank >= rankLikely {
		// Keep just the ID. A pointer into the local library would keep
		// every song alive until this result is released.
		m.Item = new(found[0].song.ID)
		m.Status = StatusLikely
		if found[0].rank == rankMatched {
			m.Status = StatusMatched
		}
	}
	return m
}

// rankNames name ranks as candidates tell them.
var rankNames = map[rank]string{rankMatched: StatusMatched, rankLikely: StatusLikely, rankWeak: "possible"}

func cmpOr[T comparable](values ...T) T {
	var zero T
	for _, v := range values {
		if v != zero {
			return v
		}
	}
	return zero
}

// truncate cuts text to its first max characters.
func truncate(text string, max int) string {
	if n := 0; len(text) > max {
		for i := range text {
			if n == max {
				return text[:i]
			}
			n++
		}
	}
	return text
}
