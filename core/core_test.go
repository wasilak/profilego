package core

import (
	"context"
	"testing"
)

// mockProfiler is a minimal Profiler used to exercise the interface contract.
type mockProfiler struct {
	started bool
	paused  bool
	name    string
}

func (m *mockProfiler) Start(context.Context) error  { m.started = true; return nil }
func (m *mockProfiler) Stop(context.Context) error   { m.started = false; return nil }
func (m *mockProfiler) Pause(context.Context) error  { m.paused = true; return nil }
func (m *mockProfiler) Resume(context.Context) error { m.paused = false; return nil }
func (m *mockProfiler) IsRunning() bool              { return m.started && !m.paused }
func (m *mockProfiler) Name() string                 { return m.name }

var _ Profiler = (*mockProfiler)(nil)

func TestProfilerInterface(t *testing.T) {
	t.Parallel()

	p := &mockProfiler{name: "test"}
	ctx := t.Context()

	steps := []struct {
		name    string
		do      func(context.Context) error
		running bool
	}{
		{"start", p.Start, true},
		{"pause", p.Pause, false},
		{"resume", p.Resume, true},
		{"stop", p.Stop, false},
	}
	for _, s := range steps {
		if err := s.do(ctx); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		if got := p.IsRunning(); got != s.running {
			t.Fatalf("after %s IsRunning() = %v, want %v", s.name, got, s.running)
		}
	}
	if p.Name() != "test" {
		t.Errorf("Name() = %q", p.Name())
	}
}

func TestTypeConstants(t *testing.T) {
	t.Parallel()

	if string(PyroscopeBackend) != "pyroscope" || string(PprofBackend) != "pprof" {
		t.Error("backend identifiers changed; they are part of the public config format")
	}
	if LegacyTypePyroscope != LegacyType(PyroscopeBackend) || LegacyTypePprof != LegacyType(PprofBackend) {
		t.Error("legacy types must map to the same strings as backend types")
	}
	if ProfilingEnabled == ProfilingDisabled {
		t.Error("states must differ")
	}
}
