package playlistimport

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/moodiness/polyfin/internal/accounts"
)

// The sources an import reads.
const (
	SourceFile         = "file"
	SourceListenBrainz = "listenbrainz"
	SourceLastFM       = "lastfm"
	SourceSpotify      = "spotify"
)

// The states of an import.
const (
	StateReading  = "reading"
	StateMatching = "matching"
	StateReady    = "ready"
	StateSaved    = "saved"
	StateFailed   = "failed"
)

// How a playlist follows its source.
const (
	FollowNone   = ""
	FollowDaily  = "daily"
	FollowWeekly = "weekly"
)

// The statuses of an entry matched, and the choices a user makes of it.
const (
	StatusMatched  = "matched"
	StatusLikely   = "likely"
	StatusNotFound = "not_found"

	ChoicePicked  = "picked"
	ChoiceLeftOut = "left_out"
)

// Import is a playlist imported, or being imported: whose playlist it is
// (User, UserName), who started it (StartedBy, StartedByName, nil once
// that account is gone), from where (Source, Ref), how far it went
// (State, Problem, Done of Total), and once saved its playlist, how it
// follows its source, and its last sync. Counts are its entries by
// status, choices aside: LeftOut counts those the user left out.
type Import struct {
	ID            accounts.ID
	User          accounts.ID
	UserName      string
	StartedBy     *accounts.ID
	StartedByName *string
	Source        string
	Ref           string
	Name          string
	State         string
	Problem       string
	Total, Done   int
	Playlist      *accounts.ID
	Follow        string
	SyncedAt      *time.Time
	SyncAdded     int
	SyncRemoved   int
	// SyncUnmatched counts the entries the last sync, or the save, found
	// no song for.
	SyncUnmatched int
	SyncProblem   string
	NextSyncAt    *time.Time
	CreatedAt     time.Time
	Counts        Counts
	// Syncing tells the client to poll again. A sync that finished
	// during this read may have a newer result than the one returned.
	Syncing bool
}

// Counts are an import's entries: matched, likely, not found, and left
// out by the user, whatever they matched.
type Counts struct {
	Matched, Likely, NotFound, LeftOut int
}

// Row is an entry of an import, as matched (Status, Item, Candidates) and
// as the user chose (Choice).
type Row struct {
	Position      int
	Entry         Entry
	Status        string
	Item          *accounts.ID
	Candidates    []Candidate
	Choice        string
	PlaylistEntry *accounts.ID
}

// Included reports whether the entry goes in the playlist: a song chosen
// that the user did not leave out.
func (r Row) Included() bool {
	return r.Item != nil && r.Choice != ChoiceLeftOut
}

// Candidate is a song an entry may be matched to: matched, likely or
// possible (see rank).
type Candidate struct {
	Item       accounts.ID `json:"id"`
	Title      string      `json:"title"`
	Artist     string      `json:"artist,omitempty"`
	Album      string      `json:"album,omitempty"`
	DurationMS int64       `json:"durationMs,omitempty"`
	Local      bool        `json:"local,omitempty"`
	Match      string      `json:"match"`
}

// ErrNotFound reports an import that does not exist, or that the user may
// not see.
var ErrNotFound = errors.New("playlist import not found")

const importColumns = `i.id, i.user_id, u.name, i.started_by, b.name, i.source, i.source_ref, i.name, i.state, i.problem, i.total, i.done,
	i.playlist_id, i.follow, i.synced_at, i.sync_added, i.sync_removed, i.sync_unmatched, i.sync_problem, i.next_sync_at, i.created_at,
	(SELECT count(*) FROM playlist_import_entries e WHERE e.import_id = i.id AND e.status = 'matched' AND e.choice <> 'left_out'),
	(SELECT count(*) FROM playlist_import_entries e WHERE e.import_id = i.id AND e.status = 'likely' AND e.choice <> 'left_out'),
	(SELECT count(*) FROM playlist_import_entries e WHERE e.import_id = i.id AND e.status = 'not_found' AND e.choice <> 'left_out'),
	(SELECT count(*) FROM playlist_import_entries e WHERE e.import_id = i.id AND e.choice = 'left_out')
FROM playlist_imports i JOIN users u ON u.id = i.user_id LEFT JOIN users b ON b.id = i.started_by`

func scanImport(row pgx.Row) (Import, error) {
	var i Import
	err := row.Scan(&i.ID, &i.User, &i.UserName, &i.StartedBy, &i.StartedByName, &i.Source, &i.Ref, &i.Name, &i.State, &i.Problem,
		&i.Total, &i.Done,
		&i.Playlist, &i.Follow, &i.SyncedAt, &i.SyncAdded, &i.SyncRemoved, &i.SyncUnmatched, &i.SyncProblem, &i.NextSyncAt, &i.CreatedAt,
		&i.Counts.Matched, &i.Counts.Likely, &i.Counts.NotFound, &i.Counts.LeftOut)
	return i, err
}

// load reads an import.
func (s *Service) load(ctx context.Context, id accounts.ID) (Import, error) {
	i, err := scanImport(s.db.QueryRow(ctx, "SELECT "+importColumns+" WHERE i.id = $1", id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Import{}, ErrNotFound
	}
	return i, err
}

// insertEntries writes entries from position from on, in one statement.
func insertEntries(ctx context.Context, tx pgx.Tx, id accounts.ID, entries []Entry, from int) error {
	if len(entries) == 0 {
		return nil
	}
	keys, titles, artists, albums, isrcs := make([]string, len(entries)), make([]string, len(entries)), make([]string, len(entries)),
		make([]string, len(entries)), make([]string, len(entries))
	durations := make([]int64, len(entries))
	for i, e := range entries {
		keys[i], titles[i], artists[i], albums[i], isrcs[i] = e.Key, e.Title, e.Artist, e.Album, e.ISRC
		durations[i] = max(e.Duration.Milliseconds(), 0)
	}
	_, err := tx.Exec(ctx, `INSERT INTO playlist_import_entries (import_id, position, key, title, artist, album, duration_ms, isrc)
		SELECT $1, $2 + n - 1, k, t, a, al, d, i
		FROM unnest($3::text[], $4::text[], $5::text[], $6::text[], $7::bigint[], $8::text[]) WITH ORDINALITY AS e(k, t, a, al, d, i, n)`,
		id, from, keys, titles, artists, albums, durations, isrcs)
	return err
}

// rows reads the entries of an import from position from on, count at
// most, in order; unmatched keeps only those not matched yet.
func (s *Service) rows(ctx context.Context, id accounts.ID, from, count int, unmatched bool) ([]Row, error) {
	filter := ""
	if unmatched {
		filter = " AND status IS NULL"
	}
	rows, err := s.db.Query(ctx, `SELECT position, key, title, artist, album, duration_ms, isrc, coalesce(status, ''), item_id, candidates,
			choice, entry_id
		FROM playlist_import_entries WHERE import_id = $1 AND position >= $2`+filter+` ORDER BY position LIMIT $3`, id, from, count)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanRow)
}

func scanRow(row pgx.CollectableRow) (Row, error) {
	var r Row
	var duration int64
	var candidates []byte
	err := row.Scan(&r.Position, &r.Entry.Key, &r.Entry.Title, &r.Entry.Artist, &r.Entry.Album, &duration, &r.Entry.ISRC, &r.Status, &r.Item,
		&candidates, &r.Choice, &r.PlaylistEntry)
	if err != nil {
		return r, err
	}
	r.Entry.Duration = time.Duration(duration) * time.Millisecond
	return r, json.Unmarshal(candidates, &r.Candidates)
}

// execer runs statements: the pool, or a transaction.
type execer interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// writeMatches writes what rows were matched to, in one statement.
func writeMatches(ctx context.Context, db execer, id accounts.ID, rows []Row) error {
	if len(rows) == 0 {
		return nil
	}
	positions := make([]int, len(rows))
	statuses := make([]string, len(rows))
	items := make([]*accounts.ID, len(rows))
	candidates := make([]string, len(rows))
	for i, r := range rows {
		positions[i], statuses[i], items[i] = r.Position, r.Status, r.Item
		data, err := json.Marshal(nonNilCandidates(r.Candidates))
		if err != nil {
			return err
		}
		candidates[i] = string(data)
	}
	_, err := db.Exec(ctx, `UPDATE playlist_import_entries e SET status = m.s, item_id = m.i, candidates = m.c::jsonb
		FROM unnest($2::int[], $3::text[], $4::uuid[], $5::text[]) AS m(p, s, i, c)
		WHERE e.import_id = $1 AND e.position = m.p`, id, positions, statuses, items, candidates)
	return err
}

func nonNilCandidates(c []Candidate) []Candidate {
	if c == nil {
		return []Candidate{}
	}
	return c
}
