package serverstats

import (
	"testing"
	"time"
)

// clocked is a sampler of the proc folder proc, whose process has used
// used of the processor at the time now gives.
func clocked(proc string, now *time.Time, used *time.Duration) *Sampler {
	return &Sampler{proc: proc, cpus: 2, pageSize: 4096, now: func() time.Time { return *now },
		processCPU: func() (time.Duration, bool) { return *used, true }}
}

func value(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

// The host's processor and memory are read from /proc's stat, meminfo
// and self/statm: the processor's share between two samples, idle and
// iowait counted as not busy, and the memory held now.
func TestASampleReadsTheHostFromProc(t *testing.T) {
	t.Parallel()
	now, used := time.Unix(1_700_000_000, 0), time.Duration(0)
	s := clocked("testdata/first", &now, &used)
	if _, ok := s.Sample(); ok {
		t.Fatal("the first sample has nothing to measure from")
	}
	s.proc = "testdata/second"
	now, used = now.Add(6*time.Second), 3*time.Second
	sample, ok := s.Sample()
	if !ok {
		t.Fatal("no sample")
	}
	// 1000 of the 1500 ticks busy; 3 s of two processors' 12; 6 GB of 8
	// in use; 50000 pages of 4096 bytes, of 8 GB.
	for name, got := range map[string]any{"host processor": value(sample.HostCPU), "process processor": value(sample.ProcessCPU),
		"host memory": value(sample.HostMemory), "process memory": value(sample.ProcessMemory)} {
		want := map[string]any{"host processor": 66.667, "process processor": 25.0, "host memory": 75.0, "process memory": 2.5}[name]
		if got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

// Without /proc, as off Linux, a sample tells the process's share of the
// processor alone.
func TestASampleWithoutProcTellsTheProcessorAlone(t *testing.T) {
	t.Parallel()
	now, used := time.Unix(1_700_000_000, 0), time.Duration(0)
	s := clocked("", &now, &used)
	s.Sample()
	now, used = now.Add(6*time.Second), 12*time.Second
	sample, ok := s.Sample()
	if !ok || value(sample.ProcessCPU) != 100.0 || sample.HostCPU != nil || sample.HostMemory != nil || sample.ProcessMemory != nil {
		t.Errorf("sample: %v %v %v %v %v", ok, value(sample.ProcessCPU), value(sample.HostCPU), value(sample.HostMemory), value(sample.ProcessMemory))
	}
}

// A proc folder whose files cannot be read, or hold something else,
// leaves the host's figures out rather than making them up.
func TestUnreadableProcFilesLeaveTheHostOut(t *testing.T) {
	t.Parallel()
	now, used := time.Unix(1_700_000_000, 0), time.Duration(0)
	s := clocked("testdata/missing", &now, &used)
	s.Sample()
	now, used = now.Add(6*time.Second), time.Second
	sample, ok := s.Sample()
	if !ok || sample.HostCPU != nil || sample.HostMemory != nil || sample.ProcessMemory != nil || sample.ProcessCPU == nil {
		t.Errorf("sample: %v %+v", ok, sample)
	}
}
