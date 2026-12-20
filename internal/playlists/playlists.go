// Package playlists keeps the playlists users make of movies and episodes:
// their entries in order, the users they are shared with, and whether every
// user may see them. Each user's watchlist is a playlist too, which
// package watchlist fills and changes (see Playlist.Watchlist).
package playlists

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
)

// ErrNotFound reports a playlist that does not exist.
var ErrNotFound = errors.New("playlist not found")

const (
	// MaxNameLength bounds a playlist's name, in characters, as a
	// collection's.
	MaxNameLength = 500
	// MaxEntries bounds the entries of a playlist.
	MaxEntries = 10_000
	// MaxPerUser bounds the playlists a user owns, their watchlist aside.
	MaxPerUser = 200
)

var (
	// ErrNameTooLong reports a name longer than MaxNameLength.
	ErrNameTooLong = errors.New("playlist name too long")
	// ErrTooManyEntries reports a change that would leave a playlist with
	// more than MaxEntries entries. Nothing of it is kept.
	ErrTooManyEntries = errors.New("too many entries for a playlist")
	// ErrTooMany reports a playlist its owner, who has MaxPerUser, cannot
	// have besides.
	ErrTooMany = errors.New("too many playlists for a user")
	// ErrOwnerOnly reports a change only the playlist's owner may make:
	// opening it to every user, sharing it with a user, or letting one
	// edit it (see Changes.By).
	ErrOwnerOnly = errors.New("only a playlist's owner opens or shares it")
)

// Playlist is a user's ordered list of titles.
type Playlist struct {
	ID    accounts.ID
	Owner accounts.ID
	// Name is empty for a watchlist that keeps the default name, which
	// follows the language of whoever sees it.
	Name string
	// Watchlist is set for the owner's watchlist, whose entries package
	// watchlist changes: movies and episodes, each once.
	Watchlist bool
	// OpenAccess lets every user see the playlist; only its owner and the
	// users shared with to edit change it.
	OpenAccess bool
	// Shares are the users the playlist is shared with; in a listing (see
	// Store.Visible), only the share of the user it was listed for.
	Shares []Share
	// Entries are left out of a listing, until Store.LoadEntries reads
	// them.
	Entries []Entry
	// HasEntries tells a playlist with entries, read or not.
	HasEntries bool
	Created    time.Time
	// LastAdded is when titles were last added, nil before any.
	LastAdded *time.Time
}

// Share gives a user access to a playlist; CanEdit lets them change it.
type Share struct {
	User    accounts.ID
	CanEdit bool
}

// Entry is one place in a playlist. Its identifier is its own, so that the
// same title can appear more than once and be moved or removed alone.
type Entry struct {
	ID   accounts.ID
	Item accounts.ID
}

// Visible reports whether user may see the playlist: its owner, a user it
// is shared with, or anyone when it is open.
func (p Playlist) Visible(user accounts.ID) bool {
	_, shared := p.Share(user)
	return p.OpenAccess || p.Owner == user || shared
}

// Editable reports whether user may change the playlist: its owner, or a
// user it is shared with to edit.
func (p Playlist) Editable(user accounts.ID) bool {
	share, shared := p.Share(user)
	return p.Owner == user || shared && share.CanEdit
}

// Share returns the share of user, if the playlist is shared with them.
func (p Playlist) Share(user accounts.ID) (Share, bool) {
	i := slices.IndexFunc(p.Shares, func(s Share) bool { return s.User == user })
	if i < 0 {
		return Share{}, false
	}
	return p.Shares[i], true
}

// Store keeps playlists in PostgreSQL.
type Store struct {
	db *pgxpool.Pool
}

// New returns a store backed by db.
func New(db *pgxpool.Pool) *Store {
	return &Store{db: db}
}

// Draft is a playlist about to be created.
type Draft struct {
	Owner      accounts.ID
	Name       string
	OpenAccess bool
	Shares     []Share
	Items      []accounts.ID
}

// Create stores a new playlist and returns its identifier. It refuses a
// name or entries past their bounds, and a playlist past those its owner
// may have.
func (s *Store) Create(ctx context.Context, d Draft) (accounts.ID, error) {
	id, _, err := s.CreateWithEntries(ctx, d)
	return id, err
}

// CreateWithEntries creates a playlist as Create does, and returns the
// identifiers of its entries too, in the order of its items.
func (s *Store) CreateWithEntries(ctx context.Context, d Draft) (accounts.ID, []accounts.ID, error) {
	if utf8.RuneCountInString(d.Name) > MaxNameLength {
		return accounts.ID{}, nil, ErrNameTooLong
	}
	if len(d.Items) > MaxEntries {
		return accounts.ID{}, nil, ErrTooManyEntries
	}
	var id accounts.ID
	var entries []accounts.ID
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if room, err := roomFor(ctx, tx, d.Owner); err != nil || !room {
			return cmp.Or(err, ErrTooMany)
		}
		if err := tx.QueryRow(ctx, "INSERT INTO playlists (owner_id, name, open_access) VALUES ($1, $2, $3) RETURNING id",
			d.Owner, d.Name, d.OpenAccess).Scan(&id); err != nil {
			return err
		}
		if err := setShares(ctx, tx, id, d.Owner, d.Shares); err != nil {
			return err
		}
		var err error
		entries, err = insertEntries(ctx, tx, id, d.Items, 0)
		return err
	})
	if err != nil {
		return accounts.ID{}, nil, err
	}
	return id, entries, nil
}

// Sync changes a playlist that follows its source, locked as any change
// is: decide is given the entries the playlist holds, and tells which of
// them to remove and which items to add after the last. record is given
// the identifiers of the entries added, in the order of the items (as
// many as MaxEntries leaves room for), in the same transaction, so that
// the change and what records it apply together. Sync returns them.
func (s *Store) Sync(ctx context.Context, id accounts.ID, decide func(held map[accounts.ID]bool) (remove, add []accounts.ID),
	record func(tx pgx.Tx, added []accounts.ID) error) ([]accounts.ID, error) {
	var added []accounts.ID
	err := s.change(ctx, id, func(tx pgx.Tx, _ accounts.ID) error {
		rows, _ := tx.Query(ctx, "SELECT id FROM playlist_entries WHERE playlist_id = $1", id)
		entries, err := pgx.CollectRows(rows, pgx.RowTo[accounts.ID])
		if err != nil {
			return err
		}
		held := make(map[accounts.ID]bool, len(entries))
		for _, entry := range entries {
			held[entry] = true
		}
		remove, add := decide(held)
		removed := 0
		if len(remove) > 0 {
			tag, err := tx.Exec(ctx, "DELETE FROM playlist_entries WHERE playlist_id = $1 AND id = ANY($2)", id, remove)
			if err != nil {
				return err
			}
			removed = int(tag.RowsAffected())
			if err := CompactEntries(ctx, tx, id); err != nil {
				return err
			}
		}
		count := len(entries) - removed
		add = add[:min(len(add), max(MaxEntries-count, 0))]
		if added, err = insertEntries(ctx, tx, id, add, count); err != nil {
			return err
		}
		return record(tx, added)
	})
	return added, err
}

// roomFor reports whether owner may have one more playlist. It locks
// owner's account until tx ends, so that playlists created at the same
// time count one another.
func roomFor(ctx context.Context, tx pgx.Tx, owner accounts.ID) (bool, error) {
	if _, err := tx.Exec(ctx, "SELECT FROM users WHERE id = $1 FOR NO KEY UPDATE", owner); err != nil {
		return false, err
	}
	var owned int
	err := tx.QueryRow(ctx, "SELECT count(*) FROM playlists WHERE owner_id = $1 AND NOT watchlist", owner).Scan(&owned)
	return owned < MaxPerUser, err
}

// Get returns a playlist.
func (s *Store) Get(ctx context.Context, id accounts.ID) (Playlist, error) {
	found, err := s.load(ctx, "WHERE id = $1", id)
	if err != nil {
		return Playlist{}, err
	}
	if len(found) == 0 {
		return Playlist{}, ErrNotFound
	}
	return found[0], nil
}

// visibleTo selects, on the playlists table, the playlists user $1 may see.
const visibleTo = `owner_id = $1 OR open_access
	OR EXISTS (SELECT 1 FROM playlist_shares WHERE playlist_id = playlists.id AND user_id = $1)`

// Visible lists the playlists user may see, by name, a row each: without
// their entries, which LoadEntries reads for those a caller describes
// (HasEntries tells whether there are any), and with no share but user's
// own.
func (s *Store) Visible(ctx context.Context, user accounts.ID) ([]Playlist, error) {
	rows, _ := s.db.Query(ctx, `SELECT p.id, p.owner_id, coalesce(p.name, ''), p.watchlist, p.open_access, p.created_at, p.last_added_at,
			s.can_edit, EXISTS (SELECT 1 FROM playlist_entries WHERE playlist_id = p.id)
		FROM playlists p LEFT JOIN playlist_shares s ON s.playlist_id = p.id AND s.user_id = $1
		WHERE p.owner_id = $1 OR p.open_access OR s.user_id IS NOT NULL
		ORDER BY lower(p.name), p.id`, user)
	var result []Playlist
	var p Playlist
	var canEdit *bool
	_, err := pgx.ForEachRow(rows, []any{&p.ID, &p.Owner, &p.Name, &p.Watchlist, &p.OpenAccess, &p.Created, &p.LastAdded,
		&canEdit, &p.HasEntries}, func() error {
		p.Shares = nil
		if canEdit != nil {
			p.Shares = []Share{{User: user, CanEdit: *canEdit}}
		}
		result = append(result, p)
		return nil
	})
	return result, err
}

// LoadEntries reads the entries of lists, in order.
func (s *Store) LoadEntries(ctx context.Context, lists []Playlist) error {
	if len(lists) == 0 {
		return nil
	}
	index := make(map[accounts.ID]int, len(lists))
	ids := make([]accounts.ID, len(lists))
	for i := range lists {
		index[lists[i].ID], ids[i] = i, lists[i].ID
		lists[i].Entries, lists[i].HasEntries = nil, false
	}
	var playlist accounts.ID
	var entry Entry
	rows, _ := s.db.Query(ctx, "SELECT playlist_id, id, item_id FROM playlist_entries WHERE playlist_id = ANY($1) ORDER BY position", ids)
	_, err := pgx.ForEachRow(rows, []any{&playlist, &entry.ID, &entry.Item}, func() error {
		p := &lists[index[playlist]]
		p.Entries, p.HasEntries = append(p.Entries, entry), true
		return nil
	})
	return err
}

// Titles lists the titles each of the playlists ids holds, each once, in
// no order: what tells whether a user reaches any of them.
func (s *Store) Titles(ctx context.Context, ids []accounts.ID) (map[accounts.ID][]accounts.ID, error) {
	titles := map[accounts.ID][]accounts.ID{}
	if len(ids) == 0 {
		return titles, nil
	}
	var playlist, item accounts.ID
	rows, _ := s.db.Query(ctx, "SELECT DISTINCT playlist_id, item_id FROM playlist_entries WHERE playlist_id = ANY($1)", ids)
	_, err := pgx.ForEachRow(rows, []any{&playlist, &item}, func() error {
		titles[playlist] = append(titles[playlist], item)
		return nil
	})
	return titles, err
}

// AnyVisible reports whether user may see at least one playlist.
func (s *Store) AnyVisible(ctx context.Context, user accounts.ID) (bool, error) {
	var found bool
	err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM playlists WHERE "+visibleTo+")", user).Scan(&found)
	return found, err
}

// All lists every playlist, by name.
func (s *Store) All(ctx context.Context) ([]Playlist, error) {
	return s.load(ctx, "")
}

// Watchlist returns owner's watchlist; ErrNotFound once they deleted it.
func (s *Store) Watchlist(ctx context.Context, owner accounts.ID) (Playlist, error) {
	found, err := s.load(ctx, "WHERE watchlist AND owner_id = $1", owner)
	if err != nil {
		return Playlist{}, err
	}
	if len(found) == 0 {
		return Playlist{}, ErrNotFound
	}
	return found[0], nil
}

// load reads the playlists a condition on the playlists table selects, by
// name, with their shares and entries.
func (s *Store) load(ctx context.Context, where string, args ...any) ([]Playlist, error) {
	rows, _ := s.db.Query(ctx, "SELECT id, owner_id, coalesce(name, ''), watchlist, open_access, created_at, last_added_at FROM playlists "+
		where+" ORDER BY lower(name), id", args...)
	var result []Playlist
	var p Playlist
	if _, err := pgx.ForEachRow(rows, []any{&p.ID, &p.Owner, &p.Name, &p.Watchlist, &p.OpenAccess, &p.Created, &p.LastAdded}, func() error {
		result = append(result, p)
		return nil
	}); err != nil || len(result) == 0 {
		return result, err
	}
	index := make(map[accounts.ID]int, len(result))
	ids := make([]accounts.ID, len(result))
	for i, p := range result {
		index[p.ID], ids[i] = i, p.ID
	}

	var playlist accounts.ID
	var share Share
	rows, _ = s.db.Query(ctx, "SELECT playlist_id, user_id, can_edit FROM playlist_shares WHERE playlist_id = ANY($1) ORDER BY ordinal", ids)
	if _, err := pgx.ForEachRow(rows, []any{&playlist, &share.User, &share.CanEdit}, func() error {
		result[index[playlist]].Shares = append(result[index[playlist]].Shares, share)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := s.LoadEntries(ctx, result); err != nil {
		return nil, err
	}
	return result, nil
}

// Changes are the parts of a playlist an update replaces; nil parts are
// kept.
type Changes struct {
	Name       *string
	OpenAccess *bool
	Shares     *[]Share
	// Items replaces every entry.
	Items *[]accounts.ID
	// By is who changes the playlist, zero for Polyfin itself. A user it
	// is shared with to edit, not its owner, renames it, replaces its
	// entries and closes it, but opens it to every user, shares it and
	// lets anyone edit it never (ErrOwnerOnly): their Shares change their
	// own share alone, kept, lowered to viewing or left out, and the
	// others' stay as they are, which they are not told of.
	By accounts.ID
}

// Update changes a playlist. A watchlist given an empty name takes the
// default back. It refuses a name past its bound, and more entries than
// MaxEntries, unless the playlist holds as many already: one that held
// more before the bound can be given fewer, never more.
func (s *Store) Update(ctx context.Context, id accounts.ID, c Changes) error {
	if c.Name != nil && utf8.RuneCountInString(*c.Name) > MaxNameLength {
		return ErrNameTooLong
	}
	return s.change(ctx, id, func(tx pgx.Tx, owner accounts.ID) error {
		// An editor's change is checked before anything is written, so
		// that one it may not make changes nothing.
		editor := c.By != (accounts.ID{}) && c.By != owner
		if editor && c.OpenAccess != nil && *c.OpenAccess {
			var open bool
			if err := tx.QueryRow(ctx, "SELECT open_access FROM playlists WHERE id = $1", id).Scan(&open); err != nil {
				return err
			}
			if !open {
				return ErrOwnerOnly
			}
		}
		var own *Share
		if editor && c.Shares != nil {
			var err error
			if own, err = editorShare(ctx, tx, id, c.By, *c.Shares); err != nil {
				return err
			}
		}
		if c.Name != nil {
			if _, err := tx.Exec(ctx, "UPDATE playlists SET name = CASE WHEN watchlist AND $2 = '' THEN NULL ELSE $2 END WHERE id = $1",
				id, *c.Name); err != nil {
				return err
			}
		}
		if c.OpenAccess != nil {
			if _, err := tx.Exec(ctx, "UPDATE playlists SET open_access = $2 WHERE id = $1", id, *c.OpenAccess); err != nil {
				return err
			}
		}
		switch {
		case editor && c.Shares != nil && own == nil:
			if _, err := tx.Exec(ctx, "DELETE FROM playlist_shares WHERE playlist_id = $1 AND user_id = $2", id, c.By); err != nil {
				return err
			}
		case editor && c.Shares != nil:
			if _, err := tx.Exec(ctx, "UPDATE playlist_shares SET can_edit = $3 WHERE playlist_id = $1 AND user_id = $2", id, c.By, own.CanEdit); err != nil {
				return err
			}
		case c.Shares != nil:
			if _, err := tx.Exec(ctx, "DELETE FROM playlist_shares WHERE playlist_id = $1", id); err != nil {
				return err
			}
			if err := setShares(ctx, tx, id, owner, *c.Shares); err != nil {
				return err
			}
		}
		if c.Items != nil {
			if len(*c.Items) > MaxEntries {
				var held int
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM playlist_entries WHERE playlist_id = $1", id).Scan(&held); err != nil {
					return err
				}
				if len(*c.Items) > held {
					return ErrTooManyEntries
				}
			}
			if _, err := tx.Exec(ctx, "DELETE FROM playlist_entries WHERE playlist_id = $1", id); err != nil {
				return err
			}
			_, err := insertEntries(ctx, tx, id, *c.Items, 0)
			return err
		}
		return nil
	})
}

// editorShare checks the shares an editor, not the owner, gives for a
// playlist (see Changes.By), and returns what their own share becomes,
// nil when the list leaves it out. A user the playlist is not shared with,
// or one who may only view it given edit, is ErrOwnerOnly; the others'
// shares named as they are, or lower, stay as they are.
func editorShare(ctx context.Context, tx pgx.Tx, id, editor accounts.ID, shares []Share) (*Share, error) {
	held := map[accounts.ID]bool{}
	var user accounts.ID
	var canEdit bool
	rows, _ := tx.Query(ctx, "SELECT user_id, can_edit FROM playlist_shares WHERE playlist_id = $1", id)
	if _, err := pgx.ForEachRow(rows, []any{&user, &canEdit}, func() error {
		held[user] = canEdit
		return nil
	}); err != nil {
		return nil, err
	}
	var own *Share
	for _, share := range shares {
		edits, shared := held[share.User]
		if !shared || share.CanEdit && !edits {
			return nil, ErrOwnerOnly
		}
		if share.User == editor {
			own = &share
		}
	}
	return own, nil
}

// Add inserts items at position, or after the last entry when position is
// past it; a negative position counts as the first. It adds nothing when
// the playlist would hold more than MaxEntries entries.
func (s *Store) Add(ctx context.Context, id accounts.ID, items []accounts.ID, position int) error {
	if len(items) == 0 {
		return nil
	}
	return s.change(ctx, id, func(tx pgx.Tx, _ accounts.ID) error {
		var count int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM playlist_entries WHERE playlist_id = $1", id).Scan(&count); err != nil {
			return err
		}
		if count+len(items) > MaxEntries {
			return ErrTooManyEntries
		}
		position = min(max(position, 0), count)
		if _, err := tx.Exec(ctx, "UPDATE playlist_entries SET position = position + $3 WHERE playlist_id = $1 AND position >= $2",
			id, position, len(items)); err != nil {
			return err
		}
		_, err := insertEntries(ctx, tx, id, items, position)
		return err
	})
}

// Remove deletes entries; those the playlist does not have are ignored.
func (s *Store) Remove(ctx context.Context, id accounts.ID, entries []accounts.ID) error {
	return s.change(ctx, id, func(tx pgx.Tx, _ accounts.ID) error {
		tag, err := tx.Exec(ctx, "DELETE FROM playlist_entries WHERE playlist_id = $1 AND id = ANY($2)", id, entries)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return CompactEntries(ctx, tx, id)
	})
}

// CompactEntries numbers a locked playlist's entries from zero after a removal.
func CompactEntries(ctx context.Context, tx pgx.Tx, playlist accounts.ID) error {
	_, err := tx.Exec(ctx, `UPDATE playlist_entries e SET position = o.position
		FROM (SELECT id, row_number() OVER (ORDER BY position) - 1 AS position FROM playlist_entries WHERE playlist_id = $1) o
		WHERE e.id = o.id AND e.position <> o.position`, playlist)
	return err
}

// Move places entry just before the entry before, or last when before is
// the zero identifier or no longer in the playlist. An entry the playlist
// does not have is ignored.
func (s *Store) Move(ctx context.Context, id, entry, before accounts.ID) error {
	return s.change(ctx, id, func(tx pgx.Tx, _ accounts.ID) error {
		return MoveEntry(ctx, tx, id, entry, before)
	})
}

// MoveEntry does Move on a playlist already locked by tx. Only positions
// between the old and new one change. Uniqueness is checked at commit.
func MoveEntry(ctx context.Context, tx pgx.Tx, playlist, entry, before accounts.ID) error {
	var from, to int
	err := tx.QueryRow(ctx, `SELECT position, coalesce(
		(SELECT position FROM playlist_entries WHERE playlist_id = $1 AND id = $3),
		(SELECT max(position) + 1 FROM playlist_entries WHERE playlist_id = $1))
		FROM playlist_entries WHERE playlist_id = $1 AND id = $2`, playlist, entry, before).Scan(&from, &to)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	shift := 1
	if from < to {
		to-- // Removing the entry first shifts its destination left.
		shift = -1
	}
	if from == to {
		return nil
	}
	_, err = tx.Exec(ctx, `UPDATE playlist_entries SET position = CASE WHEN id = $2 THEN $3 ELSE position + $4 END
		WHERE playlist_id = $1 AND position BETWEEN $5 AND $6`, playlist, entry, to, shift, min(from, to), max(from, to))
	return err
}

// SetShare shares a playlist with a user, or changes what they may do. Like
// Jellyfin, it puts them last among the playlist's users.
func (s *Store) SetShare(ctx context.Context, id accounts.ID, share Share) error {
	return s.change(ctx, id, func(tx pgx.Tx, owner accounts.ID) error {
		if _, err := tx.Exec(ctx, "DELETE FROM playlist_shares WHERE playlist_id = $1 AND user_id = $2", id, share.User); err != nil {
			return err
		}
		return setShares(ctx, tx, id, owner, []Share{share})
	})
}

// RemoveShare stops sharing a playlist with a user, locked against
// concurrent changes as the others are: a share list replaced meanwhile
// is replaced first, and then loses the share.
func (s *Store) RemoveShare(ctx context.Context, id, user accounts.ID) error {
	return s.change(ctx, id, func(tx pgx.Tx, _ accounts.ID) error {
		_, err := tx.Exec(ctx, "DELETE FROM playlist_shares WHERE playlist_id = $1 AND user_id = $2", id, user)
		return err
	})
}

// Delete deletes a playlist.
func (s *Store) Delete(ctx context.Context, id accounts.ID) error {
	_, err := s.db.Exec(ctx, "DELETE FROM playlists WHERE id = $1", id)
	return err
}

// change runs apply on a playlist, locked against concurrent changes, with
// its owner.
func (s *Store) change(ctx context.Context, id accounts.ID, apply func(pgx.Tx, accounts.ID) error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var owner accounts.ID
		err := tx.QueryRow(ctx, "SELECT owner_id FROM playlists WHERE id = $1 FOR UPDATE", id).Scan(&owner)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return apply(tx, owner)
	})
}

// setShares adds shares after the existing ones. The owner needs none, and
// users that no longer exist are left out; a user named twice keeps the
// last share.
func setShares(ctx context.Context, tx pgx.Tx, id, owner accounts.ID, shares []Share) error {
	users := make([]accounts.ID, 0, len(shares))
	edits := make([]bool, 0, len(shares))
	for i, share := range shares {
		later := slices.ContainsFunc(shares[i+1:], func(s Share) bool { return s.User == share.User })
		if share.User == owner || later {
			continue
		}
		users, edits = append(users, share.User), append(edits, share.CanEdit)
	}
	if len(users) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO playlist_shares (playlist_id, user_id, can_edit)
		SELECT $1, s.user_id, s.can_edit FROM unnest($2::uuid[], $3::boolean[]) WITH ORDINALITY AS s(user_id, can_edit, n)
		JOIN users ON users.id = s.user_id ORDER BY s.n`, id, users, edits)
	return err
}

// insertEntries adds items as entries from position on, which the caller
// left free, and returns their identifiers, in order.
func insertEntries(ctx context.Context, tx pgx.Tx, id accounts.ID, items []accounts.ID, position int) ([]accounts.ID, error) {
	if len(items) == 0 {
		return nil, nil
	}
	rows, _ := tx.Query(ctx, `INSERT INTO playlist_entries (playlist_id, item_id, position)
		SELECT $1, item_id, $3 + n - 1 FROM unnest($2::uuid[]) WITH ORDINALITY AS i(item_id, n) ORDER BY n
		RETURNING id, position`, id, items, position)
	type inserted struct {
		id       accounts.ID
		position int
	}
	made, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (inserted, error) {
		var e inserted
		err := row.Scan(&e.id, &e.position)
		return e, err
	})
	if err != nil {
		return nil, err
	}
	entries := make([]accounts.ID, len(items))
	for _, e := range made {
		entries[e.position-position] = e.id
	}
	if _, err := tx.Exec(ctx, "UPDATE playlists SET last_added_at = now() WHERE id = $1", id); err != nil {
		return nil, err
	}
	return entries, nil
}

// Import brings into owner's account a playlist of another server, which
// server names by its kind and its own identifier, and source names
// there: it adds after the entries of the playlist an earlier import
// brought owner from it the items it does not hold yet, in order, else
// creates one of owner's named name with every item, in order. A
// playlist deleted since is created again. Without items, and none
// brought before, it creates nothing, and returns the zero identifier. It
// reports whether it created the playlist, else how many entries it added
// to the one brought before. The bounds hold here too: the name is cut to
// MaxNameLength, the entries stop at MaxEntries, and an owner who has
// MaxPerUser playlists gets none created.
func (s *Store) Import(ctx context.Context, server, source string, owner accounts.ID, name string,
	items []accounts.ID) (id accounts.ID, created bool, added int, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Locking the playlist keeps it from being changed meanwhile.
		err := tx.QueryRow(ctx, `SELECT p.id FROM imported_playlists i JOIN playlists p ON p.id = i.playlist_id
			WHERE i.server = $1 AND i.source_id = $2 AND i.user_id = $3 FOR UPDATE OF p`, server, source, owner).Scan(&id)
		switch {
		case err == nil:
			rows, _ := tx.Query(ctx, "SELECT item_id FROM playlist_entries WHERE playlist_id = $1", id)
			held, err := pgx.CollectRows(rows, pgx.RowTo[accounts.ID])
			if err != nil {
				return err
			}
			holds := make(map[accounts.ID]bool, len(held))
			for _, item := range held {
				holds[item] = true
			}
			missing := slices.DeleteFunc(slices.Clone(items), func(item accounts.ID) bool { return holds[item] })
			missing = missing[:min(len(missing), max(MaxEntries-len(held), 0))]
			added = len(missing)
			_, err = insertEntries(ctx, tx, id, missing, len(held))
			return err
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		case len(items) == 0:
			return nil
		}
		if room, err := roomFor(ctx, tx, owner); err != nil || !room {
			return err
		}
		if err := tx.QueryRow(ctx, "INSERT INTO playlists (owner_id, name) VALUES ($1, $2) RETURNING id",
			owner, truncate(name, MaxNameLength)).Scan(&id); err != nil {
			return err
		}
		created = true
		if _, err := tx.Exec(ctx, `INSERT INTO imported_playlists (server, source_id, user_id, playlist_id) VALUES ($1, $2, $3, $4)
			ON CONFLICT (server, source_id, user_id) DO UPDATE SET playlist_id = EXCLUDED.playlist_id, imported_at = now()`,
			server, source, owner, id); err != nil {
			return err
		}
		_, err = insertEntries(ctx, tx, id, items[:min(len(items), MaxEntries)], 0)
		return err
	})
	if err != nil {
		return accounts.ID{}, false, 0, err
	}
	return id, created, added, nil
}

// truncate cuts text to its first max characters.
func truncate(text string, max int) string {
	for i := range text {
		if max == 0 {
			return text[:i]
		}
		max--
	}
	return text
}
