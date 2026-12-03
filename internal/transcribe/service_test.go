package transcribe

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/media"
	"github.com/moodiness/polyfin/internal/speech"
	"github.com/moodiness/polyfin/internal/subtitles"
	"github.com/moodiness/polyfin/internal/testdb/migrated"
)

// harness is a Service on a migrated database of its own, its endpoint a
// fakeEndpoint, its versions those of versions, read from a version of
// 20 seconds that speaks at spans.
type harness struct {
	t        *testing.T
	pool     *pgxpool.Pool
	endpoint *fakeEndpoint
	settings atomic.Pointer[accounts.Settings]
	versions *fakeVersions
	audio    *fakeAudio
	spans    []speech.Span
	service  *Service

	mu      sync.Mutex
	removed []accounts.ID
}

const testLength = 20 * time.Second

func newHarness(t *testing.T) *harness {
	t.Helper()
	ffmpeg := testFFmpeg(t)
	spans := []speech.Span{{Start: 2 * time.Second, End: 4 * time.Second}, {Start: 9 * time.Second, End: 12 * time.Second}}
	h := &harness{t: t, pool: migrated.New(t), endpoint: newFakeEndpoint(t, "secret"), spans: spans,
		versions: &fakeVersions{found: map[accounts.ID]library.Version{}}}
	h.audio = &fakeAudio{path: speakingVersion(t, ffmpeg, spans, testLength), analysis: media.Analysis{Duration: testLength,
		Streams: []media.Stream{{Index: 0, Type: "video"}, {Index: 1, Type: "audio", Language: "eng", Default: true}}}}
	h.settings.Store(&accounts.Settings{SpeechURL: h.endpoint.URL, SpeechKey: "secret", SpeechModel: "small", SpeechJobs: 1})
	h.service = h.newService(ffmpeg)
	return h
}

// newService makes a service of the harness, as a new start of Polyfin
// does, started and closed with the test.
func (h *harness) newService(ffmpeg string) *Service {
	s := New(Options{DB: h.pool, Settings: func() accounts.Settings { return *h.settings.Load() }, FFmpeg: ffmpeg,
		Users: dbUsers{h.pool}, Versions: h.versions, Audio: h.audio, Logger: slog.New(slog.DiscardHandler),
		Retries: []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}})
	s.OnRemoved(func(item accounts.ID) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.removed = append(h.removed, item)
	})
	if err := s.Start(h.t.Context()); err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(s.Close)
	return s
}

func (h *harness) removedItems() []accounts.ID {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.removed)
}

// user adds a user, allowed subtitles by speech recognition or not.
func (h *harness) user(name string, allowed bool) accounts.User {
	h.t.Helper()
	user := accounts.User{Name: name, SpeechSubtitles: allowed}
	if err := h.pool.QueryRow(h.t.Context(), "INSERT INTO users (name, password_hash, speech_subtitles) VALUES ($1, 'x', $2) RETURNING id",
		name, allowed).Scan(&user.ID); err != nil {
		h.t.Fatal(err)
	}
	return user
}

// version adds a version of a new title, which versions finds.
func (h *harness) version() library.Version {
	version := library.Version{ID: newID(), Item: newID(), Size: 1 << 30}
	h.versions.add(version)
	return version
}

// job waits until the job of id is in one of states, and returns it.
func (h *harness) job(id accounts.ID, states ...string) Job {
	h.t.Helper()
	var job Job
	waitFor(h.t, func() bool {
		var err error
		job, err = h.service.Job(h.t.Context(), id)
		if err != nil {
			h.t.Fatal(err)
		}
		return slices.Contains(states, job.State)
	})
	return job
}

// cues reads the subtitle a job made.
func (h *harness) cues(id accounts.ID) []subtitles.Cue {
	h.t.Helper()
	var data []byte
	if err := h.pool.QueryRow(h.t.Context(), "SELECT data FROM speech_subtitles WHERE id = $1", id).Scan(&data); err != nil {
		h.t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "WEBVTT") {
		h.t.Errorf("not WebVTT: %q", data)
	}
	cues, err := subtitles.Parse(data)
	if err != nil {
		h.t.Fatal(err)
	}
	return cues
}

func newID() accounts.ID {
	var id accounts.ID
	_, _ = rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return id
}

func waitFor(t *testing.T, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !done(); {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// dbUsers finds the users of the database, as accounts.Store does.
type dbUsers struct{ pool *pgxpool.Pool }

func (u dbUsers) User(ctx context.Context, id accounts.ID) (accounts.User, error) {
	user := accounts.User{ID: id}
	err := u.pool.QueryRow(ctx, "SELECT name, speech_subtitles FROM users WHERE id = $1", id).Scan(&user.Name, &user.SpeechSubtitles)
	return user, err
}

// fakeVersions finds the versions added, and counts the finds.
type fakeVersions struct {
	mu    sync.Mutex
	found map[accounts.ID]library.Version
	finds int
}

func (v *fakeVersions) add(version library.Version) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.found[version.ID] = version
}

func (v *fakeVersions) Version(_ context.Context, _ accounts.User, item, id accounts.ID) (library.Version, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.finds++
	version, ok := v.found[id]
	if !ok || version.Item != item {
		return library.Version{}, library.ErrNotFound
	}
	return version, nil
}

// fakeAudio reads every version from path, analyzed as analysis.
type fakeAudio struct {
	path     string
	mu       sync.Mutex
	analysis media.Analysis
	err      error
}

func (a *fakeAudio) Analyze(context.Context, library.Version) (media.Analysis, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.analysis, a.err
}

func (a *fakeAudio) ReadAudio(ctx context.Context, _ library.Version, read func(ctx context.Context, input string, options []string) error) error {
	return read(ctx, a.path, nil)
}

// blocking has the endpoint hold every request until release is closed or
// the request is cancelled; started receives each request held, and
// cancelled each request cancelled.
func blocking(started chan<- int, release <-chan struct{}, cancelled chan<- int) func(int, http.ResponseWriter, *http.Request) bool {
	return func(n int, w http.ResponseWriter, r *http.Request) bool {
		started <- n
		select {
		case <-release:
			return false
		case <-r.Context().Done():
			if cancelled != nil {
				cancelled <- n
			}
			return true
		}
	}
}

// A subtitle is made of the version's audio, sent with the key, the model
// and the language's ISO 639-1 code, and kept as WebVTT at the times of
// its speech; asking for it again, while it is made or once it is, gives
// the same job, sending nothing more. A user without the permission, a
// language that is none, or a server without an endpoint is refused.
func TestASubtitleIsMadeOnceAndReused(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx := t.Context()
	alice, bob := h.user("alice", true), h.user("bob", false)
	version := h.version()
	if _, err := h.service.Ask(ctx, bob, version, "Title", "eng"); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("a user without the permission: %v", err)
	}
	for _, language := range []string{"xx", "und", "", "english"} {
		if _, err := h.service.Ask(ctx, alice, version, "Title", language); !errors.Is(err, ErrLanguage) {
			t.Errorf("language %q: %v", language, err)
		}
	}
	off := *h.settings.Load()
	off.SpeechURL = ""
	h.settings.Store(&off)
	if _, err := h.service.Ask(ctx, alice, version, "Title", "eng"); !errors.Is(err, ErrOff) || h.service.Allowed(alice) {
		t.Errorf("without an endpoint: %v", err)
	}
	on := off
	on.SpeechURL = h.endpoint.URL
	h.settings.Store(&on)

	started, release := make(chan int, 4), make(chan struct{})
	h.endpoint.setAnswer(blocking(started, release, nil))
	job, err := h.service.Ask(ctx, alice, version, "Title", "en")
	if err != nil || job.Language != "eng" || job.Title != "Title" || job.RequestedByName != "alice" ||
		job.State != StateWaiting && job.State != StateRunning {
		t.Fatalf("asked: %+v %v", job, err)
	}
	<-started
	carol := h.user("carol", true)
	again, err := h.service.Ask(ctx, carol, version, "Another title", "fre")
	if err != nil || again.ID == job.ID || again.State != StateWaiting {
		t.Errorf("another language, while one job runs: %+v %v", again, err)
	}
	same, err := h.service.Ask(ctx, carol, version, "Another title", "eng")
	if err != nil || same.ID != job.ID || same.RequestedByName != "alice" || same.State != StateRunning {
		t.Errorf("asked again while running: %+v %v", same, err)
	}
	close(release)
	done := h.job(job.ID, StateDone)
	if done.Done != testLength || done.Length != testLength || done.FinishedAt == nil || done.Failure != "" {
		t.Errorf("done: %+v", done)
	}
	cues := h.cues(job.ID)
	got := make([]Segment, len(cues))
	for i, cue := range cues {
		got[i] = Segment{Start: cue.Start, End: cue.End}
		if !slices.Equal(cue.Lines, []string{"speech"}) {
			t.Errorf("cue %d says %q", i, cue.Lines)
		}
	}
	near(t, got, h.spans)
	h.job(again.ID, StateDone)
	sent := h.endpoint.sent()
	if len(sent) != 2 {
		t.Fatalf("%d requests", len(sent))
	}
	if r := sent[0]; r.Model != "small" || r.Language != "en" || r.Format != "verbose_json" || (r.Audio-testLength).Abs() > 50*time.Millisecond {
		t.Errorf("sent: %+v", r)
	}
	if sent[1].Language != "fr" {
		t.Errorf("the second job's hint: %q", sent[1].Language)
	}
	reused, err := h.service.Ask(ctx, carol, version, "Title", "eng")
	if err != nil || reused.ID != job.ID || reused.State != StateDone {
		t.Errorf("asked once made: %+v %v", reused, err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(h.endpoint.sent()); n != 2 {
		t.Errorf("%d requests after asking for a subtitle made", n)
	}
	if found, err := h.service.Find(ctx, version.ID, "en"); err != nil || found.ID != job.ID {
		t.Errorf("found: %+v %v", found, err)
	}
	if _, err := h.service.Find(ctx, version.ID, "ger"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a language never asked: %v", err)
	}
	listed, err := h.service.List(ctx)
	if err != nil || len(listed) != 2 {
		t.Fatalf("listed: %+v %v", listed, err)
	}
	// The latest first, once over.
	if listed[0].ID != again.ID || listed[1].ID != job.ID {
		t.Errorf("listed in the order %s, %s", listed[0].Language, listed[1].Language)
	}
}

// As many jobs run at once as the settings allow, the oldest first.
func TestJobsRunAsManyAtOnceAsTheSettingsAllow(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx := t.Context()
	alice := h.user("alice", true)
	started, release := make(chan int, 4), make(chan struct{})
	h.endpoint.setAnswer(blocking(started, release, nil))
	var jobs []Job
	for range 3 {
		job, err := h.service.Ask(ctx, alice, h.version(), "Title", "eng")
		if err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, job)
	}
	<-started
	time.Sleep(200 * time.Millisecond)
	if len(started) != 0 {
		t.Fatal("two jobs run at once")
	}
	two := *h.settings.Load()
	two.SpeechJobs = 2
	h.settings.Store(&two)
	// The queue sees the settings at its next look; a job asked wakes it.
	if _, err := h.service.Ask(ctx, alice, h.version(), "Title", "eng"); err != nil {
		t.Fatal(err)
	}
	<-started
	if second := h.job(jobs[1].ID, StateRunning, StateWaiting); second.State != StateRunning {
		t.Errorf("the second oldest is %s", second.State)
	}
	if third := h.job(jobs[2].ID, StateRunning, StateWaiting); third.State != StateWaiting {
		t.Errorf("a third job is %s", third.State)
	}
	close(release)
	for _, job := range jobs {
		h.job(job.ID, StateDone)
	}
}

// Cancelling a job stops what the endpoint is sent; a job over cannot be
// cancelled, and one cancelled may be asked again. Deleting a job deletes
// the subtitle it made, which is told.
func TestCancellingAndDeletingJobs(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx := t.Context()
	alice := h.user("alice", true)
	version := h.version()
	started, cancelled := make(chan int, 4), make(chan int, 4)
	h.endpoint.setAnswer(blocking(started, make(chan struct{}), cancelled))
	job, err := h.service.Ask(ctx, alice, version, "Title", "eng")
	if err != nil {
		t.Fatal(err)
	}
	<-started
	stopped, err := h.service.Cancel(ctx, job.ID)
	if err != nil || stopped.State != StateCancelled || stopped.FinishedAt == nil {
		t.Fatalf("cancelled: %+v %v", stopped, err)
	}
	select {
	case <-cancelled:
	case <-time.After(10 * time.Second):
		t.Fatal("the request is not cancelled")
	}
	if _, err := h.service.Cancel(ctx, job.ID); !errors.Is(err, ErrFinished) {
		t.Errorf("cancelled twice: %v", err)
	}
	if _, err := h.service.Cancel(ctx, newID()); !errors.Is(err, ErrNotFound) {
		t.Errorf("no job: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if job := h.job(job.ID, StateCancelled, StateFailed, StateDone); job.State != StateCancelled {
		t.Errorf("after its cancellation, the job is %s", job.State)
	}

	h.endpoint.setAnswer(nil)
	again, err := h.service.Ask(ctx, alice, version, "Title", "eng")
	if err != nil || again.ID != job.ID || again.State == StateCancelled || again.FinishedAt != nil {
		t.Fatalf("asked again: %+v %v", again, err)
	}
	h.job(job.ID, StateDone)
	if _, err := h.service.Cancel(ctx, job.ID); !errors.Is(err, ErrFinished) {
		t.Errorf("a job done cancelled: %v", err)
	}
	if err := h.service.Delete(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Job(ctx, job.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
	if err := h.service.Delete(ctx, job.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	if removed := h.removedItems(); !slices.Equal(removed, []accounts.ID{version.Item}) {
		t.Errorf("told of %v deleted", removed)
	}

	// A job deleted while it runs stops.
	h.endpoint.setAnswer(blocking(started, make(chan struct{}), cancelled))
	running, err := h.service.Ask(ctx, alice, version, "Title", "eng")
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if err := h.service.Delete(ctx, running.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-cancelled:
	case <-time.After(10 * time.Second):
		t.Fatal("the request of a job deleted is not cancelled")
	}
	if len(h.removedItems()) != 1 {
		t.Error("a job deleted before it made a subtitle is told as a subtitle deleted")
	}
}

// The endpoint failing for a while is tried again after each wait, then
// the job fails; a refusal, an answer without times, a version without
// audio or whose audio cannot be read fail it at once.
func TestRetriesAndFailures(t *testing.T) {
	t.Parallel()
	status := func(code int, body string) func(int, http.ResponseWriter, *http.Request) bool {
		return func(_ int, w http.ResponseWriter, _ *http.Request) bool {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
			return true
		}
	}
	for _, c := range []struct {
		name     string
		answer   func(int, http.ResponseWriter, *http.Request) bool
		analysis *media.Analysis
		broken   bool
		requests int
		failure  string
		error    string
	}{
		{name: "busy twice", answer: func(n int, w http.ResponseWriter, r *http.Request) bool {
			return n < 2 && status(http.StatusServiceUnavailable, `{"error":{"message":"busy"}}`)(n, w, r)
		}, requests: 3},
		{name: "rate limited once", answer: func(n int, w http.ResponseWriter, r *http.Request) bool {
			return n < 1 && status(http.StatusTooManyRequests, `{"error":"slow down"}`)(n, w, r)
		}, requests: 2},
		{name: "always busy", answer: status(http.StatusBadGateway, "upstream down"), requests: 4, failure: FailureEndpoint,
			error: "HTTP 502: upstream down"},
		{name: "wrong key", answer: status(http.StatusUnauthorized, `{"error":{"message":"Incorrect API key provided"}}`), requests: 1,
			failure: FailureEndpoint, error: "HTTP 401: Incorrect API key"},
		{name: "unknown model", answer: status(http.StatusBadRequest, `{"error":{"message":"model not found"}}`), requests: 1,
			failure: FailureEndpoint, error: "model not found"},
		{name: "no timestamps", answer: status(http.StatusOK, `{"text":"words without times"}`), requests: 1,
			failure: FailureNoTimestamps},
		{name: "no audio", analysis: &media.Analysis{Duration: testLength, Streams: []media.Stream{{Index: 0, Type: "video"}}},
			failure: FailureNoAudio},
		{name: "no length", analysis: &media.Analysis{Streams: []media.Stream{{Index: 0, Type: "audio"}}}, failure: FailureNoAudio},
		{name: "unreadable", broken: true, failure: FailureAudio},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			h.endpoint.setAnswer(c.answer)
			if c.analysis != nil {
				h.audio.analysis = *c.analysis
			}
			if c.broken {
				h.audio.path = h.audio.path + ".missing"
			}
			job, err := h.service.Ask(t.Context(), h.user("alice", true), h.version(), "Title", "eng")
			if err != nil {
				t.Fatal(err)
			}
			over := h.job(job.ID, StateDone, StateFailed)
			if n := len(h.endpoint.sent()); n != c.requests {
				t.Errorf("%d requests, want %d", n, c.requests)
			}
			if c.failure == "" {
				if over.State != StateDone {
					t.Errorf("%s: %s %s", over.State, over.Failure, over.Error)
				}
				return
			}
			if over.State != StateFailed || over.Failure != c.failure || !strings.Contains(over.Error, c.error) || over.FinishedAt == nil {
				t.Errorf("failed: %+v", over)
			}
		})
	}
}

// A stop leaves the jobs running to the next start, which runs them
// again, finding their versions for whoever asked; a job whose asker is
// gone, or whose version is no longer offered, fails.
func TestARestartRunsTheJobsAgain(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx := t.Context()
	alice := h.user("alice", true)
	version := h.version()
	started, cancelled := make(chan int, 4), make(chan int, 4)
	h.endpoint.setAnswer(blocking(started, make(chan struct{}), cancelled))
	job, err := h.service.Ask(ctx, alice, version, "Title", "eng")
	if err != nil {
		t.Fatal(err)
	}
	<-started
	h.service.Close()
	<-cancelled
	var state string
	if err := h.pool.QueryRow(ctx, "SELECT state FROM speech_subtitles WHERE id = $1", job.ID).Scan(&state); err != nil || state != StateRunning {
		t.Fatalf("after a stop: %s %v", state, err)
	}
	// One whose asker is gone, and one whose version is gone.
	bob := h.user("bob", true)
	gone, removed := newID(), newID()
	if _, err := h.pool.Exec(ctx, `INSERT INTO speech_subtitles (id, version_id, item_id, language, requested_by, state, created_at)
		VALUES ($1, $2, $3, 'eng', $4, 'running', now() - interval '1 hour'), ($5, $6, $7, 'eng', $8, 'waiting', now() - interval '2 hours')`,
		gone, newID(), version.Item, bob.ID, removed, newID(), version.Item, alice.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pool.Exec(ctx, "DELETE FROM users WHERE id = $1", bob.ID); err != nil {
		t.Fatal(err)
	}
	h.endpoint.setAnswer(nil)
	h.service = h.newService(testFFmpeg(t))
	if done := h.job(job.ID, StateDone); done.Done != testLength {
		t.Errorf("done again: %+v", done)
	}
	for _, id := range []accounts.ID{gone, removed} {
		if failed := h.job(id, StateDone, StateFailed); failed.Failure != FailureVersionGone {
			t.Errorf("failed: %+v", failed)
		}
	}
	h.versions.mu.Lock()
	defer h.versions.mu.Unlock()
	// The job stopped and the one whose version is gone are looked up for
	// whoever asked; the one whose asker is gone is not.
	if h.versions.finds != 2 {
		t.Errorf("versions found %d times", h.versions.finds)
	}
	if len(h.endpoint.sent()) != 2 {
		t.Errorf("%d requests", len(h.endpoint.sent()))
	}
}

// A subtitle no version listed for 90 days goes, as does a job that
// failed or was cancelled 30 days ago; one listed with another size goes
// at once. Each subtitle deleted is told.
func TestCleanup(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx := t.Context()
	now := time.Now()
	day := 24 * time.Hour
	insert := func(state string, at time.Duration) (id, item accounts.ID) {
		id, item = newID(), newID()
		var data []byte
		failure := ""
		switch state {
		case StateDone:
			data = []byte("WEBVTT\n\n")
		case StateFailed:
			failure = FailureEndpoint
		}
		if _, err := h.pool.Exec(ctx, `INSERT INTO speech_subtitles (id, version_id, item_id, language, state, data, failure,
				created_at, finished_at, listed_at) VALUES ($1, $2, $3, 'eng', $4, $5, $6, $7, $7, $7)`,
			id, newID(), item, state, data, failure, now.Add(-at)); err != nil {
			h.t.Fatal(err)
		}
		return id, item
	}
	unlisted, unlistedItem := insert(StateDone, 91*day)
	listed, _ := insert(StateDone, 89*day)
	failed, _ := insert(StateFailed, 31*day)
	recentFailed, _ := insert(StateFailed, 29*day)
	cancelled, _ := insert(StateCancelled, 31*day)
	recentCancelled, _ := insert(StateCancelled, 29*day)
	// A job under way is never swept, however old.
	running, _ := insert(StateRunning, 100*day)
	if err := h.service.Sweep(ctx, now); err != nil {
		t.Fatal(err)
	}
	left := func() []accounts.ID {
		rows, err := h.pool.Query(ctx, "SELECT id FROM speech_subtitles")
		if err != nil {
			t.Fatal(err)
		}
		var ids []accounts.ID
		for rows.Next() {
			var id accounts.ID
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		return ids
	}
	kept := left()
	for _, id := range []accounts.ID{unlisted, failed, cancelled} {
		if slices.Contains(kept, id) {
			t.Errorf("kept %v", id)
		}
	}
	for _, id := range []accounts.ID{listed, recentFailed, recentCancelled, running} {
		if !slices.Contains(kept, id) {
			t.Errorf("deleted %v", id)
		}
	}
	if removed := h.removedItems(); !slices.Equal(removed, []accounts.ID{unlistedItem}) {
		t.Errorf("told of %v", removed)
	}

	// Listed: kept 90 days from now, recorded once a day; listed with
	// another size: deleted.
	changed, changedItem := insert(StateDone, 10*day)
	h.service.Seen([]accounts.ID{listed}, []accounts.ID{changed})
	waitFor(t, func() bool { return !slices.Contains(left(), changed) })
	var at time.Time
	waitFor(t, func() bool {
		if err := h.pool.QueryRow(ctx, "SELECT listed_at FROM speech_subtitles WHERE id = $1", listed).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return time.Since(at) < time.Hour
	})
	if removed := h.removedItems(); !slices.Equal(removed, []accounts.ID{unlistedItem, changedItem}) {
		t.Errorf("told of %v", removed)
	}
	if _, err := h.pool.Exec(ctx, "UPDATE speech_subtitles SET listed_at = $2 WHERE id = $1", listed, now.Add(-89*day)); err != nil {
		t.Fatal(err)
	}
	h.service.Seen([]accounts.ID{listed}, nil)
	h.service.Close()
	if err := h.pool.QueryRow(ctx, "SELECT listed_at FROM speech_subtitles WHERE id = $1", listed).Scan(&at); err != nil ||
		time.Since(at) < time.Hour {
		t.Errorf("recorded twice in a day: %s %v", at, err)
	}
}
