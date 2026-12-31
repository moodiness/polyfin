package backup

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moodiness/polyfin/internal/cluster"
)

var (
	ErrCheckingRestore  = errors.New("a test restore is running")
	ErrCheckUnavailable = errors.New("a test restore needs PostgreSQL 18 or 19 server programs")
	ErrCheckDatabase    = errors.New("could not run the temporary database for the test restore")
	ErrCheckFailed      = errors.New("the backup could not be restored and migrated in the temporary database")
)

// RestoreCheck describes the temporary database after loading the rows and
// applying outstanding migrations. No names or credentials leave it.
type RestoreCheck struct {
	Users, Administrators, Libraries, Items int64
}

// CanCheckRestore reports whether this plan can be tested locally.
// A regular restore needs only the client tools.
func (p Plan) CanCheckRestore() bool {
	return !p.setup && !p.Locked && checkPrograms() != ""
}

func checkPrograms() string {
	ctl, err := exec.LookPath("pg_ctl")
	if err != nil {
		return ""
	}
	dir := filepath.Dir(ctl)
	for _, name := range []string{"postgres", "initdb"} {
		if _, err := exec.LookPath(filepath.Join(dir, name)); err != nil {
			return ""
		}
	}
	return dir
}

type runningCheck struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// StopChecks prevents new tests on shutdown and waits for an active
// test to stop its PostgreSQL server and remove the temporary files.
func (s *Service) StopChecks() {
	s.mu.Lock()
	s.checksStopped = true
	check := s.check
	if check != nil {
		check.cancel()
	}
	s.mu.Unlock()
	if check != nil {
		<-check.done
	}
}

// CheckRestore tries the administrator's prepared backup while the server
// keeps running. Only a successful test leaves the plan ready for Start.
// The setup page cannot start another database.
func (s *Service) CheckRestore(ctx context.Context, id string) (RestoreCheck, error) {
	bin := checkPrograms()
	s.mu.Lock()
	if s.checksStopped {
		s.mu.Unlock()
		return RestoreCheck{}, ErrNoPlan
	}
	if err := s.readyLocked(id, false); err != nil {
		s.mu.Unlock()
		return RestoreCheck{}, err
	}
	if bin == "" {
		s.mu.Unlock()
		return RestoreCheck{}, ErrCheckUnavailable
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.check = &runningCheck{cancel: cancel, done: make(chan struct{})}
	defer close(s.check.done)
	plan := *s.plan
	s.mu.Unlock()

	result, err := s.tryRestore(ctx, &plan, bin)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.check = nil
	// A discard (including expiry) may have arrived just as the test
	// finished. In that case the result no longer describes a usable plan.
	s.plan = &plan
	if ctx.Err() != nil {
		err = ErrNoPlan
	}
	if err != nil {
		s.discardLocked()
		return RestoreCheck{}, err
	}
	return result, nil
}

// snapshot keeps the exact bytes tested until restoration or discard, even
// if retention deletes a local backup. Downloads, uploads and decrypted
// backups are already private temporary files.
func (s *Service) snapshot(ctx context.Context, plan *Plan) error {
	if plan.temporary {
		return nil
	}
	f, _, err := s.OpenBackup(plan.File)
	if err != nil {
		return err
	}
	defer f.Close()
	unchanged := func() bool {
		info, err := f.Stat()
		return err == nil && os.SameFile(plan.source, info) && plan.source.ModTime().Equal(info.ModTime()) && plan.Size == info.Size()
	}
	if !unchanged() {
		return ErrNoPlan
	}
	path := temporaryPath(plan.dir)
	size, err := copyTo(path, func(w io.Writer) error {
		_, err := io.Copy(w, contextReader{ctx: ctx, r: io.LimitReader(f, plan.Size+1)})
		return err
	})
	if err != nil {
		return err
	}
	plan.path, plan.temporary = path, true
	if size != plan.Size || !unchanged() {
		return ErrNoPlan
	}
	// The confirmation of unreadable keys belongs to the chosen file.
	unreadable, err := s.inspect(ctx, path)
	if err != nil || !maps.Equal(unreadable, plan.Unreadable) {
		return ErrNoPlan
	}
	return nil
}

func (s *Service) tryRestore(ctx context.Context, plan *Plan, bin string) (result RestoreCheck, err error) {
	if err := s.snapshot(ctx, plan); err != nil {
		if errors.Is(err, ErrNoPlan) || errors.Is(err, ErrBackupNotFound) || errors.Is(err, ErrOff) {
			return result, err
		}
		return result, ErrCheckDatabase
	}
	parent := s.cfg.CheckDir
	if parent == "" {
		parent = plan.dir
	}
	dir, err := os.MkdirTemp(parent, ".polyfin-check-*")
	if err != nil {
		return result, ErrCheckDatabase
	}
	c := &cluster.Cluster{Bin: bin, Dir: filepath.Join(dir, "db"), Log: filepath.Join(dir, "postgres.log")}
	defer func() {
		// Start can fail after pg_ctl started the server. Never remove
		// its data while it might still be running.
		if c.Stop(context.WithoutCancel(ctx)) != nil || os.RemoveAll(dir) != nil {
			s.cfg.Logger.Error("Could not clean up the test restore", "folder", dir)
			err = ErrCheckDatabase
		}
	}()
	created, err := c.Prepare(ctx)
	if err != nil || !created || ctx.Err() != nil {
		return result, ErrCheckDatabase
	}
	// Let pg_ctl finish starting even on cancellation, so Stop cannot
	// miss a server that has yet to write its pid file.
	if c.Start(context.WithoutCancel(ctx)) != nil {
		return result, ErrCheckDatabase
	}
	// Give the loader only the new cluster's connection, never the live
	// pool or URL. Don't run the application, record a restore or log
	// pg_restore output, which can include data from the backup.
	test := New(Config{DatabaseURL: c.URL(), PgRestore: s.cfg.PgRestore, Logger: slog.New(slog.DiscardHandler)})
	if err := test.restore(ctx, *plan); err != nil {
		return result, ErrCheckFailed
	}
	pool, err := pgxpool.New(ctx, test.cfg.DatabaseURL)
	if err != nil {
		return result, ErrCheckDatabase
	}
	defer pool.Close()
	if err := test.finishRestore(ctx, pool); err != nil {
		return result, ErrCheckFailed
	}
	err = pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE is_administrator AND NOT is_disabled),
		(SELECT count(*) FROM libraries), (SELECT count(*) FROM items) FROM users`).
		Scan(&result.Users, &result.Administrators, &result.Libraries, &result.Items)
	if err != nil {
		return RestoreCheck{}, ErrCheckFailed
	}
	return result, nil
}
