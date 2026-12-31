package profilego

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/go-playground/validator/v10"

	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
	"github.com/wasilak/profilego/manager"
	profiler_pkg "github.com/wasilak/profilego/profiler"
)

// Deprecated: Use config.Config instead. This legacy configuration struct is maintained for backward compatibility
// but new code should use the more flexible config.Config struct with the new configuration format.
type Config struct {
	ApplicationName string            `json:"application_name" validate:"required"`  // ApplicationName specifies the name of the application.
	ServerAddress   string            `json:"server_address"`                        // ServerAddress specifies the address of the profiling server.
	Type            string            `json:"type" validate:"oneof=pyroscope pprof"` // Type specifies the type of profiler.
	Tags            map[string]string `json:"tags"`                                  // Tags specifies the tags to be added to the profiler.
}

// Deprecated: Use InitWithConfig instead. This legacy function is maintained for backward compatibility
// but new code should use the more flexible InitWithConfig function with the new configuration format.
func Init(config Config, additionalAttrs ...any) error {
	// Create a new validator instance
	validate := validator.New()

	// Validate the config
	if err := validate.Struct(config); err != nil {
		return err
	}

	// Convert legacy config to new format
	newConfig := config.toNewConfig()

	// Add additional attributes
	newConfig.AdditionalAttrs = additionalAttrs

	_, err := InitWithConfig(context.Background(), newConfig)
	return err
}

// toNewConfig converts the legacy config to the new format
func (c Config) toNewConfig() config.Config {
	// Determine backend type based on the legacy type field
	backendType := core.PyroscopeBackend
	if c.Type == "pprof" {
		backendType = core.PprofBackend
	}

	return config.Config{
		ApplicationName: c.ApplicationName,
		ServerAddress:   c.ServerAddress,
		Backend:         backendType,
		Tags:            c.Tags,
		ProfileTypes: []core.ProfileType{
			core.ProfileCPU,
			core.ProfileAllocObjects,
			core.ProfileAllocSpace,
			core.ProfileInuseObjects,
			core.ProfileInuseSpace,
			core.ProfileGoroutines,
			core.ProfileMutexCount,
			core.ProfileMutexDuration,
			core.ProfileBlockCount,
			core.ProfileBlockDuration,
		},
		InitialState: core.ProfilingEnabled,
	}
}

// profilerManager is the global profiler manager instance
var profilerManager *manager.ProfilerManager

// globalTagger is the global tagger instance for adding tags to profiles
var globalTagger core.Tagger

// globalContext is the context used throughout the profiler lifecycle
var globalContext context.Context

// stateMu guards profilerManager, globalTagger and globalContext. Take it only to read or swap
// them, never while calling into the manager or the tagger.
var stateMu sync.RWMutex

// initMu serialises InitWithConfig calls.
var initMu sync.Mutex

func currentManager() *manager.ProfilerManager {
	stateMu.RLock()
	defer stateMu.RUnlock()
	return profilerManager
}

func currentTagger() core.Tagger {
	stateMu.RLock()
	defer stateMu.RUnlock()
	return globalTagger
}

// InitWithConfig initializes profiling with the new configuration format.
// If ctx is nil, context.Background() is used.
// Returns the context used by the profiler for use throughout the application.
// A call that fails before the new profiler is built (invalid configuration) leaves the
// previous profiler, tagger and context in place and running. A call that fails while
// starting the new profiler has already stopped the previous one, which stays installed.
func InitWithConfig(ctx context.Context, cfg config.Config) (context.Context, error) {
	// Use the configuration as provided by the user
	// If they want defaults, they should provide them explicitly

	if ctx == nil {
		ctx = context.Background()
	}

	initMu.Lock()
	defer initMu.Unlock()

	var tagger core.Tagger
	switch cfg.Backend {
	case core.PyroscopeBackend:
		tagger = profiler_pkg.NewPyroscopeTagger()
	case core.PprofBackend:
		tagger = profiler_pkg.NewPprofTagger()
	default:
		return nil, errors.New("unsupported backend type: " + string(cfg.Backend))
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	// A previous Init left running profilers behind. Stop them first: some, like the CPU profile,
	// can only run once per process, so the new profiler could not start.
	if previous := currentManager(); previous != nil {
		if err := previous.Stop(); err != nil {
			slog.WarnContext(ctx, "failed to stop the previous profiler", slog.Any("error", err))
		}
	}

	// Init creates the profiler for cfg.Backend itself.
	newManager := manager.NewProfilerManager(cfg)
	if err := newManager.Init(); err != nil {
		return nil, err
	}

	stateMu.Lock()
	profilerManager = newManager
	globalTagger = tagger
	globalContext = ctx
	stateMu.Unlock()

	// Wrap and register OTel TracerProvider if provided and using Pyroscope backend
	if cfg.OTelTracerProvider != nil && cfg.Backend == core.PyroscopeBackend {
		if err := handleOTelTracerProvider(ctx, cfg.OTelTracerProvider); err != nil {
			return nil, err
		}
	}

	return ctx, nil
}

// Stop stops profiling gracefully
// If ctx is provided, it's used for the shutdown operations. It does not replace the context
// returned by Context().
func Stop(ctx ...context.Context) error {
	if m := currentManager(); m != nil {
		if len(ctx) > 0 && ctx[0] != nil {
			return m.StopWithContext(ctx[0])
		}
		return m.Stop()
	}
	return nil
}

// Context returns the context the profiler was initialised with.
// Stop does not cancel or replace it.
func Context() context.Context {
	stateMu.RLock()
	defer stateMu.RUnlock()
	if globalContext != nil {
		return globalContext
	}
	return context.Background()
}

// IsRunning returns whether profiling is currently active
func IsRunning() bool {
	if m := currentManager(); m != nil {
		return m.IsRunning()
	}
	return false
}

// Start profiling if not already running
func Start() error {
	if m := currentManager(); m != nil {
		return m.Start()
	}
	return errors.New("profiler not initialized")
}

// AddTag does not tag later work. Pyroscope labels exist only while a function runs
// (pprof.Do), and AddTag applies them around an empty function, so nothing that runs after
// it is tagged. With the pprof backend it does nothing as well. It only reports whether a
// profiler is running.
//
// Deprecated: use TagWrapper, or HTTPMiddleware for HTTP handlers.
func AddTag(key, value string) error {
	tagger := currentTagger()
	if tagger == nil {
		return errors.New("profiler not initialized")
	}
	return tagger.AddTag(key, value)
}

// TagWrapper executes a function with additional profiling tags
// The tags are only applied during the execution of the function
// The provided context is passed to the function
// For pprof backend, this simply executes the function without adding tags
// If ctx is nil, the global profiler context is used
func TagWrapper(ctx context.Context, key, value string, fn func(context.Context) error) error {
	tagger := currentTagger()
	if tagger == nil {
		return errors.New("profiler not initialized")
	}
	if ctx == nil {
		ctx = Context()
	}
	return tagger.TagWrapper(ctx, key, value, fn)
}
