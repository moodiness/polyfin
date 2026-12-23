// Package mediatool gives tests a portable FFmpeg or ffprobe stand-in.
package mediatool

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/testfs"
)

// New can hold a real FFmpeg or ffprobe, count calls, or substitute a
// recorded analysis. Each test has its own files, including its executable.
func New(t testing.TB, real string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test-media.exe")
	testfs.Executable(t, path)
	if real != "" {
		if err := os.WriteFile(path+".real", []byte(real), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// Hold blocks calls whose arguments contain the given text until Release.
func Hold(t testing.TB, path, containing string) {
	t.Helper()
	// A subprocess may still be reading the filter when Release runs.
	// Keep it separate from the marker, which subprocesses only stat.
	if err := os.WriteFile(path+".hold", []byte(containing), 0o600); err != nil {
		t.Fatal(err)
	}
	Mark(t, path, "hold", 0)
	t.Cleanup(func() { Release(t, path) })
}

// Release lets held calls proceed.
func Release(t testing.TB, path string) {
	t.Helper()
	if err := os.Remove(path + ".hold0"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

// Mark holds or fails one numbered call. At zero, a hold applies to
// calls matching Hold's filter and a failure applies to all calls.
func Mark(t testing.TB, path, what string, run int) {
	t.Helper()
	if err := os.WriteFile(path+"."+what+strconv.Itoa(run), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Runs counts the calls started, including any still waiting.
func Runs(path string) int {
	n := 0
	for {
		if _, err := os.Stat(path + ".run" + strconv.Itoa(n+1)); err != nil {
			return n
		}
		n++
	}
}

// Run is called from TestMain before running tests.
// Each run takes its number atomically before a waiting test can count it.
// Removing a hold (including during cleanup) releases the subprocess.
func Run() {
	path := os.Args[0]
	if filepath.Base(path) != "test-media.exe" {
		// The helpers run this same test binary. Under -race its default
		// one-second exit sleep counts against ffprobe's deadline, even
		// after it has written the entire reply. TestMain runs after the
		// parent's race runtime has read its options, so only children
		// inherit this default. Keep any explicit settings.
		if flags := os.Getenv("GORACE"); !strings.Contains(flags, "atexit_sleep_ms=") {
			if err := os.Setenv("GORACE", strings.TrimSpace("atexit_sleep_ms=0 "+flags)); err != nil {
				panic(err)
			}
		}
		return
	}
	if filters, err := os.ReadFile(path + ".filters"); err == nil {
		if len(os.Args) < 3 {
			os.Exit(1)
		}
		switch os.Args[2] {
		case "-encoders":
			fmt.Print(" V....D libx264 H.264\n V....D libx265 HEVC\n A....D aac AAC\n")
		case "-filters":
			os.Stdout.Write(filters)
		default:
			os.Exit(1)
		}
		os.Exit(0)
	}
	n := 1
	for {
		err := os.Mkdir(path+".run"+strconv.Itoa(n), 0o700)
		if err == nil {
			break
		}
		if !os.IsExist(err) {
			panic(err)
		}
		n++
	}
	run := strconv.Itoa(n)
	exists := func(suffix string) bool { _, err := os.Stat(path + suffix); return err == nil }
	// Tests that inspect the command line create an empty .args file.
	// Record media commands only, leaving capability checks out.
	if out, err := os.OpenFile(path+".args", os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		if len(os.Args) >= 3 && (os.Args[2] == "-encoders" || os.Args[2] == "-filters") {
			out.Close()
			os.Exit(0)
		}
		if _, err := fmt.Fprintln(out, strings.Join(os.Args[1:], " ")); err != nil {
			panic(err)
		}
		out.Close()
	}
	if data, err := os.ReadFile(path + ".delay"); err == nil {
		d, err := time.ParseDuration(string(data))
		if err != nil {
			panic(err)
		}
		time.Sleep(d)
	}
	filter, err := os.ReadFile(path + ".hold")
	held := err == nil && strings.Contains(strings.Join(os.Args[1:], " "), string(filter))
	for exists(".hold"+run) || (held && exists(".hold0")) {
		time.Sleep(10 * time.Millisecond)
	}
	if exists(".fail0") || exists(".fail"+run) {
		fmt.Fprintln(os.Stderr, "Invalid data found when processing input")
		os.Exit(1)
	}
	if real, err := os.ReadFile(path + ".real"); err == nil {
		cmd := exec.Command(string(real), os.Args[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			os.Exit(1)
		}
	} else {
		data, err := os.ReadFile(path + ".json")
		if err != nil {
			panic(err)
		}
		os.Stdout.Write(data)
	}
	os.Exit(0)
}
