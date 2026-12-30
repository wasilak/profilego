package memory

import (
	"errors"
	"runtime"
	"runtime/debug"
	"testing"
	"testing/synctest"
	"time"
)

func TestIsWithinLimit(t *testing.T) {
	t.Parallel()

	const mb = 1024 * 1024
	tests := []struct {
		name    string
		limitMB int64
		usage   uint64
		want    bool
	}{
		{"no limit", 0, 10_000 * mb, true},
		{"negative limit", -1, 10_000 * mb, true},
		{"below", 100, 50 * mb, true},
		{"equal", 100, 100 * mb, true},
		{"above", 100, 101 * mb, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mm := NewMemoryMonitor(tc.limitMB)
			mm.usageFunc = func() uint64 { return tc.usage }
			if got := mm.IsWithinLimit(); got != tc.want {
				t.Errorf("IsWithinLimit() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMonitorAccessors(t *testing.T) {
	t.Parallel()

	mm := NewMemoryMonitor(10)
	mm.usageFunc = func() uint64 { return 3 * 1024 * 1024 }

	if got := mm.GetMemoryUsage(); got != 3 {
		t.Errorf("GetMemoryUsage() = %v, want 3", got)
	}
	if got := mm.GetMemoryLimit(); got != 10 {
		t.Errorf("GetMemoryLimit() = %d, want 10", got)
	}
	mm.SetLimit(2)
	if got := mm.GetMemoryLimit(); got != 2 {
		t.Errorf("GetMemoryLimit() after SetLimit = %d, want 2", got)
	}
	if mm.IsWithinLimit() {
		t.Error("3 MB usage must exceed the 2 MB limit")
	}
}

func TestDefaultUsageFunc(t *testing.T) {
	t.Parallel()

	if getCurrentMemoryUsage() == 0 {
		t.Error("runtime must report non-zero memory")
	}
	if !NewMemoryMonitor(1 << 20).IsWithinLimit() {
		t.Error("a 1 TB limit must not be exceeded")
	}
}

// The monitor loop ticks every 5s; synctest runs it in fake time and fails
// the test if Stop leaves the goroutine behind.
func TestMonitorStartStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mm := NewMemoryMonitor(1)
		calls := 0
		mm.usageFunc = func() uint64 { calls++; return 1 << 30 } // always over the limit

		mm.Start()
		mm.Start() // idempotent: must not start a second loop
		synctest.Sleep(11 * time.Second)
		mm.Stop()
		mm.Stop() // idempotent: must not close the channel twice

		if calls != 2 {
			t.Errorf("usage sampled %d times in 11s, want 2", calls)
		}
	})
}

func TestCheckMemoryLimit(t *testing.T) {
	t.Parallel()

	if err := CheckMemoryLimit(1 << 20); err != nil {
		t.Fatalf("huge limit must pass: %v", err)
	}

	live := make([]byte, 8<<20) // keep a few MB of live heap above the 1 MB limit
	for i := 0; i < len(live); i += 4096 {
		live[i] = 1
	}
	err := CheckMemoryLimit(1)
	runtime.KeepAlive(live)
	var memErr *MemoryError
	if !errors.As(err, &memErr) {
		t.Fatalf("err = %v, want *MemoryError", err)
	}
	if memErr.LimitMB != 1 || memErr.CurrentMB <= 1 || memErr.Error() == "" {
		t.Errorf("unexpected MemoryError: %+v", memErr)
	}
}

// Memory the program already freed must not count against the limit.
func TestCheckMemoryLimitIgnoresFreedMemory(t *testing.T) {
	ballast := make([]byte, 120<<20)
	for i := 0; i < len(ballast); i += 4096 {
		ballast[i] = 1
	}
	runtime.KeepAlive(ballast)
	ballast = nil
	runtime.GC()
	debug.FreeOSMemory()

	if err := CheckMemoryLimit(100); err != nil {
		t.Fatalf("CheckMemoryLimit(100) after freeing 120 MB: %v", err)
	}
}

// MemoryMonitor must use the same measure as CheckMemoryLimit: freed memory does not count.
func TestMemoryMonitorIgnoresFreedMemory(t *testing.T) {
	ballast := make([]byte, 120<<20)
	for i := 0; i < len(ballast); i += 4096 {
		ballast[i] = 1
	}
	runtime.KeepAlive(ballast)
	ballast = nil
	runtime.GC()
	debug.FreeOSMemory()

	mm := NewMemoryMonitor(100)
	if !mm.IsWithinLimit() {
		t.Fatalf("monitor reports %.1f MB, over the 100 MB limit, after freeing 120 MB", mm.GetMemoryUsage())
	}
}
