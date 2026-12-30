package profilego

import (
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
)

// All tests here mutate package globals and the global OTel provider: no t.Parallel.

func initBackend(t *testing.T, backend core.BackendType, mutate ...func(*config.Config)) {
	t.Helper()
	cfg := config.Config{ApplicationName: "otel-app", Backend: backend}
	if backend == core.PyroscopeBackend {
		cfg.ServerAddress = "localhost:4040"
	}
	for _, m := range mutate {
		m(&cfg)
	}
	if _, err := InitWithConfig(t.Context(), cfg); err != nil {
		t.Fatalf("InitWithConfig: %v", err)
	}
}

func TestWrapTracerProvider(t *testing.T) {
	tests := []struct {
		name        string
		backend     core.BackendType
		wantWrapped bool
	}{
		{"pyroscope wraps", core.PyroscopeBackend, true},
		{"pprof passes through", core.PprofBackend, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resetGlobals(t)
			initBackend(t, tc.backend)

			tp := sdktrace.NewTracerProvider()
			t.Cleanup(func() { _ = tp.Shutdown(t.Context()) })

			got, err := WrapTracerProvider(t.Context(), tp)
			if err != nil {
				t.Fatalf("WrapTracerProvider: %v", err)
			}
			if wrapped := got != tp; wrapped != tc.wantWrapped {
				t.Fatalf("wrapped = %v, want %v", wrapped, tc.wantWrapped)
			}

			// A wrapped provider must still produce working spans.
			_, span := got.Tracer("test").Start(t.Context(), "op")
			if !span.SpanContext().IsValid() {
				t.Error("span from wrapped provider has invalid span context")
			}
			span.End()
		})
	}
}

func TestWrapTracerProviderNotInitialized(t *testing.T) {
	resetGlobals(t)

	got, err := WrapTracerProvider(t.Context(), noop.NewTracerProvider())
	if err == nil {
		t.Fatal("expected error when profiler is not initialized")
	}
	if got != nil {
		t.Errorf("provider = %v, want nil", got)
	}
	if err := SetTracerProvider(t.Context(), noop.NewTracerProvider()); err == nil {
		t.Error("SetTracerProvider must fail when profiler is not initialized")
	}
}

func TestSetTracerProvider(t *testing.T) {
	t.Run("pprof registers the provider unchanged", func(t *testing.T) {
		resetGlobals(t)
		initBackend(t, core.PprofBackend)

		tp := noop.NewTracerProvider()
		if err := SetTracerProvider(t.Context(), tp); err != nil {
			t.Fatal(err)
		}
		if otel.GetTracerProvider() != tp {
			t.Error("global provider should be the exact provider passed in")
		}
	})

	t.Run("pyroscope registers a wrapper", func(t *testing.T) {
		resetGlobals(t)
		initBackend(t, core.PyroscopeBackend)

		tp := noop.NewTracerProvider()
		if err := SetTracerProvider(t.Context(), tp); err != nil {
			t.Fatal(err)
		}
		if otel.GetTracerProvider() == tp {
			t.Error("global provider should be wrapped for the pyroscope backend")
		}
	})
}

func TestOTelTracerProviderInConfig(t *testing.T) {
	t.Run("pyroscope wraps and registers", func(t *testing.T) {
		resetGlobals(t)
		tp := noop.NewTracerProvider()
		initBackend(t, core.PyroscopeBackend, func(c *config.Config) { c.OTelTracerProvider = tp })

		if got := otel.GetTracerProvider(); got == tp || got == nil {
			t.Errorf("global provider = %v, want a wrapper around the configured one", got)
		}
	})

	t.Run("pprof ignores the provider", func(t *testing.T) {
		resetGlobals(t)
		before := otel.GetTracerProvider()
		initBackend(t, core.PprofBackend, func(c *config.Config) { c.OTelTracerProvider = noop.NewTracerProvider() })

		if otel.GetTracerProvider() != before {
			t.Error("pprof backend must not touch the global tracer provider")
		}
	})

	t.Run("invalid type is an init error", func(t *testing.T) {
		resetGlobals(t)
		_, err := InitWithConfig(t.Context(), config.Config{
			ApplicationName:    "otel-app",
			Backend:            core.PyroscopeBackend,
			ServerAddress:      "localhost:4040",
			OTelTracerProvider: "not-a-tracer-provider",
		})
		if err == nil {
			t.Fatal("expected error for non-TracerProvider OTelTracerProvider")
		}
	})
}

func TestHandleOTelTracerProviderInvalidType(t *testing.T) {
	resetGlobals(t)
	initBackend(t, core.PyroscopeBackend)

	if err := handleOTelTracerProvider(t.Context(), "not-a-tracer-provider"); err == nil {
		t.Fatal("expected error for invalid type")
	}
}
