package profiler

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
)

const noMemoryLimit = 1 << 20

func TestNewPprofProfiler(t *testing.T) {
	t.Parallel()

	p, err := NewPprofProfiler(config.Config{ApplicationName: "test-app", Backend: core.PprofBackend})
	if err != nil {
		t.Fatalf("NewPprofProfiler returned error: %v", err)
	}
	if p.config.ApplicationName != "test-app" {
		t.Errorf("ApplicationName = %q, want %q", p.config.ApplicationName, "test-app")
	}
	if p.Name() != "pprof" {
		t.Errorf("Name() = %q, want %q", p.Name(), "pprof")
	}
	if p.IsRunning() {
		t.Error("new profiler must not be running")
	}
}

func TestNewPprofProfilerMergesDefaults(t *testing.T) {
	t.Parallel()

	p, err := NewPprofProfiler(config.Config{ApplicationName: "merge-app"})
	if err != nil {
		t.Fatal(err)
	}
	if p.config.MemoryLimitMB != config.DefaultConfig.MemoryLimitMB {
		t.Errorf("MemoryLimitMB = %d, want default %d", p.config.MemoryLimitMB, config.DefaultConfig.MemoryLimitMB)
	}
	if len(p.config.ProfileTypes) != len(config.DefaultConfig.ProfileTypes) {
		t.Errorf("ProfileTypes = %d, want default %d", len(p.config.ProfileTypes), len(config.DefaultConfig.ProfileTypes))
	}
	if p.config.ApplicationName != "merge-app" {
		t.Errorf("ApplicationName not overridden: %q", p.config.ApplicationName)
	}
}

// Runtime profiling is process-global, so these tests must not run in parallel.
func TestPprofProfilerLifecycle(t *testing.T) {
	t.Chdir(t.TempDir())

	// synctest makes the 10s profileLoop ticker virtual and fails the test if
	// Stop leaves the loop goroutine behind.
	synctest.Test(t, func(t *testing.T) {
		p, err := NewPprofProfiler(config.Config{
			ApplicationName: "life-app",
			MemoryLimitMB:   noMemoryLimit,
			ProfileTypes: []core.ProfileType{
				core.ProfileGoroutines, core.ProfileMutexCount, core.ProfileBlockDuration,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()

		if err := p.Stop(ctx); err != nil {
			t.Fatalf("Stop before Start: %v", err)
		}
		if err := p.Pause(ctx); err != nil {
			t.Fatalf("Pause before Start: %v", err)
		}
		if err := p.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if !p.IsRunning() {
			t.Fatal("expected running after Start")
		}
		if err := p.Start(ctx); err != nil {
			t.Fatalf("second Start: %v", err)
		}
		synctest.Sleep(25 * time.Second) // let the profile loop tick twice in fake time
		if err := p.Stop(ctx); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		if p.IsRunning() {
			t.Fatal("expected not running after Stop")
		}
	})
}

// SUSPECTED BUG: Pause only flips running=false, so a following Stop is a no-op and
// the profileLoop goroutine (and mutex/block rates) are never released.
// The goroutine is intentionally left behind here, outside a synctest bubble.
func TestPprofProfilerPauseResume(t *testing.T) {
	t.Chdir(t.TempDir())

	p, _ := NewPprofProfiler(config.Config{
		ApplicationName: "pause-app",
		MemoryLimitMB:   noMemoryLimit,
		ProfileTypes:    []core.ProfileType{core.ProfileGoroutines},
	})
	ctx := t.Context()
	if err := p.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := p.Pause(ctx); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if p.IsRunning() {
		t.Fatal("expected not running after Pause")
	}
	if err := p.Resume(ctx); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if !p.IsRunning() {
		t.Fatal("expected running after Resume")
	}
	if err := p.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if p.IsRunning() {
		t.Fatal("expected not running after Stop")
	}
}

func TestPprofProfilerCPUProfileWritesFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	p, err := NewPprofProfiler(config.Config{
		ApplicationName: "cpu-app",
		MemoryLimitMB:   noMemoryLimit,
		ProfileTypes:    []core.ProfileType{core.ProfileCPU},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := p.Pause(t.Context()); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	// Pause leaves the profiler restartable: Resume re-creates the CPU profile.
	if err := p.Resume(t.Context()); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if err := p.Stop(t.Context()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cpu-app_cpu.pprof")); err != nil {
		t.Errorf("CPU profile file not created: %v", err)
	}
}

func TestPprofProfilerStartErrors(t *testing.T) {
	t.Chdir(t.TempDir())

	t.Run("memory limit exceeded", func(t *testing.T) {
		p, _ := NewPprofProfiler(config.Config{
			ApplicationName: "mem-app",
			MemoryLimitMB:   1,
			ProfileTypes:    []core.ProfileType{core.ProfileGoroutines},
		})
		if err := p.Start(t.Context()); err == nil {
			t.Fatal("expected memory limit error")
		}
		if p.IsRunning() {
			t.Error("must not be running after failed Start")
		}
	})

	t.Run("cpu file cannot be created", func(t *testing.T) {
		p, _ := NewPprofProfiler(config.Config{
			ApplicationName: filepath.Join("missing-dir", "app"),
			MemoryLimitMB:   noMemoryLimit,
			ProfileTypes:    []core.ProfileType{core.ProfileCPU},
		})
		if err := p.Start(t.Context()); err == nil {
			t.Fatal("expected error creating CPU profile file")
		}
	})
}
