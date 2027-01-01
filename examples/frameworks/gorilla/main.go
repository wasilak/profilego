// gorilla/mux: tag requests per route. Run it with: go run ./gorilla
package main

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/gorilla/mux"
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
		ApplicationName: "gorilla-example",
		ServerAddress:   addr,
		Backend:         core.PyroscopeBackend,
		// Set explicitly; an unset InitialState means enabled and logs a warning.
		InitialState: core.ProfilingEnabled,
	}); err != nil {
		log.Fatalf("profiler: %v", err)
	}

	return func() { _ = profilego.Stop() }
}

// tagRoute fixes the tag to the pattern the handler is registered under. Router-level
// middleware in gorilla runs after the match too, so you could read mux.CurrentRoute(r),
// but a fixed pattern per route needs no lookup.
func tagRoute(pattern string, h http.HandlerFunc) http.Handler {
	return profilego.HTTPMiddleware(func(*http.Request) string { return pattern })(h)
}

func main() {
	stop := startProfiler()
	defer stop()

	r := mux.NewRouter()
	r.Handle("/users/{id}", tagRoute("/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("user " + mux.Vars(r)["id"]))
	}))

	log.Fatal(http.ListenAndServe(":8080", r))
}
