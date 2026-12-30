package profilego

import (
	"testing"

	"go.opentelemetry.io/otel"
)

// resetGlobals clears the package-level profiler state before the test and
// restores a clean state (and the global OTel provider) afterwards.
// Tests using it touch process-global state and must not call t.Parallel.
func resetGlobals(t *testing.T) {
	t.Helper()
	origTP := otel.GetTracerProvider()
	reset := func() {
		profilerManager = nil
		globalTagger = nil
		globalContext = nil
	}
	reset()
	t.Cleanup(func() {
		reset()
		otel.SetTracerProvider(origTP)
	})
}
