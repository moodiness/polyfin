// Package pgtools runs the backup tests' own executable as
// pg_dump or pg_restore, including on systems without a shell.
package pgtools

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/moodiness/polyfin/internal/testfs"
)

// ServerPath gives a test restore a PATH with the PostgreSQL 18 or 19 server
// programs. Some runners supply the server alongside the client tools.
func ServerPath(t *testing.T) string {
	t.Helper()
	bin := os.Getenv("POLYFIN_TEST_POSTGRES_BIN")
	if bin == "" {
		restore := os.Getenv("POLYFIN_TEST_PG_RESTORE")
		if restore == "" {
			t.Skip("no PostgreSQL 18 or 19 tools configured")
		}
		bin = filepath.Dir(restore)
	}
	if _, err := exec.LookPath(filepath.Join(bin, "pg_ctl")); err != nil {
		t.Skip("a test restore needs PostgreSQL 18 or 19 server programs")
	}
	return bin + string(os.PathListSeparator) + os.Getenv("PATH")
}

// Tool gives the test binary a name of its own in dir. The name selects
// its behavior, the folder keeps each parallel test's files separate.
func Tool(t testing.TB, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, "test-"+name+".exe")
	testfs.Executable(t, path)
	return path
}

// Restore describes a backup from the first migration.
func Restore(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	migration, err := os.ReadFile(filepath.Join("..", "database", "migrations", "0001_server_identity.sql"))
	if err != nil {
		t.Fatal(err)
	}
	rows := fmt.Sprintf("COPY public.schema_migrations (version, name, checksum, applied_at) FROM stdin;\n1\tserver_identity\t%x\t2026-01-01\n\\.\n", sha256.Sum256(migration))
	if err := os.WriteFile(filepath.Join(dir, "migrations.sql"), []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	return Tool(t, dir, "pg_restore")
}

// Run dispatches subprocesses before TestMain starts any tests.
func Run() {
	dir, name := filepath.Split(os.Args[0])
	args := os.Args[1:]
	switch name {
	case "test-pg_dump.exe":
		for file, lines := range map[string][]string{"args": args, "env": os.Environ()} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(strings.Join(lines, "\n")), 0o600); err != nil {
				panic(err)
			}
		}
		output := os.Stdout
		for _, arg := range args {
			if path, ok := strings.CutPrefix(arg, "--file="); ok {
				var err error
				if output, err = os.Create(path); err != nil {
					panic(err)
				}
			}
		}
		fmt.Fprint(output, "PGDMP partial")
		if _, err := os.Stat(filepath.Join(dir, "fail")); err == nil {
			fmt.Fprintln(os.Stderr, "pg_dump: error: connection to server failed")
			os.Exit(1)
		}
		fmt.Fprint(output, " complete")
	case "test-pg_restore.exe":
		path := filepath.Join(dir, "migrations.sql")
		if _, err := os.Stat(path); os.IsNotExist(err) {
			os.Exit(0) // empty listing, not a backup
		}
		if slices.Contains(args, "--list") {
			fmt.Println("1; 0 0 TABLE DATA public schema_migrations polyfin\n2; 1 1 TABLE public settings polyfin")
			os.Exit(0)
		}
		if !slices.Contains(args, "--table=schema_migrations") {
			path = filepath.Join(dir, "data.sql")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			panic(err)
		}
		os.Stdout.Write(data)
	default:
		return
	}
	os.Exit(0)
}
