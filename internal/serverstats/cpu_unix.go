//go:build !windows

package serverstats

import (
	"syscall"
	"time"
)

// processCPU is the processor time the process used so far, its own and
// the system's on its behalf.
func processCPU() (time.Duration, bool) {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		return 0, false
	}
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano()), true
}
