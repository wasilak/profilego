package manager

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/wasilak/profilego/core"
)

// lockedBuffer is a bytes.Buffer safe to read while other goroutines log.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// captureWarnings swaps the default slog logger; the tests below must not use t.Parallel.
func captureWarnings(t *testing.T) *lockedBuffer {
	t.Helper()
	buf := &lockedBuffer{}
	orig := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(orig) })

	return buf
}

// An unset InitialState used to leave the profiler stopped without a word. It now means enabled.
func TestUnsetInitialStateMeansEnabled(t *testing.T) {
	logs := captureWarnings(t)

	cfg := testConfig()
	cfg.InitialState = ""
	m := NewProfilerManager(cfg)

	if m.config.InitialState != core.ProfilingEnabled {
		t.Fatalf("InitialState = %q, want %q", m.config.InitialState, core.ProfilingEnabled)
	}

	m.running = true
	p := &fakeProfiler{name: "defaulted"}
	if err := m.AddProfiler(p); err != nil {
		t.Fatal(err)
	}
	if !p.IsRunning() {
		t.Error("a profiler must start when InitialState is unset")
	}

	if out := logs.String(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, "InitialState") {
		t.Errorf("no warning about the defaulted InitialState:\n%s", out)
	}
}

func TestExplicitInitialStateDoesNotWarn(t *testing.T) {
	for _, state := range []core.ProfilingState{core.ProfilingEnabled, core.ProfilingDisabled} {
		t.Run(string(state), func(t *testing.T) {
			logs := captureWarnings(t)

			cfg := testConfig()
			cfg.InitialState = state
			m := NewProfilerManager(cfg)

			if m.config.InitialState != state {
				t.Errorf("InitialState = %q, want %q unchanged", m.config.InitialState, state)
			}
			if out := logs.String(); strings.Contains(out, "InitialState") {
				t.Errorf("an explicit InitialState must not warn:\n%s", out)
			}
		})
	}
}
