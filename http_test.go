package profilego

import (
	"net/http"
	"net/http/httptest"
	"runtime/pprof"
	"testing"

	"github.com/wasilak/profilego/core"
)

// Tests mutate package globals: no t.Parallel.

func serve(t *testing.T, route string, handler http.HandlerFunc) {
	t.Helper()

	mw := HTTPMiddleware(func(*http.Request) string { return route })
	mw(handler).ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x", nil))
}

// With Pyroscope the handler runs inside the route and method tags, and sees them in its context.
func TestHTTPMiddlewareTagsTheRequest(t *testing.T) {
	resetGlobals(t)
	initBackend(t, core.PyroscopeBackend)

	ran := 0
	serve(t, "/users/{id}", func(_ http.ResponseWriter, r *http.Request) {
		ran++
		if got, _ := pprof.Label(r.Context(), "route"); got != "/users/{id}" {
			t.Errorf("route label = %q", got)
		}
		if got, _ := pprof.Label(r.Context(), "http_method"); got != "GET" {
			t.Errorf("http_method label = %q", got)
		}
	})

	if ran != 1 {
		t.Errorf("handler ran %d times, want 1", ran)
	}
}

// A request without a route match must not create a tag value per URL.
func TestHTTPMiddlewareUsesUnmatchedForEmptyRoute(t *testing.T) {
	resetGlobals(t)
	initBackend(t, core.PyroscopeBackend)

	serve(t, "", func(_ http.ResponseWriter, r *http.Request) {
		if got, _ := pprof.Label(r.Context(), "route"); got != "unmatched" {
			t.Errorf("route label = %q, want unmatched", got)
		}
	})
}

// The middleware must never block serving: with no profiler, or with pprof, the handler still runs once.
func TestHTTPMiddlewareStillServesWithoutProfiler(t *testing.T) {
	cases := map[string]func(t *testing.T){
		"not initialised": func(t *testing.T) { resetGlobals(t) },
		"pprof": func(t *testing.T) {
			resetGlobals(t)
			initBackend(t, core.PprofBackend)
		},
	}

	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			setup(t)

			ran := 0
			serve(t, "/r", func(http.ResponseWriter, *http.Request) { ran++ })

			if ran != 1 {
				t.Errorf("handler ran %d times, want exactly 1", ran)
			}
		})
	}
}

func TestHTTPMiddlewareKeepsPanics(t *testing.T) {
	resetGlobals(t)
	initBackend(t, core.PyroscopeBackend)

	defer func() {
		if recover() == nil {
			t.Error("a panic in the handler must reach the caller's recovery middleware")
		}
	}()

	serve(t, "/p", func(http.ResponseWriter, *http.Request) { panic("boom") })
}
