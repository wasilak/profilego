// chi: tag requests per route. Run it with: go run ./chi
package main

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/go-chi/chi/v5"
	"github.com/wasilak/profilego"
	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
)

func startProfiler() func() {
	addr := os.Getenv("PYROSCOPE_ADDR")
	if addr == "" {
		addr = "localhost:4040"
	}

	// Profiling needs a Pyroscope server. Without one the service still runs: uploads fail and are logged.
	if _, err := profilego.InitWithConfig(context.Background(), config.Config{
		ApplicationName: "chi-example",
		ServerAddress:   addr,
		Backend:         core.PyroscopeBackend,
		// Set explicitly; an unset InitialState means enabled and logs a warning.
		InitialState: core.ProfilingEnabled,
	}); err != nil {
		log.Fatalf("profiler: %v", err)
	}

	return func() { _ = profilego.Stop() }
}

// tagRoute fixes the tag to the pattern the handler is registered under. chi matches routes
// after the top-level middleware ran, so reading the pattern there would give "". With r.With
// the middleware runs after the match, which is why a fixed pattern is the simplest correct choice.
func tagRoute(pattern string) func(http.Handler) http.Handler {
	return profilego.HTTPMiddleware(func(*http.Request) string { return pattern })
}

func main() {
	stop := startProfiler()
	defer stop()

	r := chi.NewRouter()
	r.With(tagRoute("/users/{id}")).Get("/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("user " + chi.URLParam(r, "id")))
	})

	log.Fatal(http.ListenAndServe(":8080", r))
}
