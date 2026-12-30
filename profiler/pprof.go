package profiler

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
	"time"

	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
	"github.com/wasilak/profilego/internal/memory"
)

// PprofProfiler implements the Profiler interface for pprof
type PprofProfiler struct {
	mu      sync.RWMutex
	config  config.Config
	running bool
	stopCh  chan struct{}
	cpuFile *os.File
}

// NewPprofProfiler creates a new pprof profiler
func NewPprofProfiler(cfg config.Config) (*PprofProfiler, error) {
	// Use the config as-is, like NewPyroscopeProfiler: defaults belong to the caller.
	return &PprofProfiler{config: cfg}, nil
}

// Name returns the profiler's identifier
func (pp *PprofProfiler) Name() string {
	return "pprof"
}

// Start begins profiling
func (pp *PprofProfiler) Start(ctx context.Context) error {
	pp.mu.Lock()
	defer pp.mu.Unlock()

	if pp.running {
		return nil // Already running
	}

	// Check memory limit before starting
	if pp.config.MemoryLimitMB > 0 {
		if err := memory.CheckMemoryLimit(pp.config.MemoryLimitMB); err != nil {
			return err
		}
	}

	// Start profiling based on configured profile types
	for _, profileType := range pp.config.ProfileTypes {
		switch profileType {
		case core.ProfileCPU:
			// The name becomes a file name in the working directory: no path parts.
			if strings.ContainsAny(pp.config.ApplicationName, "/"+string(filepath.Separator)) {
				return fmt.Errorf("application name %q must not contain path separators", pp.config.ApplicationName)
			}
			f, err := os.Create(pp.config.ApplicationName + "_cpu.pprof")
			if err != nil {
				return err
			}
			if err := pprof.StartCPUProfile(f); err != nil {
				_ = f.Close()
				return err
			}
			pp.cpuFile = f
		case core.ProfileGoroutines:
			// Goroutine profiling is ongoing, no need to start
			slog.DebugContext(ctx, "Goroutine profiling is ongoing")
		case core.ProfileMutexCount, core.ProfileMutexDuration:
			runtime.SetMutexProfileFraction(1) // Enable mutex profiling
		case core.ProfileBlockCount, core.ProfileBlockDuration:
			runtime.SetBlockProfileRate(1) // Enable block profiling
		}
	}

	pp.running = true

	// Start a goroutine to periodically profile if needed
	pp.stopCh = make(chan struct{})
	go pp.profileLoop(pp.stopCh)

	return nil
}

// Stop gracefully stops profiling
func (pp *PprofProfiler) Stop(ctx context.Context) error {
	pp.mu.Lock()
	defer pp.mu.Unlock()

	pp.stopLocked()
	return nil
}

// Pause temporarily stops profiling and releases all resources; Resume starts again
func (pp *PprofProfiler) Pause(ctx context.Context) error {
	pp.mu.Lock()
	defer pp.mu.Unlock()

	pp.stopLocked()
	return nil
}

// stopLocked stops profiling and releases resources; pp.mu must be held
func (pp *PprofProfiler) stopLocked() {
	if !pp.running {
		return
	}

	// Stop profiling based on configured profile types
	for _, profileType := range pp.config.ProfileTypes {
		switch profileType {
		case core.ProfileCPU:
			pprof.StopCPUProfile()
		case core.ProfileMutexCount, core.ProfileMutexDuration:
			runtime.SetMutexProfileFraction(0) // Disable mutex profiling
		case core.ProfileBlockCount, core.ProfileBlockDuration:
			runtime.SetBlockProfileRate(0) // Disable block profiling
		}
	}

	if pp.cpuFile != nil {
		_ = pp.cpuFile.Close()
		pp.cpuFile = nil
	}

	// Notify the profile loop to stop (stopCh is recreated by Start)
	close(pp.stopCh)

	pp.running = false
}

// Resume after pause
func (pp *PprofProfiler) Resume(ctx context.Context) error {
	return pp.Start(ctx)
}

// IsRunning returns the current state of the profiler
func (pp *PprofProfiler) IsRunning() bool {
	pp.mu.RLock()
	defer pp.mu.RUnlock()
	return pp.running
}

// profileLoop runs profiling operations in a loop
func (pp *PprofProfiler) profileLoop(stopCh <-chan struct{}) {
	ticker := time.NewTicker(10 * time.Second) // Profile every 10 seconds
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			// Perform periodic profiling tasks if needed
			// For pprof, most profiling is done through runtime
		case <-stopCh:
			// Stop the profiling loop
			return
		}
	}
}
