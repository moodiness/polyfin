// Package transcribe makes subtitles by speech recognition: a user asks
// for one of a version in a language, from their apps' subtitle search,
// and Polyfin sends the version's audio, in chunks, to the speech
// recognition endpoint an administrator set (see Endpoint), then keeps the
// subtitle it joins from the segments heard, for that version. The jobs
// run in the background, as many at once as the settings allow; one done,
// waiting or running for a version and a language is never made again.
// Subtitles and jobs are kept in the database, as the subtitle files users
// add are: backups hold them, and they go with their rows.
package transcribe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/localization"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/subtitles"
)

// The states of a job.
const (
	StateWaiting   = "waiting"
	StateRunning   = "running"
	StateDone      = "done"
	StateFailed    = "failed"
	StateCancelled = "cancelled"
)

// Why a job failed, as the job list tells it.
const (
	// FailureVersionGone: the version is no longer listed for whoever
	// asked, or they are gone.
	FailureVersionGone = "version_gone"
	// FailureNoAudio: the version has no audio track, or no length.
	FailureNoAudio = "no_audio"
	// FailureNoTimestamps: the endpoint gave text without times.
	FailureNoTimestamps = "no_timestamps"
	// FailureEndpoint: the endpoint refused the audio, or kept failing.
	FailureEndpoint = "endpoint"
	// FailureAudio: the version's audio could not be read.
	FailureAudio = "audio"
	// FailureTooLarge: the subtitle is larger than MaxSubtitleBytes.
	FailureTooLarge = "too_large"
)

// MaxSubtitleBytes bounds a subtitle kept, as the subtitle files users add
// are.
const MaxSubtitleBytes = 8 << 20

// Kept is how long a subtitle no version listed is kept, and Forgotten how
// long a job that failed or was cancelled stays in the list.
const (
	Kept      = 90 * 24 * time.Hour
	Forgotten = 30 * 24 * time.Hour
)

var (
	// ErrOff reports a request while no endpoint is set.
	ErrOff = errors.New("no speech recognition endpoint is set")
	// ErrNotAllowed reports a user without the permission.
	ErrNotAllowed = errors.New("the user may not have subtitles made by speech recognition")
	// ErrLanguage reports a language that is not an ISO 639 language.
	ErrLanguage = errors.New("not a language")
	// ErrNotFound reports a job that does not exist.
	ErrNotFound = errors.New("no such job")
	// ErrFinished reports the cancellation of a job that is over.
	ErrFinished = errors.New("the job is over")
)

// Users finds the user who asked for a job, to find its version again
// after a restart.
type Users interface {
	User(ctx context.Context, id accounts.ID) (accounts.User, error)
}

// Versions finds a version of a title for a user (see
// library.Service.Version).
type Versions interface {
	Version(ctx context.Context, user accounts.User, item, id accounts.ID) (library.Version, error)
}

// Audio analyzes versions and reads their audio (see playback.Service).
type Audio interface {
	Analyze(ctx context.Context, version library.Version) (media.Analysis, error)
	ReadAudio(ctx context.Context, version library.Version, read func(ctx context.Context, input string, options []string) error) error
}

// Options are what a Service needs.
type Options struct {
	DB       *pgxpool.Pool
	Settings func() accounts.Settings
	// FFmpeg is the FFmpeg the audio is decoded with.
	FFmpeg   string
	Users    Users
	Versions Versions
	Audio    Audio
	Logger   *slog.Logger
	// Retries are the waits before each new try of a chunk the endpoint
	// failed on for a while (see temporary); nil for retries.
	Retries []time.Duration
	// Endpoint, when set, completes the endpoint of the settings, as with
	// the client of tests.
	Endpoint func(*Endpoint)
}

// retries are the waits between the tries of a chunk: four tries over
// about two minutes.
var retries = []time.Duration{5 * time.Second, 20 * time.Second, 80 * time.Second}

// poll is how often the queue is looked at without being woken, as after
// the settings change.
const poll = 30 * time.Second

// Service runs the jobs.
type Service struct {
	o Options

	mu sync.Mutex
	// asked holds the versions of the subtitles asked since the start, by
	// version and language, until their jobs run.
	asked map[asking]library.Version
	// running holds the jobs that run, by job.
	running map[accounts.ID]*runner
	// changed is told of each job's change.
	changed []func(item accounts.ID)
	// touched holds when each subtitle was last recorded as listed (see
	// Seen).
	touched sync.Map

	wake   chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// New makes a service; Start runs its jobs.
func New(o Options) *Service {
	if o.Retries == nil {
		o.Retries = retries
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{o: o, asked: map[asking]library.Version{}, running: map[accounts.ID]*runner{},
		wake: make(chan struct{}, 1), ctx: ctx, cancel: cancel}
}

// OnRemoved has removed called with the title of each subtitle deleted,
// once it is.
func (s *Service) OnRemoved(removed func(item accounts.ID)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed = append(s.changed, removed)
}

// Start runs the jobs waiting, and those a stop interrupted, in the
// background, and deletes once a day what is no longer wanted (see
// Sweep), until Close.
func (s *Service) Start(ctx context.Context) error {
	if _, err := s.o.DB.Exec(ctx, "UPDATE speech_subtitles SET state = 'waiting' WHERE state = 'running'"); err != nil {
		return err
	}
	s.wg.Go(s.dispatch)
	s.wg.Go(func() {
		for {
			if err := s.Sweep(s.ctx, time.Now()); err != nil && s.ctx.Err() == nil {
				s.o.Logger.Warn("Deleting old subtitles made by speech recognition failed", "error", err)
			}
			select {
			case <-s.ctx.Done():
				return
			case <-time.After(24 * time.Hour):
			}
		}
	})
	return nil
}

// Close stops the jobs, which run again at the next start, and waits for
// them.
func (s *Service) Close() {
	s.cancel()
	s.wg.Wait()
}

// On reports whether subtitles may be made: an endpoint is set.
func (s *Service) On() bool {
	return s.o.Settings().SpeechURL != ""
}

// Allowed reports whether user may ask for subtitles now.
func (s *Service) Allowed(user accounts.User) bool {
	return s.On() && user.SpeechSubtitles
}

// endpoint is the endpoint the settings name.
func (s *Service) endpoint() Endpoint {
	settings := s.o.Settings()
	e := Endpoint{URL: settings.SpeechURL, Key: settings.SpeechKey, Model: settings.SpeechModel}
	if s.o.Endpoint != nil {
		s.o.Endpoint(&e)
	}
	return e
}

// Check tries an endpoint, as the settings' Test button does (see
// Endpoint.Check), completed as the service completes its own.
func (s *Service) Check(ctx context.Context, e Endpoint) error {
	if s.o.Endpoint != nil {
		s.o.Endpoint(&e)
	}
	return e.Check(ctx)
}

// Job is a subtitle asked for, as the job list shows it.
type Job struct {
	ID, Version, Item accounts.ID
	Language          string
	Title             string
	// RequestedBy is who asked, nil once their account is gone, and
	// RequestedByName their name.
	RequestedBy     *accounts.ID
	RequestedByName string
	State           string
	// Done is how much of the version's audio was transcribed, of
	// Length.
	Done, Length time.Duration
	Failure      string
	Error        string
	CreatedAt    time.Time
	FinishedAt   *time.Time
}

const jobColumns = "j.id, j.version_id, j.item_id, j.language, j.title, j.requested_by, coalesce(u.name, ''), j.state, " +
	"j.done_seconds, j.length_seconds, j.failure, j.error, j.created_at, j.finished_at"

func scanJob(row pgx.Row) (Job, error) {
	var j Job
	var done, length int
	err := row.Scan(&j.ID, &j.Version, &j.Item, &j.Language, &j.Title, &j.RequestedBy, &j.RequestedByName, &j.State,
		&done, &length, &j.Failure, &j.Error, &j.CreatedAt, &j.FinishedAt)
	j.Done, j.Length = time.Duration(done)*time.Second, time.Duration(length)*time.Second
	return j, err
}

// Language is the ISO 639-2/B code of a language as apps give it ("fr",
// "fra", "fre"), false for one that is not an ISO 639 language.
func Language(language string) (string, bool) {
	code := localization.LanguageCode(language)
	return code, localization.KnownLanguage(code) && len(code) == 3 && !localization.Undetermined(code)
}

// Ask has a subtitle of version made in language for user, title naming
// it in the job list. A job done, waiting or running for the version and
// the language is returned as it is; one that failed or was cancelled is
// asked again.
func (s *Service) Ask(ctx context.Context, user accounts.User, version library.Version, title, language string) (Job, error) {
	if !s.On() {
		return Job{}, ErrOff
	}
	if !user.SpeechSubtitles {
		return Job{}, ErrNotAllowed
	}
	code, ok := Language(language)
	if !ok {
		return Job{}, ErrLanguage
	}
	if utf8.RuneCountInString(title) > 512 {
		title = string([]rune(title)[:512])
	}
	// The version is kept before the job is written: the queue may take
	// the job as soon as it is.
	key := asking{version.ID, code}
	s.mu.Lock()
	s.asked[key] = version
	s.mu.Unlock()
	var asked accounts.ID
	err := s.o.DB.QueryRow(ctx, `INSERT INTO speech_subtitles (version_id, item_id, language, title, requested_by, size)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (version_id, language) DO UPDATE SET state = 'waiting', title = excluded.title, requested_by = excluded.requested_by,
			size = excluded.size, done_seconds = 0, length_seconds = 0, failure = '', error = '', created_at = now(), finished_at = NULL
			WHERE speech_subtitles.state IN ('failed', 'cancelled')
		RETURNING id`, version.ID, version.Item, code, title, user.ID, max(version.Size, 0)).Scan(&asked)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Done, waiting or running already: only a job waiting reads the
		// version.
		job, err := s.find(ctx, "j.version_id = $1 AND j.language = $2", version.ID, code)
		if err != nil || job.State != StateWaiting {
			s.forget(key)
		}
		return job, err
	case err != nil:
		s.forget(key)
		return Job{}, err
	}
	s.o.Logger.Info("A subtitle is asked of speech recognition", "user", user.Name, "title", title, "language", code)
	s.poke()
	return s.find(ctx, "j.id = $1", asked)
}

// find returns the job where holds.
func (s *Service) find(ctx context.Context, where string, args ...any) (Job, error) {
	job, err := scanJob(s.o.DB.QueryRow(ctx, "SELECT "+jobColumns+" FROM speech_subtitles j LEFT JOIN users u ON u.id = j.requested_by WHERE "+where, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	return job, err
}

// Job returns a job.
func (s *Service) Job(ctx context.Context, id accounts.ID) (Job, error) {
	return s.find(ctx, "j.id = $1", id)
}

// Find returns the job of a version in a language, as apps give it.
func (s *Service) Find(ctx context.Context, version accounts.ID, language string) (Job, error) {
	code, ok := Language(language)
	if !ok {
		return Job{}, ErrNotFound
	}
	return s.find(ctx, "j.version_id = $1 AND j.language = $2", version, code)
}

// maxListed bounds the jobs List returns.
const maxListed = 500

// List returns the jobs: those running, then those waiting in their
// order, then the others, the latest first.
func (s *Service) List(ctx context.Context) ([]Job, error) {
	rows, err := s.o.DB.Query(ctx, "SELECT "+jobColumns+` FROM speech_subtitles j LEFT JOIN users u ON u.id = j.requested_by
		ORDER BY CASE j.state WHEN 'running' THEN 0 WHEN 'waiting' THEN 1 ELSE 2 END,
			CASE WHEN j.state = 'waiting' THEN j.created_at END, coalesce(j.finished_at, j.created_at) DESC, j.id
		LIMIT $1`, maxListed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []Job{}
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

// Cancel cancels a job waiting or running: ErrFinished for one over.
func (s *Service) Cancel(ctx context.Context, id accounts.ID) (Job, error) {
	var key asking
	err := s.o.DB.QueryRow(ctx, `UPDATE speech_subtitles SET state = 'cancelled', finished_at = now()
		WHERE id = $1 AND state IN ('waiting', 'running') RETURNING version_id, language`, id).Scan(&key.version, &key.language)
	over := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !over {
		return Job{}, err
	}
	s.stop(id)
	if !over {
		s.forget(key)
	}
	job, err := s.Job(ctx, id)
	if err == nil && over {
		return job, ErrFinished
	}
	return job, err
}

// Delete deletes a job and the subtitle it made, stopping it first.
func (s *Service) Delete(ctx context.Context, id accounts.ID) error {
	var item accounts.ID
	var state string
	var key asking
	err := s.o.DB.QueryRow(ctx, "DELETE FROM speech_subtitles WHERE id = $1 RETURNING item_id, state, version_id, language", id).
		Scan(&item, &state, &key.version, &key.language)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	s.stop(id)
	s.forget(key)
	if state == StateDone {
		s.removed(item)
	}
	return nil
}

// Seen records, in the background, what listing a version found of its
// subtitles made by speech recognition: those listed, whose listed_at is
// set to now at most once a day each, and those made of another file
// than the version is now, its size having changed, which are deleted.
func (s *Service) Seen(listed, changed []accounts.ID) {
	now := time.Now()
	listed = slices.DeleteFunc(slices.Clone(listed), func(id accounts.ID) bool {
		at, ok := s.touched.Load(id)
		return ok && now.Sub(at.(time.Time)) < 24*time.Hour
	})
	if len(listed) == 0 && len(changed) == 0 {
		return
	}
	for _, id := range listed {
		s.touched.Store(id, now)
	}
	s.wg.Go(func() {
		ctx := s.ctx
		if len(listed) > 0 {
			if _, err := s.o.DB.Exec(ctx, "UPDATE speech_subtitles SET listed_at = now() WHERE id = ANY($1)", listed); err != nil && ctx.Err() == nil {
				s.o.Logger.Warn("Recording when subtitles made by speech recognition were listed failed", "error", err)
			}
		}
		for _, id := range changed {
			var item accounts.ID
			err := s.o.DB.QueryRow(ctx, "DELETE FROM speech_subtitles WHERE id = $1 RETURNING item_id", id).Scan(&item)
			switch {
			case err == nil:
				s.o.Logger.Info("A subtitle made by speech recognition is deleted: its version changed")
				s.removed(item)
			case !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil:
				s.o.Logger.Warn("Deleting a subtitle made by speech recognition failed", "error", err)
			}
		}
	})
}

// Sweep deletes the subtitles no version listed for Kept, and the jobs
// that failed or were cancelled more than Forgotten before now.
func (s *Service) Sweep(ctx context.Context, now time.Time) error {
	rows, err := s.o.DB.Query(ctx, `DELETE FROM speech_subtitles
		WHERE state = 'done' AND listed_at < $1 OR state IN ('failed', 'cancelled') AND coalesce(finished_at, created_at) < $2
		RETURNING item_id, state`, now.Add(-Kept), now.Add(-Forgotten))
	if err != nil {
		return err
	}
	var items []accounts.ID
	var item accounts.ID
	var state string
	if _, err := pgx.ForEachRow(rows, []any{&item, &state}, func() error {
		if state == StateDone {
			items = append(items, item)
		}
		return nil
	}); err != nil {
		return err
	}
	if len(items) > 0 {
		s.o.Logger.Info("Deleted subtitles made by speech recognition that no version listed lately", "count", len(items))
	}
	for _, item := range items {
		s.removed(item)
	}
	return nil
}

// removed tells of a subtitle of item deleted.
func (s *Service) removed(item accounts.ID) {
	s.mu.Lock()
	changed := s.changed
	s.mu.Unlock()
	for _, f := range changed {
		f(item)
	}
}

// stop cancels a job if it runs.
func (s *Service) stop(id accounts.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.running[id]; ok {
		r.cancel()
	}
}

// forget forgets the version of a subtitle asked.
func (s *Service) forget(key asking) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.asked, key)
}

// poke wakes the queue.
func (s *Service) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// asking names the subtitle of a version in a language.
type asking struct {
	version  accounts.ID
	language string
}

// runner is a job that runs: only its own goroutine removes it, so a job
// asked again while its cancelled run ends keeps the new run's entry.
type runner struct {
	cancel context.CancelFunc
}

// claimed is a job taken from the queue.
type claimed struct {
	id, version, item accounts.ID
	language          string
	requestedBy       *accounts.ID
	size              int64
}

// dispatch starts the jobs waiting, oldest first, while fewer than the
// settings allow run, and the endpoint is set.
func (s *Service) dispatch() {
	for {
		for s.On() && s.runningCount() < s.o.Settings().SpeechJobs {
			var job claimed
			err := s.o.DB.QueryRow(s.ctx, `UPDATE speech_subtitles SET state = 'running', done_seconds = 0
				WHERE id = (SELECT id FROM speech_subtitles WHERE state = 'waiting' ORDER BY created_at, id LIMIT 1 FOR UPDATE SKIP LOCKED)
				RETURNING id, version_id, item_id, language, requested_by, size`).
				Scan(&job.id, &job.version, &job.item, &job.language, &job.requestedBy, &job.size)
			if err != nil {
				if !errors.Is(err, pgx.ErrNoRows) && s.ctx.Err() == nil {
					s.o.Logger.Warn("Reading the subtitles to make by speech recognition failed", "error", err)
				}
				break
			}
			ctx, cancel := context.WithCancel(playback.Background(s.ctx))
			r := &runner{cancel: cancel}
			s.mu.Lock()
			s.running[job.id] = r
			s.mu.Unlock()
			s.wg.Go(func() {
				defer func() {
					cancel()
					s.mu.Lock()
					if s.running[job.id] == r {
						delete(s.running, job.id)
					}
					s.mu.Unlock()
					s.poke()
				}()
				s.run(ctx, job)
			})
		}
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
		case <-time.After(poll):
		}
	}
}

func (s *Service) runningCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.running)
}

// failed is why a job failed: one of the Failure codes, and what the
// endpoint or FFmpeg said.
type failed struct {
	code string
	err  error
}

func (f *failed) Error() string { return f.code + ": " + f.err.Error() }
func (f *failed) Unwrap() error { return f.err }

// run makes a job's subtitle and keeps it. A job cancelled, or stopped
// with Polyfin, leaves its row as Cancel or the next start sets it.
func (s *Service) run(ctx context.Context, job claimed) {
	started := time.Now()
	data, err := s.subtitle(ctx, job)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		f := &failed{code: FailureEndpoint, err: err}
		errors.As(err, &f)
		// Polyfin's own sentences say what the reason says already.
		detail := f.err.Error()
		if f.code == FailureVersionGone || f.code == FailureNoAudio || f.code == FailureNoTimestamps {
			detail = ""
		}
		if len(detail) > 1024 {
			detail = strings.ToValidUTF8(detail[:1024], "")
		}
		s.o.Logger.Warn("A subtitle could not be made by speech recognition", "language", job.language, "reason", f.code, "error", f.err)
		if _, err := s.o.DB.Exec(context.WithoutCancel(ctx), `UPDATE speech_subtitles SET state = 'failed', failure = $2, error = $3,
			finished_at = now() WHERE id = $1 AND state = 'running'`, job.id, f.code, detail); err != nil {
			s.o.Logger.Warn("Saving a failed job of speech recognition failed", "error", err)
		}
		return
	}
	if _, err := s.o.DB.Exec(context.WithoutCancel(ctx), `UPDATE speech_subtitles SET state = 'done', data = $2, done_seconds = length_seconds,
		finished_at = now(), listed_at = now() WHERE id = $1 AND state = 'running'`, job.id, data); err != nil {
		s.o.Logger.Warn("Saving a subtitle made by speech recognition failed", "error", err)
		return
	}
	s.o.Logger.Info("Made a subtitle by speech recognition", "language", job.language, "bytes", len(data),
		"duration", time.Since(started).Round(time.Second))
}

// version finds the version of a job: as it was asked since the start,
// else for whoever asked.
func (s *Service) version(ctx context.Context, job claimed) (library.Version, error) {
	s.mu.Lock()
	key := asking{job.version, job.language}
	version, ok := s.asked[key]
	delete(s.asked, key)
	s.mu.Unlock()
	if ok {
		return version, nil
	}
	if job.requestedBy == nil {
		return library.Version{}, &failed{FailureVersionGone, errors.New("whoever asked for it is gone")}
	}
	user, err := s.o.Users.User(ctx, *job.requestedBy)
	if err == nil {
		version, err = s.o.Versions.Version(ctx, user, job.item, job.version)
	}
	if err != nil {
		return library.Version{}, &failed{FailureVersionGone, err}
	}
	return version, nil
}

// subtitle transcribes the audio of a job's version, chunk by chunk, and
// returns the subtitle as WebVTT.
func (s *Service) subtitle(ctx context.Context, job claimed) ([]byte, error) {
	version, err := s.version(ctx, job)
	if err != nil {
		return nil, err
	}
	analysis, err := s.o.Audio.Analyze(ctx, version)
	if err != nil {
		return nil, &failed{FailureAudio, err}
	}
	track, ok := AudioTrack(analysis, job.language)
	if !ok || analysis.Duration <= 0 {
		return nil, &failed{FailureNoAudio, errors.New("the version has no audio track, or no length")}
	}
	if _, err := s.o.DB.Exec(ctx, "UPDATE speech_subtitles SET length_seconds = $2 WHERE id = $1",
		job.id, int(analysis.Duration.Seconds())); err != nil {
		return nil, err
	}
	endpoint := s.endpoint()
	// Models take the language in ISO 639-1, which most of those they
	// know have.
	hint := localization.LanguageTag(job.language)
	if len(hint) != 2 {
		hint = ""
	}
	chunks := Chunks(analysis.Duration)
	pieces := make([]Piece, len(chunks))
	err = s.o.Audio.ReadAudio(ctx, version, func(ctx context.Context, input string, options []string) error {
		for i, chunk := range chunks {
			audio, err := Extract(ctx, s.o.FFmpeg, input, options, track, chunk)
			if err != nil {
				return &failed{FailureAudio, err}
			}
			segments, err := s.send(ctx, endpoint, audio, hint)
			if err != nil {
				code := FailureEndpoint
				if errors.Is(err, ErrNoTimestamps) {
					code = FailureNoTimestamps
				}
				return &failed{code, err}
			}
			pieces[i] = Piece{Chunk: chunk, Segments: segments}
			done := min(chunk.Start+ChunkLength, analysis.Duration)
			if _, err := s.o.DB.Exec(ctx, "UPDATE speech_subtitles SET done_seconds = $2 WHERE id = $1", job.id, int(done.Seconds())); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	data := subtitles.WebVTT(Join(pieces))
	if len(data) > MaxSubtitleBytes {
		return nil, &failed{FailureTooLarge, fmt.Errorf("the subtitle takes %d bytes", len(data))}
	}
	return data, nil
}

// send sends a chunk to the endpoint, trying again after each of the
// retries while it fails for a while.
func (s *Service) send(ctx context.Context, endpoint Endpoint, audio []byte, language string) ([]Segment, error) {
	for attempt := 0; ; attempt++ {
		segments, err := endpoint.Transcribe(ctx, audio, language)
		if err == nil || ctx.Err() != nil || !temporary(err) || attempt == len(s.o.Retries) {
			return segments, err
		}
		s.o.Logger.Info("The speech recognition endpoint failed; trying again", "error", err, "in", s.o.Retries[attempt])
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(s.o.Retries[attempt]):
		}
	}
}
