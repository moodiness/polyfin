package jellyfin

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

// A test can hold a real FFmpeg or ffprobe, count calls, or substitute a
// recorded analysis. Each test has its own files, including its executable.
func mediaTool(t *testing.T, real string) fakeProbe {
	t.Helper()
	f := fakeProbe{path: filepath.Join(t.TempDir(), "test-media.exe")}
	testfs.Executable(t, f.path)
	if real != "" {
		if err := os.WriteFile(f.path+".real", []byte(real), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f fakeProbe) hold(t *testing.T, containing string) {
	t.Helper()
	if err := os.WriteFile(f.path+".hold", []byte(containing), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.release(t) })
}

func (f fakeProbe) release(t *testing.T) {
	t.Helper()
	if err := os.Remove(f.path + ".hold"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func (p fakeProbe) mark(t *testing.T, what string, run int) {
	t.Helper()
	if err := os.WriteFile(p.path+"."+what+strconv.Itoa(run), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (p fakeProbe) runs() int {
	n := 0
	for {
		if _, err := os.Stat(p.path + ".run" + strconv.Itoa(n+1)); err != nil {
			return n
		}
		n++
	}
}

// Each run takes its number atomically before a waiting test can count it.
// Removing a hold (including during cleanup) releases the subprocess.
func runMediaTool() {
	path := os.Args[0]
	if filepath.Base(path) != "test-media.exe" {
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
	filter, err := os.ReadFile(path + ".hold")
	held := err == nil && strings.Contains(strings.Join(os.Args[1:], " "), string(filter))
	for exists(".hold"+run) || (held && exists(".hold")) {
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
