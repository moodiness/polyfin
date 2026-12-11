// Package serverstats samples how busy the host and Polyfin's own process
// are: the share of the processor each uses, and the share of the host's
// memory each holds, in percent. The host's figures, and the process's
// share of the host's memory, are read from /proc, on Linux only: inside a
// container, /proc tells the host's. Elsewhere only the process's share of
// the processor is known.
package serverstats

import (
	"bufio"
	"bytes"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

// Sample is what a Sampler measured since its previous sample, each in
// percent, rounded to three decimals; nil when it is not known.
type Sample struct {
	HostCPU, ProcessCPU       *float64
	HostMemory, ProcessMemory *float64
}

// Sampler measures the processor's use between its samples. It is not
// safe for use by several goroutines at once.
type Sampler struct {
	// proc is the folder of the proc filesystem, empty where there is
	// none to read.
	proc string
	// cpus is how many processors the process's time is shared by.
	cpus int
	// pageSize is the size of the pages /proc/self/statm counts.
	pageSize int
	// now is a monotonic clock, and processCPU the processor time the
	// process used so far, false when it cannot be read.
	now        func() time.Time
	processCPU func() (time.Duration, bool)

	primed      bool
	at          time.Time
	process     time.Duration
	hostKnown   bool
	idle, total uint64
}

// New returns a sampler of the host Polyfin runs on.
func New() *Sampler {
	proc := ""
	if runtime.GOOS == "linux" {
		proc = "/proc"
	}
	return &Sampler{proc: proc, cpus: runtime.NumCPU(), pageSize: os.Getpagesize(), now: time.Now, processCPU: processCPU}
}

// Sample measures the use of the processor since the previous sample, and
// the memory held now. The first sample, which has nothing to measure the
// processor's use from, only starts the count, and reports false, as does
// a sample when the process's time cannot be read.
func (s *Sampler) Sample() (Sample, bool) {
	now := s.now()
	process, ok := s.processCPU()
	if !ok {
		return Sample{}, false
	}
	idle, total, hostKnown := s.hostCPU()
	defer func() {
		s.primed, s.at, s.process = true, now, process
		s.idle, s.total, s.hostKnown = idle, total, hostKnown
	}()
	elapsed := now.Sub(s.at)
	if !s.primed || elapsed <= 0 {
		return Sample{}, false
	}
	var sample Sample
	sample.ProcessCPU = percent(float64(process-s.process) / float64(elapsed) / float64(s.cpus))
	if hostKnown && s.hostKnown && total > s.total {
		busy := (total - s.total) - min(idle-s.idle, total-s.total)
		sample.HostCPU = percent(float64(busy) / float64(total-s.total))
	}
	if memTotal, available, ok := s.hostMemory(); ok {
		sample.HostMemory = percent(float64(memTotal-min(available, memTotal)) / float64(memTotal))
		if resident, ok := s.resident(); ok {
			sample.ProcessMemory = percent(float64(resident) / float64(memTotal))
		}
	}
	return sample, true
}

// percent is share in percent, between 0 and 100, rounded to three
// decimals.
func percent(share float64) *float64 {
	value := math.Round(min(max(share*100, 0), 100)*1000) / 1000
	return &value
}

// hostCPU reads the time the host's processors spent idle, waiting for
// the disks included, and in all, in ticks, from the first line of
// /proc/stat: user, nice, system, idle, iowait, irq, softirq and steal.
// The guests' time is counted in the user's already.
func (s *Sampler) hostCPU() (idle, total uint64, ok bool) {
	if s.proc == "" {
		return 0, 0, false
	}
	data, err := os.ReadFile(filepath.Join(s.proc, "stat"))
	if err != nil {
		return 0, 0, false
	}
	line, _, _ := bytes.Cut(data, []byte("\n"))
	fields := bytes.Fields(line)
	if len(fields) < 5 || string(fields[0]) != "cpu" {
		return 0, 0, false
	}
	for i, field := range fields[1:min(len(fields), 9)] {
		value, err := strconv.ParseUint(string(field), 10, 64)
		if err != nil {
			return 0, 0, false
		}
		total += value
		// The fourth is idle, the fifth iowait.
		if i == 3 || i == 4 {
			idle += value
		}
	}
	return idle, total, true
}

// hostMemory reads the host's memory and how much of it is available, in
// bytes, from /proc/meminfo.
func (s *Sampler) hostMemory() (total, available uint64, ok bool) {
	if s.proc == "" {
		return 0, 0, false
	}
	file, err := os.Open(filepath.Join(s.proc, "meminfo"))
	if err != nil {
		return 0, 0, false
	}
	defer file.Close()
	var totalSet, availableSet bool
	scanner := bufio.NewScanner(file)
	for scanner.Scan() && !(totalSet && availableSet) {
		fields := bytes.Fields(scanner.Bytes())
		if len(fields) < 2 {
			continue
		}
		kib, err := strconv.ParseUint(string(fields[1]), 10, 64)
		if err != nil {
			continue
		}
		switch string(fields[0]) {
		case "MemTotal:":
			total, totalSet = kib*1024, true
		case "MemAvailable:":
			available, availableSet = kib*1024, true
		}
	}
	return total, available, totalSet && availableSet && total > 0
}

// resident reads the memory the process holds, in bytes, from the second
// field of /proc/self/statm, in pages.
func (s *Sampler) resident() (uint64, bool) {
	data, err := os.ReadFile(filepath.Join(s.proc, "self", "statm"))
	if err != nil {
		return 0, false
	}
	fields := bytes.Fields(data)
	if len(fields) < 2 {
		return 0, false
	}
	pages, err := strconv.ParseUint(string(fields[1]), 10, 64)
	if err != nil {
		return 0, false
	}
	return pages * uint64(s.pageSize), true
}
