package profilego

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace/noop"

	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
)

func TestLegacyInitValidation(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{"missing application name", Config{Type: "pprof"}},
		{"unknown type", Config{ApplicationName: "app", Type: "datadog"}},
		{"empty type", Config{ApplicationName: "app"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resetGlobals(t)
			if err := Init(tc.cfg); err == nil {
				t.Fatal("expected validation error")
			}
			if profilerManager != nil {
				t.Error("validation failure must not initialise the profiler")
			}
		})
	}
}

func TestToNewConfig(t *testing.T) {
	t.Parallel()

	tests := []struct {
		legacyType  string
		wantBackend core.BackendType
	}{
		{"pyroscope", core.PyroscopeBackend},
		{"pprof", core.PprofBackend},
	}
	for _, tc := range tests {
		t.Run(tc.legacyType, func(t *testing.T) {
			t.Parallel()
			in := Config{ApplicationName: "app", ServerAddress: "host:4040", Type: tc.legacyType, Tags: map[string]string{"a": "b"}}
			got := in.toNewConfig()

			if got.Backend != tc.wantBackend || got.ApplicationName != "app" || got.ServerAddress != "host:4040" {
				t.Errorf("unexpected conversion: %+v", got)
			}
			if got.Tags["a"] != "b" {
				t.Errorf("tags not copied: %v", got.Tags)
			}
			if got.InitialState != core.ProfilingEnabled {
				t.Errorf("InitialState = %q, want enabled", got.InitialState)
			}
			if !slices.Equal(got.ProfileTypes, config.DefaultConfig.ProfileTypes) {
				t.Errorf("ProfileTypes = %v, want the full default set", got.ProfileTypes)
			}
		})
	}
}

func TestInitWithConfigErrors(t *testing.T) {
	tests := []struct {
		name string
		cfg  config.Config
	}{
		{"unsupported backend", config.Config{ApplicationName: "app", Backend: "nope"}},
		{"empty backend", config.Config{ApplicationName: "app"}},
		{"pyroscope without address", config.Config{ApplicationName: "app", Backend: core.PyroscopeBackend}},
		{"missing application name", config.Config{Backend: core.PprofBackend}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resetGlobals(t)
			ctx, err := InitWithConfig(t.Context(), tc.cfg)
			if err == nil {
				t.Fatal("expected error")
			}
			if ctx != nil {
				t.Errorf("ctx = %v, want nil on error", ctx)
			}
		})
	}
}

func TestInitWithConfigContext(t *testing.T) {
	t.Run("passes the caller context through", func(t *testing.T) {
		resetGlobals(t)
		type ctxKey struct{}
		in := context.WithValue(t.Context(), ctxKey{}, 1)
		got, err := InitWithConfig(in, config.Config{ApplicationName: "app", Backend: core.PprofBackend, InitialState: core.ProfilingDisabled})
		if err != nil {
			t.Fatal(err)
		}
		if got != in || Context() != in {
			t.Error("returned and global context must be the caller's context")
		}
	})

	t.Run("nil context falls back to Background", func(t *testing.T) {
		resetGlobals(t)
		//nolint:staticcheck // nil context is documented behaviour
		got, err := InitWithConfig(nil, config.Config{ApplicationName: "app", Backend: core.PprofBackend, InitialState: core.ProfilingDisabled})
		if err != nil {
			t.Fatal(err)
		}
		if got == nil || got.Err() != nil {
			t.Errorf("ctx = %v, want live background context", got)
		}
	})
}

func TestStateWithoutInit(t *testing.T) {
	resetGlobals(t)

	if IsRunning() {
		t.Error("IsRunning must be false before init")
	}
	if err := Start(); err == nil {
		t.Error("Start must fail before init")
	}
	if err := Stop(); err != nil {
		t.Errorf("Stop before init must be a no-op, got %v", err)
	}
	if Context() == nil {
		t.Error("Context must never be nil")
	}
}

func TestIsRunningAfterInit(t *testing.T) {
	resetGlobals(t)
	// initBackend sets InitialState to disabled, so no real profiling starts.
	initBackend(t, core.PprofBackend)
	if !IsRunning() {
		t.Error("manager reports running after Init")
	}
}

// Regression: manager.Start/Stop used to deadlock (RLock then Lock on one goroutine).
func TestStartStopAfterInit(t *testing.T) {
	resetGlobals(t)
	initBackend(t, core.PprofBackend)
	// Start leaves the process-wide CPU profile running; release it for later tests.
	t.Cleanup(func() { _ = Stop(context.Background()) })
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := Stop(t.Context()); err != nil || IsRunning() {
			t.Errorf("Stop: err=%v running=%v", err, IsRunning())
			return
		}
		if err := Start(); err != nil || !IsRunning() {
			t.Errorf("Start: err=%v running=%v", err, IsRunning())
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Start/Stop deadlocked")
	}
}

// Initialising again must stop the profilers of the previous manager. Before, they kept running,
// and the process wide CPU profile made the second Init fail.
func TestInitWithConfigTwiceStopsPreviousProfiler(t *testing.T) {
	resetGlobals(t)
	t.Chdir(t.TempDir())
	t.Cleanup(func() { _ = Stop(context.Background()) })

	cfg := config.Config{
		ApplicationName: "twice",
		Backend:         core.PprofBackend,
		InitialState:    core.ProfilingEnabled,
		ProfileTypes:    []core.ProfileType{core.ProfileCPU},
		MemoryLimitMB:   1 << 20,
	}

	if _, err := InitWithConfig(t.Context(), cfg); err != nil {
		t.Fatalf("first InitWithConfig: %v", err)
	}
	first := profilerManager

	if _, err := InitWithConfig(t.Context(), cfg); err != nil {
		t.Fatalf("second InitWithConfig: %v", err)
	}
	if first.IsRunning() {
		t.Error("the previous manager is still running after a second InitWithConfig")
	}
}

// Pyroscope uploads what it collected when the profiler stops.
func TestPyroscopeUploadsOnStop(t *testing.T) {
	resetGlobals(t)

	var uploads atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/ingest") {
			uploads.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	// The legacy Init has no memory limit for Pyroscope and starts profiling right away.
	err := Init(Config{
		ApplicationName: "upload-app",
		ServerAddress:   srv.URL,
		Type:            "pyroscope",
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if !IsRunning() {
		t.Fatal("not running after the legacy Init")
	}

	done := make(chan error, 1)
	go func() { done <- Stop(t.Context()) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Stop: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Stop did not return")
	}

	if IsRunning() {
		t.Error("still running after Stop")
	}

	deadline := time.Now().Add(5 * time.Second)
	for uploads.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if uploads.Load() == 0 {
		t.Error("no profile was uploaded to /ingest")
	}
}

type ctxKey struct{}

// A context passed to Stop is for the shutdown only. It must not replace the one from InitWithConfig.
func TestStopDoesNotReplaceContext(t *testing.T) {
	resetGlobals(t)

	initCtx := context.WithValue(t.Context(), ctxKey{}, "init")
	if _, err := InitWithConfig(initCtx, config.Config{ApplicationName: "ctx-app", Backend: core.PprofBackend, InitialState: core.ProfilingDisabled}); err != nil {
		t.Fatal(err)
	}

	stopCtx := context.WithValue(t.Context(), ctxKey{}, "stop")
	if err := Stop(stopCtx); err != nil {
		t.Fatal(err)
	}

	if got := Context().Value(ctxKey{}); got != "init" {
		t.Errorf("Context() carries %v after Stop(ctx), want the context from InitWithConfig", got)
	}
}

// The package globals are read by many public functions; the README promises they are safe
// to call concurrently with InitWithConfig. Run with -race.
func TestConcurrentInitAndReaders(t *testing.T) {
	resetGlobals(t)
	t.Chdir(t.TempDir())
	t.Cleanup(func() { _ = Stop(context.Background()) })

	cfg := config.Config{
		ApplicationName: "concurrent",
		Backend:         core.PprofBackend,
		InitialState:    core.ProfilingDisabled,
	}

	done := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				_ = Context()
				_ = IsRunning()
				_ = AddTag("k", "v")
				_ = Start()
				_, _ = WrapTracerProvider(context.Background(), noop.NewTracerProvider())
			}
		})
	}
	for range 20 {
		if _, err := InitWithConfig(t.Context(), cfg); err != nil {
			t.Fatalf("InitWithConfig: %v", err)
		}
	}
	close(done)
	wg.Wait()
}

// A failed InitWithConfig must not replace the context, tagger or manager of a working setup.
func TestInitWithConfigFailureKeepsState(t *testing.T) {
	resetGlobals(t)
	t.Chdir(t.TempDir())
	t.Cleanup(func() { _ = Stop(context.Background()) })

	type ctxKey struct{}
	first := context.WithValue(t.Context(), ctxKey{}, 1)
	good := config.Config{ApplicationName: "keep", Backend: core.PprofBackend, InitialState: core.ProfilingEnabled, ProfileTypes: []core.ProfileType{core.ProfileGoroutines}}
	if _, err := InitWithConfig(first, good); err != nil {
		t.Fatal(err)
	}
	manager, tagger := profilerManager, globalTagger

	second := context.WithValue(t.Context(), ctxKey{}, 2)
	if _, err := InitWithConfig(second, config.Config{ApplicationName: "bad", Backend: "nope"}); err == nil {
		t.Fatal("expected error")
	}

	if Context() != first {
		t.Error("failed init replaced the global context")
	}
	if profilerManager != manager || globalTagger != tagger {
		t.Error("failed init replaced the manager or tagger")
	}
	if !IsRunning() {
		t.Error("failed init stopped the previous, working profiler")
	}
}
