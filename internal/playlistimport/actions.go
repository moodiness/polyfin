package playlistimport

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playlists"
)

// reach returns an import by may see and change: their own playlist's,
// or any for an administrator. ErrNotFound for any other.
func (s *Service) reach(ctx context.Context, by accounts.User, id accounts.ID) (Import, error) {
	// A sync may commit and release the import after the SELECT took
	// its snapshot. Keep polling if it was active at either end of the read.
	started := s.current(id) == syncing
	imp, err := s.load(ctx, id)
	if err != nil {
		return Import{}, err
	}
	if imp.User != by.ID && !by.IsAdministrator {
		return Import{}, ErrNotFound
	}
	imp.Syncing = imp.State == StateSaved && (started || s.current(id) == syncing)
	return imp, nil
}

// List lists the imports of by's playlists, and those by started for
// other users, the latest first.
func (s *Service) List(ctx context.Context, by accounts.User) ([]Import, error) {
	// As in reach, sample both sides of the query, once for the whole list.
	active := make(map[accounts.ID]bool)
	s.addSyncs(active)
	rows, err := s.db.Query(ctx, "SELECT "+importColumns+" WHERE i.user_id = $1 OR i.started_by = $1 ORDER BY i.created_at DESC, i.id", by.ID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Import, error) { return scanImport(row) })
	if err != nil {
		return nil, err
	}
	s.addSyncs(active)
	for i := range list {
		list[i].Syncing = list[i].State == StateSaved && active[list[i].ID]
	}
	return list, nil
}

// Get returns an import by may see.
func (s *Service) Get(ctx context.Context, by accounts.User, id accounts.ID) (Import, error) {
	return s.reach(ctx, by, id)
}

// Filters of the entries listed.
const (
	FilterAll      = ""
	FilterMatched  = StatusMatched
	FilterLikely   = StatusLikely
	FilterNotFound = StatusNotFound
	FilterLeftOut  = ChoiceLeftOut
)

// Entries lists the entries of an import by may see that filter keeps,
// from offset, limit at most, in order, and counts them all.
func (s *Service) Entries(ctx context.Context, by accounts.User, id accounts.ID, filter string, offset, limit int) ([]Row, int, error) {
	if _, err := s.reach(ctx, by, id); err != nil {
		return nil, 0, err
	}
	where := "import_id = $1"
	switch filter {
	case FilterAll:
	case FilterMatched, FilterLikely, FilterNotFound:
		where += " AND status = '" + filter + "' AND choice <> 'left_out'"
	case FilterLeftOut:
		where += " AND choice = 'left_out'"
	default:
		return nil, 0, ErrState
	}
	var total int
	if err := s.db.QueryRow(ctx, "SELECT count(*) FROM playlist_import_entries WHERE "+where, id).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, `SELECT position, key, title, artist, album, duration_ms, isrc, coalesce(status, ''), item_id, candidates,
			choice, entry_id
		FROM playlist_import_entries WHERE `+where+` ORDER BY position OFFSET $2 LIMIT $3`, id, max(offset, 0), max(limit, 0))
	if err != nil {
		return nil, 0, err
	}
	list, err := pgx.CollectRows(rows, scanRow)
	return list, total, err
}

// Choice is what a user decides of an entry: the candidate Item, or to
// leave it out (LeftOut), or neither, to take the song it matched back.
type Choice struct {
	Item    *accounts.ID
	LeftOut bool
}

// Choose records by's choice for the entry at position of an import
// ready to save. The song picked is one of its candidates, or a song the
// import's user reaches that a search found (see Search), which becomes
// its candidate found by hand, in place of the one before.
func (s *Service) Choose(ctx context.Context, by accounts.User, id accounts.ID, position int, c Choice) (Row, error) {
	imp, err := s.reach(ctx, by, id)
	if err != nil {
		return Row{}, err
	}
	if imp.State != StateReady {
		return Row{}, ErrState
	}
	rows, err := s.rows(ctx, id, position, 1, false)
	if err != nil {
		return Row{}, err
	}
	if len(rows) == 0 || rows[0].Position != position {
		return Row{}, ErrNotFound
	}
	r := rows[0]
	switch {
	case c.LeftOut:
		r.Choice = ChoiceLeftOut
	case c.Item != nil:
		if !slices.ContainsFunc(r.Candidates, func(candidate Candidate) bool { return candidate.Item == *c.Item }) {
			found, err := s.searched(ctx, imp, *c.Item)
			if err != nil {
				return Row{}, err
			}
			r.Candidates = append(slices.DeleteFunc(r.Candidates, func(candidate Candidate) bool { return candidate.Match == MatchSearched }),
				found)
		}
		r.Item, r.Choice = c.Item, ChoicePicked
	default:
		r.Item, r.Choice = nil, ""
		if len(r.Candidates) > 0 && (r.Candidates[0].Match == StatusMatched || r.Candidates[0].Match == StatusLikely) {
			r.Item = &r.Candidates[0].Item
		}
	}
	candidates, err := json.Marshal(nonNilCandidates(r.Candidates))
	if err != nil {
		return Row{}, err
	}
	tag, err := s.db.Exec(ctx, `UPDATE playlist_import_entries SET item_id = $3, choice = $4, candidates = $5::jsonb
		WHERE import_id = $1 AND position = $2 AND EXISTS (SELECT FROM playlist_imports WHERE id = $1 AND state = 'ready')`,
		id, position, r.Item, r.Choice, string(candidates))
	if err != nil {
		return Row{}, err
	}
	if tag.RowsAffected() == 0 {
		return Row{}, ErrState
	}
	return r, nil
}

// Save saves an import ready as its user's playlist, named name (the
// import's name when empty), with the songs of its entries included, in
// order, following its source as follow tells. It records the import in
// the activity log.
func (s *Service) Save(ctx context.Context, by accounts.User, id accounts.ID, name, follow string) (Import, error) {
	imp, err := s.reach(ctx, by, id)
	if err != nil {
		return Import{}, err
	}
	if imp.State != StateReady || !validFollow(imp.Source, follow) {
		return Import{}, ErrState
	}
	if follow != FollowNone && throughAnother(imp, by) {
		return Import{}, ErrForbidden
	}
	if _, ok := s.claim(id, saving); !ok {
		return Import{}, ErrState
	}
	defer s.release(id)
	rows, err := s.rows(ctx, id, 0, MaxEntries+1, false)
	if err != nil {
		return Import{}, err
	}
	var items []accounts.ID
	var included []int
	unmatched := 0
	for i, r := range rows {
		switch {
		case r.Included():
			items, included = append(items, *r.Item), append(included, i)
		case r.Choice != ChoiceLeftOut:
			unmatched++
		}
	}
	name = truncate(cmpOr(name, imp.Name), playlists.MaxNameLength)
	playlist, entries, err := s.playlists.CreateWithEntries(ctx, playlists.Draft{Owner: imp.User, Name: name, Items: items})
	if errors.Is(err, playlists.ErrTooMany) {
		return Import{}, failure(ProblemTooMany, "the user has as many playlists as they may")
	}
	if err != nil {
		return Import{}, err
	}
	positions := make([]int, len(included))
	for i, at := range included {
		positions[i] = rows[at].Position
	}
	now := s.now()
	tag, err := s.db.Exec(ctx, `WITH linked AS (
			UPDATE playlist_import_entries e SET entry_id = l.entry FROM unnest($2::int[], $3::uuid[]) AS l(position, entry)
			WHERE e.import_id = $1 AND e.position = l.position)
		UPDATE playlist_imports SET state = 'saved', playlist_id = $4, name = $5, follow = $6, synced_at = $7, sync_added = $8,
			sync_removed = 0, sync_unmatched = $9, sync_problem = '', next_sync_at = $10
		WHERE id = $1 AND state = 'ready'`,
		id, positions, entries, playlist, name, follow, now, len(items), unmatched, nextSync(follow, now))
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrState
	}
	if err != nil {
		if dropped := s.playlists.Delete(context.WithoutCancel(ctx), playlist); dropped != nil {
			s.logger.Warn("A playlist imported but not saved could not be deleted", "error", dropped)
		}
		return Import{}, err
	}
	owner := by
	if imp.User != by.ID {
		owner = accounts.User{ID: imp.User, Name: imp.UserName}
	}
	s.activity.PlaylistImported(ctx, by, owner, name, len(items))
	s.wakeSyncs()
	return s.reach(ctx, by, id)
}

// validFollow reports whether an import of source may follow it so.
func validFollow(source, follow string) bool {
	switch follow {
	case FollowNone:
		return true
	case FollowDaily, FollowWeekly:
		return source != SourceFile
	}
	return false
}

// throughAnother reports a Spotify import that reads another account
// than by's: one an administrator made for a user follows Spotify only
// as the administrator has it follow, through their own account.
func throughAnother(imp Import, by accounts.User) bool {
	return imp.Source == SourceSpotify && (imp.StartedBy == nil || *imp.StartedBy != by.ID)
}

// period is the time between two syncs.
func period(follow string) time.Duration {
	if follow == FollowWeekly {
		return 7 * 24 * time.Hour
	}
	return 24 * time.Hour
}

// nextSync is when a playlist that follows its source so, synced at,
// syncs next; nil when it does not follow it.
func nextSync(follow string, at time.Time) *time.Time {
	if follow == FollowNone {
		return nil
	}
	return new(at.Add(period(follow)))
}

// Follow has a saved playlist follow its source, daily or weekly, or no
// longer (FollowNone, Stop following). It syncs next a period after its
// last sync, at once when that is past.
func (s *Service) Follow(ctx context.Context, by accounts.User, id accounts.ID, follow string) (Import, error) {
	imp, err := s.reach(ctx, by, id)
	if err != nil {
		return Import{}, err
	}
	if imp.State != StateSaved || !validFollow(imp.Source, follow) {
		return Import{}, ErrState
	}
	if follow != FollowNone && throughAnother(imp, by) {
		return Import{}, ErrForbidden
	}
	if _, err := s.db.Exec(ctx, "UPDATE playlist_imports SET follow = $2, next_sync_at = $3 WHERE id = $1",
		id, follow, nextSync(follow, cmpOr(deref(imp.SyncedAt), s.now()))); err != nil {
		return Import{}, err
	}
	s.wakeSyncs()
	return s.reach(ctx, by, id)
}

func deref(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// SyncNow syncs a saved playlist with its source in the background (Sync
// now), whether it follows it or not.
func (s *Service) SyncNow(ctx context.Context, by accounts.User, id accounts.ID) (Import, error) {
	imp, err := s.reach(ctx, by, id)
	if err != nil {
		return Import{}, err
	}
	if imp.State != StateSaved || imp.Source == SourceFile {
		return Import{}, ErrState
	}
	if throughAnother(imp, by) {
		return Import{}, ErrForbidden
	}
	s.goSync(id, true)
	return s.reach(ctx, by, id)
}

// Delete forgets an import, and stops its work: a preview is dropped; a
// saved playlist stays, no longer following its source.
func (s *Service) Delete(ctx context.Context, by accounts.User, id accounts.ID) error {
	if _, err := s.reach(ctx, by, id); err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, "DELETE FROM playlist_imports WHERE id = $1", id); err != nil {
		return err
	}
	s.stop(id)
	return nil
}

// wakeSyncs has the loop look for the syncs due now.
func (s *Service) wakeSyncs() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// syncLoop syncs the playlists due, every syncCheck and when woken.
func (s *Service) syncLoop() {
	ticker := time.NewTicker(syncCheck)
	defer ticker.Stop()
	for {
		rows, err := s.db.Query(s.ctx, `SELECT id FROM playlist_imports WHERE follow <> '' AND state = 'saved' AND next_sync_at <= $1
			ORDER BY next_sync_at LIMIT 20`, s.now())
		var due []accounts.ID
		if err == nil {
			due, err = pgx.CollectRows(rows, pgx.RowTo[accounts.ID])
		}
		if err != nil && s.ctx.Err() == nil {
			s.logger.Warn("The playlists due to sync could not be read", "error", err)
		}
		for _, id := range due {
			s.goSync(id, false)
		}
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

// goSync syncs a playlist in the background, unless it syncs already. A
// sync that fails for another reason than its source is recorded as an
// internal problem, and the next is due a period later, as when its
// source fails.
func (s *Service) goSync(id accounts.ID, byHand bool) {
	ctx, ok := s.claim(id, syncing)
	if !ok {
		return
	}
	s.wg.Go(func() {
		defer s.release(id)
		ctx := library.Background(ctx)
		free, err := s.turn(ctx)
		if err != nil {
			return
		}
		defer free()
		now := s.now()
		if err := s.sync(ctx, id, now, byHand); err != nil && ctx.Err() == nil {
			s.logger.Warn("A playlist could not be synced with its source", "import", id.String(), "error", err)
			if err := s.recordFailure(ctx, id, now, ProblemInternal); err != nil {
				s.logger.Warn("A playlist's failed sync could not be recorded", "import", id.String(), "error", err)
			}
		}
	})
}

// nextSyncAt is when a playlist syncs next as it follows its source now,
// in SQL, $2 being when it synced: what the row says at the update, as
// the user may change it while a sync runs.
const nextSyncAt = "CASE follow WHEN '" + FollowDaily + "' THEN $2::timestamptz + interval '24 hours' WHEN '" + FollowWeekly +
	"' THEN $2::timestamptz + interval '168 hours' END"

// recordFailure records a sync at that failed with problem.
func (s *Service) recordFailure(ctx context.Context, id accounts.ID, at time.Time, problem string) error {
	_, err := s.db.Exec(ctx, `UPDATE playlist_imports SET synced_at = $2, sync_added = 0, sync_removed = 0, sync_problem = $3,
		next_sync_at = `+nextSyncAt+` WHERE id = $1`, id, at, problem)
	return err
}

// sync reads a saved playlist's source again and brings the playlist in
// step (see the package's comment), then records the sync, at now. A
// source that fails is recorded as the sync's problem, and the next is
// due a period later all the same.
func (s *Service) sync(ctx context.Context, id accounts.ID, now time.Time, byHand bool) error {
	imp, err := s.load(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if imp.State != StateSaved || imp.Playlist == nil || imp.Source == SourceFile {
		return nil
	}
	// The user may have stopped following while this sync waited its turn.
	if !byHand && imp.Follow == FollowNone {
		return nil
	}
	owner, err := s.accounts.User(ctx, imp.User)
	if err != nil {
		return err
	}
	listing, err := s.read(ctx, imp, imp.StartedBy)
	if err == nil && len(listing.Entries) == 0 {
		err = failure(ProblemEmpty, "the source lists no song")
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		problem := problemOf(err)
		if problem == ProblemNotFound {
			// The playlist was found when imported.
			problem = ProblemPlaylistGone
		}
		if err := s.recordFailure(ctx, id, now, problem); err != nil {
			return err
		}
		s.activity.PlaylistSyncFailed(ctx, owner, imp.Name)
		if problem == ProblemInternal {
			s.logger.Warn("A playlist's source could not be read", "import", id.String(), "error", err)
		}
		return nil
	}
	old, err := s.rows(ctx, id, 0, MaxEntries+1, false)
	if err != nil {
		return err
	}
	byKey := make(map[string]Row, len(old))
	for _, r := range old {
		byKey[r.Entry.Key] = r
	}
	rows := make([]Row, len(listing.Entries))
	changed := len(old) != len(rows)
	var rematch []int
	for i, e := range listing.Entries {
		r, known := byKey[e.Key]
		changed = changed || !known || r.Position != i || r.Entry != e
		r.Position, r.Entry = i, e
		rows[i] = r
		// New entries, and those no song matched yet, are matched: a song
		// may have come since.
		if !known || r.Choice == "" && r.Item == nil {
			rematch = append(rematch, i)
		}
	}
	entries := make([]Entry, len(rematch))
	for i, at := range rematch {
		entries[i] = rows[at].Entry
	}
	results, err := s.match(ctx, owner, entries, func(int) {})
	if err != nil {
		return err
	}
	for i, at := range rematch {
		rows[at].Status, rows[at].Item, rows[at].Candidates = results[i].Status, results[i].Item, results[i].Candidates
	}
	listed := make(map[string]bool, len(rows))
	for _, r := range rows {
		listed[r.Entry.Key] = true
	}
	var removed int
	var adding []int
	added, err := s.playlists.Sync(ctx, *imp.Playlist, func(held map[accounts.ID]bool) (remove, add []accounts.ID) {
		// An entry gone from the source goes, unless the user picked its
		// song.
		for _, r := range old {
			if !listed[r.Entry.Key] && r.PlaylistEntry != nil && held[*r.PlaylistEntry] && r.Choice != ChoicePicked {
				remove = append(remove, *r.PlaylistEntry)
			}
		}
		removed = len(remove)
		adding = adding[:0]
		for i := range rows {
			r := &rows[i]
			// An entry the user removed from the playlist stays out.
			if r.PlaylistEntry != nil && !held[*r.PlaylistEntry] {
				r.PlaylistEntry, r.Choice = nil, ChoiceLeftOut
				changed = true
			}
			if r.PlaylistEntry == nil && r.Included() {
				add, adding = append(add, *r.Item), append(adding, i)
			}
		}
		return remove, add
	}, func(tx pgx.Tx, added []accounts.ID) error {
		// The import's entries name the playlist's entries they became, in
		// the playlist's transaction: a sync that fails changes neither.
		for i, entry := range added {
			rows[adding[i]].PlaylistEntry = &entry
		}
		unmatched := 0
		for _, r := range rows {
			if r.Item == nil && r.Choice != ChoiceLeftOut {
				unmatched++
			}
		}
		if changed || len(rematch) > 0 || len(added) > 0 {
			if _, err := tx.Exec(ctx, "DELETE FROM playlist_import_entries WHERE import_id = $1", id); err != nil {
				return err
			}
			if err := insertRows(ctx, tx, id, rows); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE playlist_imports SET synced_at = $2, sync_added = $3, sync_removed = $4, sync_unmatched = $5,
			sync_problem = '', next_sync_at = `+nextSyncAt+`, total = $6, done = $6 WHERE id = $1`,
			id, now, len(added), removed, unmatched, len(rows))
		return err
	})
	if errors.Is(err, playlists.ErrNotFound) {
		// The playlist was deleted, and its import with it.
		return nil
	}
	if err != nil {
		return err
	}
	if byHand || len(added) > 0 || removed > 0 {
		s.activity.PlaylistSynced(ctx, owner, imp.Name, len(added), removed)
	}
	return nil
}

// insertRows writes rows whole, in one statement.
func insertRows(ctx context.Context, tx pgx.Tx, id accounts.ID, rows []Row) error {
	if len(rows) == 0 {
		return nil
	}
	n := len(rows)
	positions, durations := make([]int, n), make([]int64, n)
	keys, titles, artists, albums, isrcs, statuses, choices, candidates := make([]string, n), make([]string, n), make([]string, n),
		make([]string, n), make([]string, n), make([]*string, n), make([]string, n), make([]string, n)
	items, entries := make([]*accounts.ID, n), make([]*accounts.ID, n)
	for i, r := range rows {
		positions[i], durations[i] = r.Position, r.Entry.Duration.Milliseconds()
		keys[i], titles[i], artists[i], albums[i], isrcs[i] = r.Entry.Key, r.Entry.Title, r.Entry.Artist, r.Entry.Album, r.Entry.ISRC
		if r.Status != "" {
			statuses[i] = &r.Status
		}
		choices[i], items[i], entries[i] = r.Choice, r.Item, r.PlaylistEntry
		data, err := json.Marshal(nonNilCandidates(r.Candidates))
		if err != nil {
			return err
		}
		candidates[i] = string(data)
	}
	_, err := tx.Exec(ctx, `INSERT INTO playlist_import_entries (import_id, position, key, title, artist, album, duration_ms, isrc, status,
			item_id, candidates, choice, entry_id)
		SELECT $1, p, k, t, a, al, d, i, s, it, c::jsonb, ch, en
		FROM unnest($2::int[], $3::text[], $4::text[], $5::text[], $6::text[], $7::bigint[], $8::text[], $9::text[], $10::uuid[],
			$11::text[], $12::text[], $13::uuid[]) AS r(p, k, t, a, al, d, i, s, it, c, ch, en)`,
		id, positions, keys, titles, artists, albums, durations, isrcs, statuses, items, candidates, choices, entries)
	return err
}
