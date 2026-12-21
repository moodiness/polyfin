package netstack

import (
	"testing"

	gsync "gvisor.dev/gvisor/pkg/sync"
)

// gVisor parks network workers with this operation. Its ARM64 race
// implementation once compared the replacement instead of the old value,
// so workers could spin even when the tunnel had no packets to deliver.
func TestWorkerParkingCompareAndSwap(t *testing.T) {
	t.Parallel()
	const preparing, waiting = uintptr(1), uintptr(2)
	state := preparing
	if !gsync.RaceUncheckedAtomicCompareAndSwapUintptr(&state, preparing, waiting) || state != waiting {
		t.Fatalf("failed to park a prepared worker: state = %d", state)
	}
	if gsync.RaceUncheckedAtomicCompareAndSwapUintptr(&state, preparing, waiting) || state != waiting {
		t.Fatalf("parked an already waiting worker: state = %d", state)
	}
}
