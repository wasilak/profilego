package manager

import (
	"context"
	"log/slog"
	"sync"

	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
	"github.com/wasilak/profilego/profiler"
)

// ProfilerManager handles lifecycle and coordination of multiple profilers
type ProfilerManager struct {
	mu        sync.RWMutex
	config    config.Config
	profilers map[string]core.Profiler
	running   bool
	ctx       context.Context
	cancel    context.CancelFunc
}

// NewProfilerManager creates a new profiler manager
//
// An unset InitialState means enabled, with a warning: the zero value used to leave the profiler
// stopped without any sign, so a service that only forgot the field never sent a profile.
func NewProfilerManager(cfg config.Config) *ProfilerManager {
	if cfg.InitialState == "" {
		cfg.InitialState = core.ProfilingEnabled
		slog.Warn("profilego: InitialState is not set, so profiling starts enabled; set it to enabled or disabled to silence this warning",
			"application", cfg.ApplicationName)
	}

	ctx, cancel := context.WithCancel(context.Background())

	return &ProfilerManager{
		config:    cfg,
		profilers: make(map[string]core.Profiler),
		ctx:       ctx,
		cancel:    cancel,
	}
}

// Init initializes and starts the configured profiler(s)
func (pm *ProfilerManager) Init() error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	if err := pm.validateConfig(); err != nil {
		return err
	}

	// Create the appropriate profiler based on config
	profiler, err := pm.createProfiler()
	if err != nil {
		return err
	}

	name := profiler.Name()
	pm.profilers[name] = profiler

	// Start the profiler if initial state is enabled
	if pm.config.InitialState == core.ProfilingEnabled {
		if err := profiler.Start(pm.ctx); err != nil {
			return err
		}
	}

	pm.running = true
	return nil
}

// AddProfiler adds an additional profiler to the manager
func (pm *ProfilerManager) AddProfiler(profiler core.Profiler) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	name := profiler.Name()
	if _, exists := pm.profilers[name]; exists {
		return &ManagerError{Operation: "AddProfiler", Message: "profiler with name " + name + " already exists"}
	}

	pm.profilers[name] = profiler
	if pm.running && pm.config.InitialState == core.ProfilingEnabled {
		return profiler.Start(pm.ctx)
	}

	return nil
}

// Start starts all managed profilers
func (pm *ProfilerManager) Start() error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	for name, profiler := range pm.profilers {
		if err := profiler.Start(pm.ctx); err != nil {
			return &ManagerError{Operation: "Start", Message: "failed to start profiler " + name + ": " + err.Error()}
		}
	}

	pm.running = true
	return nil
}

// Stop stops all managed profilers
func (pm *ProfilerManager) Stop() error {
	return pm.StopWithContext(pm.ctx)
}

// StopWithContext stops all managed profilers, handing ctx to each of them for the shutdown.
// It cancels the manager's own context afterwards, like Stop.
func (pm *ProfilerManager) StopWithContext(ctx context.Context) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	var lastErr error
	for name, profiler := range pm.profilers {
		if err := profiler.Stop(ctx); err != nil {
			lastErr = &ManagerError{Operation: "Stop", Message: "failed to stop profiler " + name + ": " + err.Error()}
		}
	}

	pm.running = false

	// Cancel the context to signal all operations to stop
	pm.cancel()

	return lastErr
}

// IsRunning returns whether the profiler manager is running
func (pm *ProfilerManager) IsRunning() bool {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	return pm.running
}

// AppName returns the application name from config
func (pm *ProfilerManager) AppName() string {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	return pm.config.ApplicationName
}

// ServerAddress returns the server address from config
func (pm *ProfilerManager) ServerAddress() string {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	return pm.config.ServerAddress
}

// Backend returns the backend type from config
func (pm *ProfilerManager) Backend() core.BackendType {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	return pm.config.Backend
}

// createProfiler creates the appropriate profiler based on configuration
func (pm *ProfilerManager) createProfiler() (core.Profiler, error) {
	switch pm.config.Backend {
	case core.PyroscopeBackend:
		return pm.createPyroscopeProfiler()
	case core.PprofBackend:
		return pm.createPprofProfiler()
	default:
		return nil, &ManagerError{Operation: "createProfiler", Message: "unsupported backend type: " + string(pm.config.Backend)}
	}
}

// validateConfig validates the configuration before initialization
func (pm *ProfilerManager) validateConfig() error {
	if pm.config.ApplicationName == "" {
		return &ManagerError{Operation: "validateConfig", Message: "application name not provided"}
	}

	if pm.config.ServerAddress == "" && pm.config.Backend != core.PprofBackend {
		return &ManagerError{Operation: "validateConfig", Message: "server address not provided for backend: " + string(pm.config.Backend)}
	}

	return nil
}

// createPyroscopeProfiler creates a Pyroscope profiler
func (pm *ProfilerManager) createPyroscopeProfiler() (core.Profiler, error) {
	return profiler.NewPyroscopeProfiler(pm.config)
}

// createPprofProfiler creates a pprof profiler
func (pm *ProfilerManager) createPprofProfiler() (core.Profiler, error) {
	return profiler.NewPprofProfiler(pm.config)
}

// ManagerError represents an error in the profiler manager
type ManagerError struct {
	Operation string
	Message   string
}

func (e *ManagerError) Error() string {
	return "manager error (" + e.Operation + "): " + e.Message
}
