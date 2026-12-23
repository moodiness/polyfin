package backup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/database"
	"github.com/moodiness/polyfin/internal/testdb"
	"github.com/moodiness/polyfin/internal/testdb/pgtools"
)

func TestCheckRestoreKeepsTheTestedCopyAndLeavesTheLiveServerAlone(t *testing.T) {
	t.Setenv("PATH", pgtools.ServerPath(t))
	testdb.LockRestores(t)
	r := newRestoring(t)
	ctx := t.Context()
	store, err := accounts.Open(ctx, r.pool)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateUser(ctx, accounts.NewUser{Name: "admin", Password: "original password", IsAdministrator: true}); err != nil {
		t.Fatal(err)
	}
	// Items need not have entries in the item_records fingerprint cache.
	if _, err := r.pool.Exec(ctx, `WITH source AS (
			INSERT INTO addons (kind, manifest_url, manifest, position)
			VALUES ('stremio', 'https://catalog.example/manifest.json', '{}', 1) RETURNING id
		)
		INSERT INTO libraries (addon_id, catalog_type, catalog_id, position) SELECT id, 'movie', 'movies', 1 FROM source;
		INSERT INTO items (id, key, kind, data) VALUES
			(gen_random_uuid(), 'movie|tt0000001', 'movie', '{}'),
			(gen_random_uuid(), 'movie|tt0000002', 'movie', '{}')`); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 1, 4, 0, 0, 0, time.Local)
	name := r.backUp(t, at)
	if _, err := store.CreateUser(ctx, accounts.NewUser{Name: "since", Password: "a new password"}); err != nil {
		t.Fatal(err)
	}
	secret, err := database.Secret(ctx, r.pool)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := r.service.Prepare(ctx, nil, name)
	if err != nil {
		t.Fatal(err)
	}
	// Even a complete dump of the same size can belong to a different
	// server. A replacement needs to be selected again.
	old := plan.path + ".old"
	if err := os.Rename(plan.path, old); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plan.path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.service.CheckRestore(ctx, plan.ID); !errors.Is(err, ErrNoPlan) {
		t.Fatalf("replaced before test: %v", err)
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	plan, err = r.service.Prepare(ctx, nil, name)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	r.service.cfg.CheckDir = dir
	got, err := r.service.CheckRestore(ctx, plan.ID)
	if err != nil || got != (RestoreCheck{Users: 1, Administrators: 1, Libraries: 1, Items: 2}) {
		t.Fatalf("check: %+v, %v", got, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Errorf("test folder after cleanup: %v, %v", files, err)
	}
	if r.count(t, "SELECT count(*) FROM users") != 2 || r.count(t, "SELECT count(*) FROM backup_restore") != 0 || len(r.service.Requested()) != 0 {
		t.Fatal("the test affected the live database or requested a stop")
	}
	if after, err := database.Secret(ctx, r.pool); err != nil || !bytes.Equal(secret, after) {
		t.Fatal("the test changed the live signing secret")
	}
	if len(fileNames(t, r.dir)) != 2 {
		t.Fatalf("expected the original and a private copy, got %v", fileNames(t, r.dir))
	}
	// Retention removes the original file. The actual restore must still
	// use the copy tested, even if another file takes its place.
	if err := os.WriteFile(plan.path, []byte("replaced"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.service.now = func() time.Time { return at.Add(time.Hour) }
	r.restore(t, plan, false)
	if r.count(t, "SELECT count(*) FROM users WHERE name='since'") != 0 {
		t.Error("wrong snapshot restored")
	}
	if len(fileNames(t, r.dir)) != 2 {
		t.Errorf("expected the replaced file and the before-restore backup, got %v", fileNames(t, r.dir))
	}
}

func TestCheckRestoreRejectsAnIncompleteBackupBeforeStopping(t *testing.T) {
	t.Setenv("PATH", pgtools.ServerPath(t))
	r := newRestoring(t)
	ctx := t.Context()
	// The catalog and the migration and settings rows pass Prepare.
	// A missing table's data only becomes apparent when all rows load.
	if _, err := r.pool.Exec(ctx, "DROP TABLE playback_history CASCADE"); err != nil {
		t.Fatal(err)
	}
	name := r.backUp(t, time.Now())
	plan, err := r.service.Prepare(ctx, nil, name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.service.CheckRestore(ctx, plan.ID); !errors.Is(err, ErrCheckFailed) {
		t.Fatalf("incomplete backup: %v", err)
	}
	if err := r.service.Start(ctx, plan.ID, true, "root"); !errors.Is(err, ErrNoPlan) {
		t.Fatalf("start after failed check: %v", err)
	}
	if files := fileNames(t, r.dir); len(files) != 1 || files[0] != name || len(r.service.Requested()) != 0 {
		t.Errorf("left files or requested a stop: %v", files)
	}
}

func TestCheckRestoreRequiresAnUnlockedAdministratorPlan(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	s := New(Config{})
	ctx := t.Context()
	s.plan = &Plan{ID: "first", Locked: true}
	for _, tc := range []struct {
		id            string
		setup, locked bool
		want          error
	}{
		{"other", false, false, ErrNoPlan},
		{"first", true, false, ErrNoPlan},
		{"first", false, true, ErrPassphraseRequired},
		{"first", false, false, ErrCheckUnavailable},
	} {
		s.plan.setup, s.plan.Locked = tc.setup, tc.locked
		if _, err := s.CheckRestore(ctx, tc.id); !errors.Is(err, tc.want) {
			t.Errorf("got %v, want %v", err, tc.want)
		}
	}
	file := filepath.Join(t.TempDir(), "prepared.dump")
	if err := os.WriteFile(file, []byte("prepared"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.plan.temporary, s.plan.path = true, file
	check, cancel := context.WithCancel(ctx)
	defer cancel()
	s.check = &runningCheck{cancel: cancel, done: make(chan struct{})}
	if err := s.Start(ctx, "first", true, "admin"); !errors.Is(err, ErrCheckingRestore) {
		t.Errorf("started during check: %v", err)
	}
	if _, err := s.CheckRestore(ctx, "first"); !errors.Is(err, ErrCheckingRestore) {
		t.Errorf("two checks: %v", err)
	}
	if s.Discard("other") || check.Err() != nil || !s.Discard("first") || check.Err() == nil {
		t.Fatal("discard did not cancel only this test")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("discard removed the file while still in use")
	}
}

func TestCheckRestoreStopsWithTheServer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := New(Config{})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s.check = &runningCheck{cancel: cancel, done: make(chan struct{})}
		stopped := false
		go func() {
			s.StopChecks()
			stopped = true
		}()
		synctest.Wait()
		if ctx.Err() == nil || stopped {
			t.Error("shutdown must cancel the test and wait for cleanup")
		}
		close(s.check.done)
		synctest.Wait()
		if !stopped {
			t.Error("shutdown did not finish after cleanup")
		}
	})
}
