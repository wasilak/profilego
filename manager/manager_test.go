package manager

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
)

// fakeProfiler is a test implementation of core.Profiler.
type fakeProfiler struct {
	mu       sync.Mutex
	name     string
	started  bool
	paused   bool
	startErr error
	stopErr  error
	stopCtx  context.Context // the context the last Stop call got
}

func (f *fakeProfiler) Start(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return f.startErr
	}
	f.started = true
	return nil
}

func (f *fakeProfiler) Stop(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopCtx = ctx
	if f.stopErr != nil {
		return f.stopErr
	}
	f.started = false
	return nil
}

func (f *fakeProfiler) Pause(context.Context) error {
	f.mu.Lock()
	f.paused = true
	f.mu.Unlock()
	return nil
}
func (f *fakeProfiler) Resume(context.Context) error {
	f.mu.Lock()
	f.paused = false
	f.mu.Unlock()
	return nil
}
func (f *fakeProfiler) IsRunning() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.started && !f.paused
}
func (f *fakeProfiler) Name() string { return f.name }

var _ core.Profiler = (*fakeProfiler)(nil)

func testConfig() config.Config {
	return config.Config{
		ApplicationName: "test-app",
		ServerAddress:   "localhost:4040",
		Backend:         core.PyroscopeBackend,
		InitialState:    core.ProfilingEnabled,
	}
}

func TestNewProfilerManager(t *testing.T) {
	t.Parallel()

	m := NewProfilerManager(testConfig())
	if m.AppName() != "test-app" || m.ServerAddress() != "localhost:4040" || m.Backend() != core.PyroscopeBackend {
		t.Errorf("getters returned unexpected values: %q %q %q", m.AppName(), m.ServerAddress(), m.Backend())
	}
	if len(m.profilers) != 0 {
		t.Errorf("expected no profilers, got %d", len(m.profilers))
	}
	if m.IsRunning() {
		t.Error("manager must not be running initially")
	}
	if m.ctx.Err() != nil {
		t.Error("manager context must be live initially")
	}
}

func TestAddProfiler(t *testing.T) {
	t.Parallel()

	t.Run("duplicate name rejected", func(t *testing.T) {
		t.Parallel()
		m := NewProfilerManager(testConfig())
		p := &fakeProfiler{name: "test1"}
		if err := m.AddProfiler(p); err != nil {
			t.Fatalf("AddProfiler: %v", err)
		}
		if len(m.profilers) != 1 {
			t.Fatalf("got %d profilers, want 1", len(m.profilers))
		}
		var mErr *ManagerError
		if err := m.AddProfiler(p); !errors.As(err, &mErr) || mErr.Operation != "AddProfiler" {
			t.Fatalf("duplicate add err = %v, want ManagerError(AddProfiler)", err)
		}
		if p.IsRunning() {
			t.Error("profiler must not start while manager is not running")
		}
	})

	t.Run("starts when manager running and enabled", func(t *testing.T) {
		t.Parallel()
		m := NewProfilerManager(testConfig())
		m.running = true
		p := &fakeProfiler{name: "live"}
		if err := m.AddProfiler(p); err != nil {
			t.Fatal(err)
		}
		if !p.IsRunning() {
			t.Error("profiler should be started by AddProfiler")
		}
	})

	t.Run("stays stopped when initial state disabled", func(t *testing.T) {
		t.Parallel()
		cfg := testConfig()
		cfg.InitialState = core.ProfilingDisabled
		m := NewProfilerManager(cfg)
		m.running = true
		p := &fakeProfiler{name: "idle"}
		if err := m.AddProfiler(p); err != nil {
			t.Fatal(err)
		}
		if p.IsRunning() {
			t.Error("profiler must stay stopped when InitialState is disabled")
		}
	})

	t.Run("start error propagated", func(t *testing.T) {
		t.Parallel()
		m := NewProfilerManager(testConfig())
		m.running = true
		want := errors.New("start failed")
		if err := m.AddProfiler(&fakeProfiler{name: "bad", startErr: want}); !errors.Is(err, want) {
			t.Fatalf("err = %v, want %v", err, want)
		}
	})
}

func TestInit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func(*config.Config)
		wantOp  string
		wantMsg string
	}{
		{"missing app name", func(c *config.Config) { c.ApplicationName = "" }, "validateConfig", "application name not provided"},
		{"missing server address", func(c *config.Config) { c.ServerAddress = "" }, "validateConfig", "server address not provided for backend: pyroscope"},
		{"unsupported backend", func(c *config.Config) { c.Backend = "nope" }, "createProfiler", "unsupported backend type: nope"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := testConfig()
			tc.mutate(&cfg)
			m := NewProfilerManager(cfg)
			err := m.Init()
			var mErr *ManagerError
			if !errors.As(err, &mErr) {
				t.Fatalf("err = %v, want *ManagerError", err)
			}
			if mErr.Operation != tc.wantOp || mErr.Message != tc.wantMsg {
				t.Errorf("got %+v, want op=%q msg=%q", mErr, tc.wantOp, tc.wantMsg)
			}
			if m.IsRunning() {
				t.Error("failed Init must leave manager stopped")
			}
		})
	}

	for _, backend := range []core.BackendType{core.PyroscopeBackend, core.PprofBackend} {
		t.Run("disabled "+string(backend), func(t *testing.T) {
			t.Parallel()
			cfg := testConfig()
			cfg.Backend = backend
			cfg.InitialState = core.ProfilingDisabled
			m := NewProfilerManager(cfg)
			if err := m.Init(); err != nil {
				t.Fatalf("Init: %v", err)
			}
			if !m.IsRunning() {
				t.Error("manager is marked running after Init")
			}
			p, ok := m.profilers[string(backend)]
			if !ok {
				t.Fatalf("profiler %q not registered", backend)
			}
			if p.IsRunning() {
				t.Error("profiler must not be started when InitialState is disabled")
			}
		})
	}
}

// Start and Stop must not deadlock (regression: RLock then Lock on one goroutine).
func TestStartStopDeadlock(t *testing.T) {
	m := NewProfilerManager(testConfig())
	p := &fakeProfiler{name: "p"}
	_ = m.AddProfiler(p)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := m.Start(); err != nil || !p.IsRunning() || !m.IsRunning() {
			t.Errorf("Start: err=%v", err)
			return
		}
		if err := m.Stop(); err != nil || p.IsRunning() || m.IsRunning() || m.ctx.Err() == nil {
			t.Errorf("Stop: err=%v", err)
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Start/Stop deadlocked")
	}
}

func TestManagerError(t *testing.T) {
	t.Parallel()

	err := &ManagerError{Operation: "test", Message: "test message"}
	if want := "manager error (test): test message"; err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
}

func TestConcurrentAccess(t *testing.T) {
	t.Parallel()

	m := NewProfilerManager(testConfig())
	if err := m.AddProfiler(&fakeProfiler{name: "concurrent"}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			_ = m.IsRunning()
			_ = m.AppName()
			_ = m.Backend()
			_ = m.AddProfiler(&fakeProfiler{name: string(rune('a' + i))})
		})
	}
	wg.Wait()

	if got := len(m.profilers); got != 11 {
		t.Errorf("got %d profilers, want 11", got)
	}
}

type ctxKey struct{}

// The context given to StopWithContext is the one the profilers shut down with.
func TestStopWithContextPassesContextToProfilers(t *testing.T) {
	pm := NewProfilerManager(config.Config{ApplicationName: "app", Backend: core.PprofBackend})
	fp := &fakeProfiler{name: "fake"}
	if err := pm.AddProfiler(fp); err != nil {
		t.Fatal(err)
	}

	ctx := context.WithValue(t.Context(), ctxKey{}, "shutdown")
	if err := pm.StopWithContext(ctx); err != nil {
		t.Fatal(err)
	}

	if got := fp.stopCtx.Value(ctxKey{}); got != "shutdown" {
		t.Errorf("profiler Stop got a context without the caller's value: %v", got)
	}
	if pm.IsRunning() {
		t.Error("still running after StopWithContext")
	}
}

// Stop without a context keeps working and gives the profilers a usable context.
func TestStopWithoutContext(t *testing.T) {
	pm := NewProfilerManager(config.Config{ApplicationName: "app", Backend: core.PprofBackend})
	fp := &fakeProfiler{name: "fake"}
	if err := pm.AddProfiler(fp); err != nil {
		t.Fatal(err)
	}

	if err := pm.Stop(); err != nil {
		t.Fatal(err)
	}
	if fp.stopCtx == nil {
		t.Error("profiler Stop got a nil context")
	}
}
