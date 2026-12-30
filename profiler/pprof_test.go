package profiler

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

// The profiler uses the config it is given, like the Pyroscope profiler. Defaults are not merged in:
// a default memory limit of 50 MB, compared with the memory of the whole process, would stop most
// applications from starting it.
func TestNewPprofProfilerUsesConfigAsIs(t *testing.T) {
	t.Parallel()

	p, err := NewPprofProfiler(config.Config{ApplicationName: "as-is-app"})
	if err != nil {
		t.Fatal(err)
	}
	if p.config.MemoryLimitMB != 0 {
		t.Errorf("MemoryLimitMB = %d, want 0 (no limit)", p.config.MemoryLimitMB)
	}
	if len(p.config.ProfileTypes) != 0 {
		t.Errorf("ProfileTypes = %v, want none", p.config.ProfileTypes)
	}
	if p.config.ApplicationName != "as-is-app" {
		t.Errorf("ApplicationName = %q", p.config.ApplicationName)
	}
}

// Without a configured limit, Start must not refuse because the process is big.
func TestPprofProfilerStartWithoutLimitIgnoresProcessSize(t *testing.T) {
	ballast := make([]byte, 80<<20)
	for i := 0; i < len(ballast); i += 4096 {
		ballast[i] = 1 // touch the pages so the memory is really taken
	}
	t.Cleanup(func() { runtime.KeepAlive(ballast) })

	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if m.Sys < 60<<20 {
		t.Skipf("process memory is only %d MB, cannot test a big process", m.Sys>>20)
	}

	p, err := NewPprofProfiler(config.Config{
		ApplicationName: "big-process",
		ProfileTypes:    []core.ProfileType{core.ProfileGoroutines},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Start(t.Context()); err != nil {
		t.Fatalf("Start refused although no memory limit is set: %v", err)
	}
	t.Cleanup(func() { _ = p.Stop(t.Context()) })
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

// newLifecycleProfiler builds a profiler that exercises the loop plus the mutex rate.
func newLifecycleProfiler(t *testing.T, types ...core.ProfileType) *PprofProfiler {
	t.Helper()
	p, err := NewPprofProfiler(config.Config{
		ApplicationName: "life-app",
		MemoryLimitMB:   noMemoryLimit,
		ProfileTypes:    types,
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// synctest fails a test whose bubble ends with a goroutine still blocked, so a
// leaked profileLoop is detected without sleeping.
func TestPprofProfilerStartPauseStop(t *testing.T) {
	t.Chdir(t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		p := newLifecycleProfiler(t, core.ProfileGoroutines, core.ProfileMutexCount)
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
		if got := runtime.SetMutexProfileFraction(-1); got != 0 {
			t.Errorf("mutex profile fraction after Pause = %d, want 0", got)
		}
		synctest.Wait() // the loop goroutine must have exited by now
		if err := p.Stop(ctx); err != nil {
			t.Fatalf("Stop after Pause: %v", err)
		}
	})
}

func TestPprofProfilerStartPauseResumeStop(t *testing.T) {
	t.Chdir(t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		p := newLifecycleProfiler(t, core.ProfileGoroutines, core.ProfileMutexCount)
		ctx := t.Context()
		if err := p.Start(ctx); err != nil {
			t.Fatal(err)
		}
		if err := p.Pause(ctx); err != nil {
			t.Fatalf("Pause: %v", err)
		}
		if err := p.Resume(ctx); err != nil {
			t.Fatalf("Resume: %v", err)
		}
		if !p.IsRunning() {
			t.Fatal("expected running after Resume")
		}
		if got := runtime.SetMutexProfileFraction(-1); got != 1 {
			t.Errorf("mutex profile fraction after Resume = %d, want 1", got)
		}
		synctest.Sleep(25 * time.Second)
		if err := p.Stop(ctx); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		if p.IsRunning() {
			t.Fatal("expected not running after Stop")
		}
		if got := runtime.SetMutexProfileFraction(-1); got != 0 {
			t.Errorf("mutex profile fraction after Stop = %d, want 0", got)
		}
	})
}

func TestPprofProfilerStartStopStartStop(t *testing.T) {
	t.Chdir(t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		p := newLifecycleProfiler(t, core.ProfileGoroutines)
		ctx := t.Context()
		for i := range 2 {
			if err := p.Start(ctx); err != nil {
				t.Fatalf("Start #%d: %v", i, err)
			}
			if err := p.Stop(ctx); err != nil {
				t.Fatalf("Stop #%d: %v", i, err)
			}
		}
	})
}

// openFilesWithSuffix counts open file descriptors that point at a path ending in suffix.
// It relies on /proc/self/fd, so it skips on systems without it.
func openFilesWithSuffix(t *testing.T, suffix string) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skipf("cannot list open file descriptors: %v", err)
	}
	n := 0
	for _, e := range entries {
		if target, err := os.Readlink("/proc/self/fd/" + e.Name()); err == nil && strings.HasSuffix(target, suffix) {
			n++
		}
	}
	return n
}

func TestPprofProfilerCPUFileClosed(t *testing.T) {
	t.Chdir(t.TempDir())

	newCPU := func(name string) *PprofProfiler {
		p, err := NewPprofProfiler(config.Config{
			ApplicationName: name,
			MemoryLimitMB:   noMemoryLimit,
			ProfileTypes:    []core.ProfileType{core.ProfileCPU},
		})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	t.Run("closed on Stop and Pause", func(t *testing.T) {
		for name, stop := range map[string]func(*PprofProfiler) error{
			"Stop":  func(p *PprofProfiler) error { return p.Stop(t.Context()) },
			"Pause": func(p *PprofProfiler) error { return p.Pause(t.Context()) },
		} {
			p := newCPU("close-" + name)
			if err := p.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			f := p.cpuFile
			if f == nil {
				t.Fatalf("%s: profiler does not keep the CPU profile file", name)
			}
			if err := stop(p); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); !errors.Is(err, os.ErrClosed) {
				t.Errorf("%s: CPU profile file still open (Close err = %v)", name, err)
			}
		}
	})

	t.Run("closed when StartCPUProfile fails", func(t *testing.T) {
		first := newCPU("first")
		if err := first.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = first.Stop(t.Context()) })

		second := newCPU("second")
		if err := second.Start(t.Context()); err == nil {
			_ = second.Stop(t.Context())
			t.Fatal("expected StartCPUProfile to fail while another CPU profile is active")
		}
		if second.IsRunning() {
			t.Error("must not be running after failed Start")
		}
		if n := openFilesWithSuffix(t, "second_cpu.pprof"); n != 0 {
			t.Errorf("%d descriptors still point at second_cpu.pprof (CPU profile file leaked)", n)
		}
	})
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

	t.Run("application name must not leave the working directory", func(t *testing.T) {
		parent := t.TempDir()
		work := filepath.Join(parent, "work")
		if err := os.Mkdir(work, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(work)
		for _, name := range []string{"../escape", "sub/app"} {
			p, _ := NewPprofProfiler(config.Config{
				ApplicationName: name,
				MemoryLimitMB:   noMemoryLimit,
				ProfileTypes:    []core.ProfileType{core.ProfileCPU},
			})
			err := p.Start(t.Context())
			if err == nil {
				_ = p.Stop(t.Context())
			}
			if err == nil || !strings.Contains(err.Error(), "application name") {
				t.Errorf("name %q: err = %v, want application name error", name, err)
			}
		}
		if _, err := os.Stat(filepath.Join(parent, "escape_cpu.pprof")); err == nil {
			t.Error("CPU profile was written outside the working directory")
		}
	})
}
