// Package testfs provides filesystem fixtures for tests.
package testfs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

// errPrivilegeNotHeld is ERROR_PRIVILEGE_NOT_HELD, Windows' answer to a
// user without the right to make symbolic links, outside developer mode.
const errPrivilegeNotHeld = syscall.Errno(1314)

// Symlink makes a symbolic link at link leading to target; the test is
// skipped where the user may not make one.
func Symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	err := os.Symlink(target, link)
	if runtime.GOOS == "windows" && errors.Is(err, errPrivilegeNotHeld) {
		t.Skip("this user may not make symbolic links:", err)
	}
	if err != nil {
		t.Fatal(err)
	}
}
