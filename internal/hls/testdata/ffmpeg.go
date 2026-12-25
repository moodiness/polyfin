// A test-only FFmpeg process. Each instance uses its own files so the
// server can run unrelated jobs in parallel without changing its environment.
package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	self = os.Args[0]
	mode = strings.TrimSuffix(filepath.Base(self), ".exe")
	args = os.Args[1:]
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func record(line string) {
	f, err := os.OpenFile(self+".runs", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	check(err)
	_, err = fmt.Fprintln(f, line)
	check(err)
	check(f.Close())
}

func input() string {
	b, err := os.ReadFile(self + ".input")
	check(err)
	return string(b)
}

func fail(message string, code int) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(code)
}

func main() {
	line := strings.Join(args, " ")
	switch mode {
	case "success":
		return
	case "failure":
		fail(input(), 1)
	case "nvenc-list":
		record(line)
		if !strings.Contains(line, "-c:v h264_nvenc -gpu list") {
			fail("expected the encoder's device list", 1)
		}
		fmt.Fprintln(os.Stderr, input())
	case "nvenc", "vaapi":
		if strings.Contains(line, "_"+mode) {
			record(mode)
			if mode == "vaapi" {
				fail(input(), 134)
			}
			fail(input(), 1)
		}
		fail("No device available for the encoder", 1)
	case "index", "subtitle":
		if mode == "index" {
			record(strings.Join(args, "\n") + "\n--")
		}
		for _, arg := range args {
			if mode == "index" && strings.HasSuffix(arg, ".idx") {
				if data, err := os.ReadFile(arg); err == nil {
					check(os.WriteFile(self+".runs.idx", data, 0o600))
				}
			}
			if mode == "subtitle" && strings.HasSuffix(arg, ".sup") {
				if info, err := os.Stat(arg); err == nil && info.Mode().IsRegular() {
					record(arg)
				}
			}
		}
		os.Exit(1)
	case "seek":
		record(line)
		forward()
	case "cut", "cut-once", "fault":
		if !slices.Contains(args, "pipe:1") {
			forward()
			return
		}
		_, previous := os.Stat(self + ".runs")
		record("run")
		if mode == "cut-once" && previous == nil {
			forward()
			return
		}
		data, err := os.ReadFile(self + ".mp4")
		check(err)
		_, err = os.Stdout.Write(data)
		check(err)
		if mode == "fault" {
			fail("a fault", 1)
		}
		fail("Invalid NAL unit size", 134)
	case "live", "switch", "held", "stream", "unrenamed":
		if strings.Contains(line, "-f hls") {
			mux(line)
		}
	default:
		panic("unknown FFmpeg fixture " + mode)
	}
}

// Run real probes and jobs. For Windows loopback outputs the manager
// verifies the connecting process, so relay progress from the child.
func forward() {
	cmd := exec.Command(input(), args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if i := slices.Index(cmd.Args, "-progress"); i >= 0 {
		if addr, tcp := strings.CutPrefix(cmd.Args[i+1], "tcp://"); tcp {
			conn, err := net.Dial("tcp", addr)
			check(err)
			defer conn.Close()
			cmd.Args[i+1] = "pipe:2"
			cmd.Stderr = io.MultiWriter(os.Stderr, conn)
		} else {
			cmd.ExtraFiles = []*os.File{os.NewFile(3, "progress")}
		}
	}
	if err := cmd.Run(); err != nil {
		if status, ok := err.(*exec.ExitError); ok {
			os.Exit(status.ExitCode())
		}
		panic(err)
	}
}

func option(name string) string {
	if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Publish complete files as FFmpeg does. A reader on Windows may still
// have the old playlist open at the instant of the rename.
func publish(path, text string, leaveTemporary bool) {
	tmp := path + ".tmp"
	check(os.WriteFile(tmp, []byte(text), 0o600))
	if leaveTemporary {
		return
	}
	for until := time.Now().Add(time.Second); ; {
		err := os.Rename(tmp, path)
		if err == nil || time.Now().After(until) {
			check(err)
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func mux(line string) {
	if mode == "switch" && strings.Contains(line, "silent.ts") {
		os.Exit(1)
	}
	if mode == "live" {
		record(line)
	}
	playlist := args[len(args)-1]
	flags := option("-hls_flags")
	start, _ := strconv.Atoi(option("-start_number"))
	length, _, _ := strings.Cut(option("-t"), ".")
	left, _ := strconv.Atoi(length)
	var list strings.Builder
	list.WriteString("#EXTM3U\n")
	if mode == "stream" {
		list.WriteString("#EXT-X-VERSION:6\n")
	}
	if mode == "stream" || mode == "held" {
		list.WriteString("#EXT-X-TARGETDURATION:3\n")
	}
	if mode != "held" && mode != "unrenamed" {
		fmt.Fprintf(&list, "#EXT-X-MEDIA-SEQUENCE:%d\n", start)
		if strings.Contains(flags, "discont_start") {
			list.WriteString("#EXT-X-DISCONTINUITY\n")
		}
	}
	for n := start; exists(self); n++ {
		duration, data := 3, "segment"
		switch mode {
		case "stream":
			data += " " + strconv.Itoa(n)
		case "held":
			if n == 0 {
				duration = 1
			} else {
				for !exists(self + ".release." + strconv.Itoa(n)) {
					if !exists(self) {
						return
					}
					time.Sleep(50 * time.Millisecond)
				}
			}
		case "unrenamed":
			if left <= 0 {
				return
			}
			duration = min(duration, left)
			left -= duration
		}
		name := strconv.Itoa(n) + ".ts"
		publish(filepath.Join(filepath.Dir(playlist), name), data, false)
		if mode == "live" || mode == "switch" {
			fmt.Fprintf(&list, "#EXTINF:3,\n%s\n", name)
		} else {
			fmt.Fprintf(&list, "#EXTINF:%d.000000,\n%s\n", duration, name)
		}
		if mode == "live" && !strings.Contains(flags, "omit_endlist") {
			list.WriteString("#EXT-X-ENDLIST\n")
		}
		publish(playlist, list.String(), mode == "unrenamed" && left == 0)
		switch mode {
		case "switch":
			if strings.Contains(line, "fail.ts") {
				os.Exit(1)
			}
			return
		case "live":
			return
		case "stream":
			time.Sleep(20 * time.Millisecond)
		}
	}
}
