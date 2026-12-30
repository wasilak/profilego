package profilego

import (
	"context"
	"errors"
	"runtime/pprof"
	"testing"

	"github.com/wasilak/profilego/core"
)

// Tests mutate package globals: no t.Parallel.

func TestAddTag(t *testing.T) {
	for _, backend := range []core.BackendType{core.PprofBackend, core.PyroscopeBackend} {
		t.Run(string(backend), func(t *testing.T) {
			resetGlobals(t)
			initBackend(t, backend)

			if err := AddTag("test_key", "test_value"); err != nil {
				t.Fatalf("AddTag returned error: %v", err)
			}
		})
	}
}

func TestTagWrapper(t *testing.T) {
	tests := []struct {
		backend    core.BackendType
		wantLabels bool
	}{
		{core.PprofBackend, false},
		{core.PyroscopeBackend, true},
	}
	for _, tc := range tests {
		t.Run(string(tc.backend), func(t *testing.T) {
			resetGlobals(t)
			initBackend(t, tc.backend)

			type ctxKey struct{}
			ctx := context.WithValue(t.Context(), ctxKey{}, "marker")
			executed := false
			err := TagWrapper(ctx, "test_key", "test_value", func(c context.Context) error {
				executed = true
				if c.Value(ctxKey{}) != "marker" {
					t.Error("fn did not receive a context derived from the caller's")
				}
				_, hasLabel := pprof.Label(c, "test_key")
				if hasLabel != tc.wantLabels {
					t.Errorf("label present = %v, want %v", hasLabel, tc.wantLabels)
				}
				return nil
			})
			if err != nil {
				t.Fatalf("TagWrapper returned error: %v", err)
			}
			if !executed {
				t.Fatal("function was not executed inside TagWrapper")
			}
		})
	}
}

func TestTagWrapperPropagatesError(t *testing.T) {
	resetGlobals(t)
	initBackend(t, core.PyroscopeBackend)

	want := errors.New("boom")
	if err := TagWrapper(t.Context(), "k", "v", func(context.Context) error { return want }); !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func TestTagWrapperNilContextUsesGlobal(t *testing.T) {
	resetGlobals(t)
	initBackend(t, core.PprofBackend)

	var got context.Context
	//nolint:staticcheck // nil context is documented behaviour
	err := TagWrapper(nil, "k", "v", func(c context.Context) error { got = c; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if got != Context() {
		t.Error("nil ctx must fall back to the profiler's global context")
	}
}

func TestTaggingWithoutInit(t *testing.T) {
	resetGlobals(t)

	if err := AddTag("test_key", "test_value"); err == nil {
		t.Error("AddTag should return error when profiler not initialized")
	}
	called := false
	err := TagWrapper(t.Context(), "test_key", "test_value", func(context.Context) error { called = true; return nil })
	if err == nil {
		t.Error("TagWrapper should return error when profiler not initialized")
	}
	if called {
		t.Error("fn must not run when profiler is not initialized")
	}
}
