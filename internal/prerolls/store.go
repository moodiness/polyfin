package prerolls

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	randv2 "math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
)

// Config are the dependencies of a Store.
type Config struct {
	DB *pgxpool.Pool
	// Folder holds the clips' files; it is made at the first upload.
	Folder string
	// Probe reads the length of the video at path, ErrNotVideo, or an
	// error wrapping it, for a file that is none.
	Probe func(ctx context.Context, path string) (time.Duration, error)
	// Settings are the server's, which tell whether users may turn
	// pre-rolls off.
	Settings func() accounts.Settings
	// Now is the clock, the system's when nil; its location is the
	// server's time zone, which the days of the rules are read in.
	Now func() time.Time
	// Random picks a number in [0, n) for the shuffled rules;
	// math/rand/v2's when nil.
	Random func(n int) int
	Logger *slog.Logger
}

// Store keeps the clips, their files and the rules, and what the rules
// played for each user.
type Store struct {
	cfg Config

	mu sync.Mutex
	// kept is every clip and rule, nil until read or once changed;
	// generation counts the changes, so that what was read while one was
	// made is not kept.
	kept       *snapshot
	generation int
}

// snapshot is every clip, by identifier, and every rule, in order.
type snapshot struct {
	clips map[accounts.ID]Clip
	order []accounts.ID
	rules []Rule
}

// New returns a store of the clips and rules of cfg.DB.
func New(cfg Config) *Store {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Random == nil {
		cfg.Random = randv2.IntN
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	return &Store{cfg: cfg}
}

// Path is where the file of a clip is.
func (s *Store) Path(clip Clip) string { return filepath.Join(s.cfg.Folder, clip.File) }

// Clean removes what uploads cut short left in the folder.
func (s *Store) Clean() error {
	parts, err := filepath.Glob(filepath.Join(s.cfg.Folder, "upload-*.part"))
	if err != nil {
		return err
	}
	for _, part := range parts {
		if err := os.Remove(part); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *Store) changed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kept = nil
	s.generation++
}

// read returns every clip and rule, from memory once read.
func (s *Store) read(ctx context.Context) (*snapshot, error) {
	s.mu.Lock()
	kept, generation := s.kept, s.generation
	s.mu.Unlock()
	if kept != nil {
		return kept, nil
	}
	kept, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation == generation {
		s.kept = kept
	}
	return kept, nil
}

func (s *Store) load(ctx context.Context) (*snapshot, error) {
	kept := &snapshot{clips: map[accounts.ID]Clip{}}
	rows, err := s.cfg.DB.Query(ctx, "SELECT id, name, file, size, runtime_ms, added_at FROM preroll_clips ORDER BY added_at, id")
	if err != nil {
		return nil, err
	}
	clips, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Clip, error) {
		var c Clip
		var runtime int64
		err := row.Scan(&c.ID, &c.Name, &c.File, &c.Size, &runtime, &c.AddedAt)
		c.Runtime = time.Duration(runtime) * time.Millisecond
		return c, err
	})
	if err != nil {
		return nil, err
	}
	for _, c := range clips {
		if _, err := os.Stat(s.Path(c)); err != nil {
			c.Missing = true
		}
		kept.clips[c.ID] = c
		kept.order = append(kept.order, c.ID)
	}
	rows, err = s.cfg.DB.Query(ctx, `SELECT r.id, r.name, r.enabled, r.before, r.genres, r.ratings, coalesce(r.from_day, 0), coalesce(r.to_day, 0),
		r.user_ids, r.group_ids, r.per_play, r.shuffle, r.every_hours,
		coalesce((SELECT array_agg(c.clip_id ORDER BY c.position) FROM preroll_rule_clips c WHERE c.rule_id = r.id), '{}')
		FROM preroll_rules r ORDER BY r.position, r.id`)
	if err != nil {
		return nil, err
	}
	kept.rules, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Rule, error) {
		var r Rule
		var from, to, perPlay int16
		err := row.Scan(&r.ID, &r.Name, &r.Enabled, &r.Before, &r.Genres, &r.Ratings, &from, &to, &r.Users, &r.Groups, &perPlay, &r.Shuffle,
			&r.EveryHours, &r.Clips)
		r.From, r.To, r.PerPlay = int(from), int(to), int(perPlay)
		return r, err
	})
	if err != nil {
		return nil, err
	}
	return kept, nil
}

// Clips lists every clip, in the order they were added.
func (s *Store) Clips(ctx context.Context) ([]Clip, error) {
	kept, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	clips := make([]Clip, 0, len(kept.order))
	for _, id := range kept.order {
		clips = append(clips, kept.clips[id])
	}
	return clips, nil
}

// Clip returns the clip of id, false for none: what plays it, which asks
// for every item it does not know, finds it in memory.
func (s *Store) Clip(ctx context.Context, id accounts.ID) (Clip, bool, error) {
	kept, err := s.read(ctx)
	if err != nil {
		return Clip{}, false, err
	}
	clip, ok := kept.clips[id]
	return clip, ok, nil
}

// Rules lists every rule, in order.
func (s *Store) Rules(ctx context.Context) ([]Rule, error) {
	kept, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	// A caller may edit what it read before saving it. None of the
	// audience or clip slices may alias the live playback rules.
	rules := slices.Clone(kept.rules)
	for i := range rules {
		r := &rules[i]
		r.Genres, r.Ratings = slices.Clone(r.Genres), slices.Clone(r.Ratings)
		r.Users, r.Groups = slices.Clone(r.Users), slices.Clone(r.Groups)
		r.Clips = slices.Clone(r.Clips)
	}
	return rules, nil
}

func (kept *snapshot) available(id accounts.ID) bool {
	c, ok := kept.clips[id]
	return ok && !c.Missing
}

// playable lists the clips of rule that have a file, in order.
func (kept *snapshot) playable(rule Rule) []Clip {
	clips := make([]Clip, 0, len(rule.Clips))
	for _, id := range rule.Clips {
		if clip, ok := kept.clips[id]; ok && !clip.Missing {
			clips = append(clips, clip)
		}
	}
	return clips
}

func newID() accounts.ID {
	var id accounts.ID
	_, _ = rand.Read(id[:])
	return id
}

// AddClip keeps the video body holds, uploaded as filename, as a clip
// named name, or after its file when name is empty. The file must be a
// video ffprobe reads, of one of Extensions.
func (s *Store) AddClip(ctx context.Context, name, filename string, body io.Reader) (Clip, error) {
	extension := strings.ToLower(filepath.Ext(filename))
	if !slices.Contains(Extensions, extension) {
		return Clip{}, ErrUnsupportedFile
	}
	if strings.TrimSpace(name) == "" {
		base := strings.TrimSuffix(filepath.Base(strings.ReplaceAll(filename, `\`, "/")), filepath.Ext(filename))
		// A file's name may hold any space, or run long: the clip takes
		// what a name may hold.
		base = strings.Map(func(r rune) rune {
			switch {
			case unicode.IsSpace(r):
				return ' '
			case !unicode.IsPrint(r):
				return -1
			}
			return r
		}, base)
		if runes := []rune(strings.TrimSpace(base)); len(runes) > MaxNameLength {
			base = string(runes[:MaxNameLength])
		}
		name = base
	}
	name, ok := validName(name)
	if !ok {
		return Clip{}, InvalidError{"invalid_name"}
	}
	clips, err := s.Clips(ctx)
	if err != nil {
		return Clip{}, err
	}
	if len(clips) >= MaxClips {
		return Clip{}, ErrTooManyClips
	}
	if err := os.MkdirAll(s.cfg.Folder, 0o750); err != nil {
		return Clip{}, err
	}
	part, err := os.CreateTemp(s.cfg.Folder, "upload-*.part")
	if err != nil {
		return Clip{}, err
	}
	kept := false
	defer func() {
		if !kept {
			_ = os.Remove(part.Name())
		}
	}()
	size, err := io.Copy(part, body)
	if closed := part.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return Clip{}, err
	}
	if size == 0 {
		return Clip{}, ErrNotVideo
	}
	runtime, err := s.cfg.Probe(ctx, part.Name())
	if err != nil {
		if ctx.Err() == nil {
			s.cfg.Logger.Info("An uploaded clip was refused: it is no video ffprobe reads", "error", err)
		}
		return Clip{}, fmt.Errorf("%w: %v", ErrNotVideo, err)
	}
	if runtime <= 0 {
		return Clip{}, ErrNotVideo
	}
	clip := Clip{ID: newID(), Name: name, Size: size, Runtime: runtime.Truncate(time.Millisecond)}
	clip.File = clip.ID.String() + extension
	if err := os.Rename(part.Name(), s.Path(clip)); err != nil {
		return Clip{}, err
	}
	kept = true
	err = s.cfg.DB.QueryRow(ctx, `INSERT INTO preroll_clips (id, name, file, size, runtime_ms) VALUES ($1, $2, $3, $4, $5) RETURNING added_at`,
		clip.ID, clip.Name, clip.File, clip.Size, max(clip.Runtime.Milliseconds(), 1)).Scan(&clip.AddedAt)
	s.changed()
	if err != nil {
		_ = os.Remove(s.Path(clip))
		return Clip{}, err
	}
	return clip, nil
}

// RenameClip names a clip anew.
func (s *Store) RenameClip(ctx context.Context, id accounts.ID, name string) (Clip, error) {
	name, ok := validName(name)
	if !ok {
		return Clip{}, InvalidError{"invalid_name"}
	}
	tag, err := s.cfg.DB.Exec(ctx, "UPDATE preroll_clips SET name = $2 WHERE id = $1", id, name)
	s.changed()
	if err != nil {
		return Clip{}, err
	}
	if tag.RowsAffected() == 0 {
		return Clip{}, ErrNotFound
	}
	clip, _, err := s.Clip(ctx, id)
	return clip, err
}

// DeleteClip deletes a clip and its file; its rules no longer play it.
func (s *Store) DeleteClip(ctx context.Context, id accounts.ID) error {
	var file string
	err := s.cfg.DB.QueryRow(ctx, "DELETE FROM preroll_clips WHERE id = $1 RETURNING file", id).Scan(&file)
	s.changed()
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(s.cfg.Folder, file)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.cfg.Logger.Warn("The file of a deleted clip could not be removed", "file", file, "error", err)
	}
	return nil
}

// CreateRule saves a new rule, last in order.
func (s *Store) CreateRule(ctx context.Context, rule Rule) (Rule, error) {
	rule, err := checked(rule)
	if err != nil {
		return Rule{}, err
	}
	rule.ID = newID()
	err = pgx.BeginFunc(ctx, s.cfg.DB, func(tx pgx.Tx) error {
		// One rule is made at a time, so that two get no same position.
		if _, err := tx.Exec(ctx, "LOCK TABLE preroll_rules IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		var count, position int
		if err := tx.QueryRow(ctx, "SELECT count(*), coalesce(max(position) + 1, 0) FROM preroll_rules").Scan(&count, &position); err != nil {
			return err
		}
		if count >= MaxRules {
			return ErrTooManyRules
		}
		if _, err := tx.Exec(ctx, `INSERT INTO preroll_rules (id, position, name, enabled, before, per_play, shuffle, every_hours)
			VALUES ($1, $2, '-', true, 'both', 1, true, 0)`, rule.ID, position); err != nil {
			return err
		}
		return saveRule(ctx, tx, rule)
	})
	s.changed()
	if err != nil {
		return Rule{}, err
	}
	return rule, nil
}

// UpdateRule saves a rule that exists, in its place.
func (s *Store) UpdateRule(ctx context.Context, rule Rule) (Rule, error) {
	rule, err := checked(rule)
	if err != nil {
		return Rule{}, err
	}
	err = pgx.BeginFunc(ctx, s.cfg.DB, func(tx pgx.Tx) error { return saveRule(ctx, tx, rule) })
	s.changed()
	if err != nil {
		return Rule{}, err
	}
	return rule, nil
}

// saveRule writes a checked rule over its row, and its clips, which must
// all be clips of the server.
func saveRule(ctx context.Context, tx pgx.Tx, rule Rule) error {
	var from, to *int
	if rule.From != 0 {
		from, to = &rule.From, &rule.To
	}
	tag, err := tx.Exec(ctx, `UPDATE preroll_rules SET name = $2, enabled = $3, before = $4, genres = $5, ratings = $6, from_day = $7, to_day = $8,
		user_ids = $9, group_ids = $10, per_play = $11, shuffle = $12, every_hours = $13 WHERE id = $1`,
		rule.ID, rule.Name, rule.Enabled, rule.Before, rule.Genres, rule.Ratings, from, to, rule.Users, rule.Groups, rule.PerPlay, rule.Shuffle,
		rule.EveryHours)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, "DELETE FROM preroll_rule_clips WHERE rule_id = $1", rule.ID); err != nil {
		return err
	}
	tag, err = tx.Exec(ctx, `INSERT INTO preroll_rule_clips (rule_id, clip_id, position)
		SELECT $1, c.id, n.position FROM unnest($2::uuid[]) WITH ORDINALITY AS n (id, position) JOIN preroll_clips c ON c.id = n.id`,
		rule.ID, rule.Clips)
	if err != nil {
		return err
	}
	if int(tag.RowsAffected()) != len(rule.Clips) {
		return InvalidError{"invalid_clips"}
	}
	return nil
}

// DeleteRule deletes a rule.
func (s *Store) DeleteRule(ctx context.Context, id accounts.ID) error {
	tag, err := s.cfg.DB.Exec(ctx, "DELETE FROM preroll_rules WHERE id = $1", id)
	s.changed()
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// OrderRules puts the rules in the order of ids, which names each once.
func (s *Store) OrderRules(ctx context.Context, ids []accounts.ID) error {
	err := pgx.BeginFunc(ctx, s.cfg.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "LOCK TABLE preroll_rules IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT id FROM preroll_rules")
		if err != nil {
			return err
		}
		all, err := pgx.CollectRows(rows, pgx.RowTo[accounts.ID])
		if err != nil {
			return err
		}
		if len(ids) != len(all) {
			return ErrInvalidOrder
		}
		remaining := make(map[accounts.ID]bool, len(all))
		for _, id := range all {
			remaining[id] = true
		}
		for _, id := range ids {
			if !remaining[id] {
				return ErrInvalidOrder
			}
			delete(remaining, id)
		}
		_, err = tx.Exec(ctx, `UPDATE preroll_rules r SET position = n.position FROM unnest($1::uuid[]) WITH ORDINALITY AS n (id, position)
			WHERE r.id = n.id`, ids)
		return err
	})
	s.changed()
	return err
}

// Play chooses the clips to play before user's play of title, and keeps
// what the rule that plays them played for the user: when, and its clip
// in turn after them.
func (s *Store) Play(ctx context.Context, user accounts.User, title Title) (Choice, error) {
	return s.choose(ctx, user, title, s.cfg.Now(), true)
}

// Test tells what Play would choose for user's play of title on the day
// of at, the clips in turn included, keeping nothing.
func (s *Store) Test(ctx context.Context, user accounts.User, title Title, at time.Time) (Choice, error) {
	return s.choose(ctx, user, title, at, false)
}

func (s *Store) choose(ctx context.Context, user accounts.User, title Title, now time.Time, keep bool) (Choice, error) {
	kept, err := s.read(ctx)
	if err != nil {
		return Choice{}, err
	}
	var choice Choice
	if s.cfg.Settings().PrerollsOptional && user.PrerollsOff {
		choice.OptedOut = true
	}
	// A play the user turned pre-rolls off for reads nothing more; a test
	// still tells what each rule would do.
	if len(kept.rules) == 0 || choice.OptedOut && keep {
		return choice, nil
	}
	if !keep {
		plays, err := s.plays(ctx, s.cfg.DB, user.ID)
		if err != nil {
			return Choice{}, err
		}
		choice, _ = s.decide(kept, plays, choice, user, title, now)
		return choice, nil
	}
	// The user's plays wait for one another from reading what the rules
	// played to keeping it, so that two at once never both pass a rule's
	// wait nor take the same clip in turn.
	var keepErr error
	err = pgx.BeginFunc(ctx, s.cfg.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", "prerolls:"+user.ID.String()); err != nil {
			return err
		}
		plays, err := s.plays(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		var next int
		choice, next = s.decide(kept, plays, choice, user, title, now)
		if choice.Rule == nil {
			return nil
		}
		_, keepErr = tx.Exec(ctx, `INSERT INTO preroll_plays (user_id, rule_id, played_at, next_clip) VALUES ($1, $2, $3, $4)
			ON CONFLICT (user_id, rule_id) DO UPDATE SET played_at = excluded.played_at, next_clip = excluded.next_clip`,
			user.ID, *choice.Rule, now, next)
		return nil
	})
	if keepErr != nil {
		// A rule deleted meanwhile, or a user: what plays still does.
		if !errors.Is(keepErr, context.Canceled) {
			s.cfg.Logger.Warn("What a pre-roll rule played could not be kept", "error", keepErr)
		}
		return choice, nil
	}
	if err != nil {
		return Choice{}, err
	}
	return choice, nil
}

// decide judges every rule for a play from what the rules played for the
// user, and tells the clip in turn after the chosen ones.
func (s *Store) decide(kept *snapshot, plays map[accounts.ID]*played, choice Choice, user accounts.User, title Title, now time.Time) (Choice, int) {
	local := now.In(s.cfg.Now().Location())
	next := 0
	choice.Verdicts = make([]Verdict, 0, len(kept.rules))
	for _, rule := range kept.rules {
		// All verdicts need to know whether any clip exists. Only the
		// winning rule needs a full list for rotation or shuffling.
		available := slices.ContainsFunc(rule.Clips, kept.available)
		last := plays[rule.ID]
		reasons, nextAt := judge(rule, available, user, title, local, last)
		if len(reasons) == 0 && choice.Rule != nil {
			reasons = []string{ReasonEarlier}
		}
		choice.Verdicts = append(choice.Verdicts, Verdict{Rule: rule.ID, Reasons: reasons, NextAt: nextAt})
		if len(reasons) == 0 {
			from := 0
			if last != nil {
				from = last.next
			}
			choice.Rule = new(rule.ID)
			choice.Clips, next = pick(kept.playable(rule), rule.PerPlay, rule.Shuffle, from, s.cfg.Random)
		}
	}
	if choice.OptedOut {
		choice.Rule, choice.Clips = nil, nil
	}
	return choice, next
}

// querier reads rows, from the pool or a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// plays tells, by rule, what the rules played for a user.
func (s *Store) plays(ctx context.Context, q querier, user accounts.ID) (map[accounts.ID]*played, error) {
	rows, err := q.Query(ctx, "SELECT rule_id, played_at, next_clip FROM preroll_plays WHERE user_id = $1", user)
	if err != nil {
		return nil, err
	}
	plays := map[accounts.ID]*played{}
	var rule accounts.ID
	var p played
	_, err = pgx.ForEachRow(rows, []any{&rule, &p.at, &p.next}, func() error {
		plays[rule] = &played{at: p.at, next: p.next}
		return nil
	})
	return plays, err
}
