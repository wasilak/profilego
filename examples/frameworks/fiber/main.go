// fiber v3: tag every request with its route and method using the fiberprofile adapter.
// Run it with: go run ./fiber
package main

import (
	"context"
	"log"
	"os"

	"github.com/gofiber/fiber/v3"
	"github.com/wasilak/profilego"
	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
	fiberprofile "github.com/wasilak/profilego/middleware/fiber"
)

func startProfiler() func() {
	addr := os.Getenv("PYROSCOPE_ADDR")
	if addr == "" {
		addr = "localhost:4040"
	}

	// Profiling needs a Pyroscope server. Without one the service still runs: uploads fail and are logged.
	if _, err := profilego.InitWithConfig(context.Background(), config.Config{
		ApplicationName: "fiber-example",
		ServerAddress:   addr,
		Backend:         core.PyroscopeBackend,
		// Set explicitly; an unset InitialState means enabled and logs a warning.
		InitialState: core.ProfilingEnabled,
	}); err != nil {
		log.Fatalf("profiler: %v", err)
	}

	return func() { _ = profilego.Stop() }
}

func main() {
	stop := startProfiler()
	defer stop()

	app := fiber.New()
	// Fiber matches routes in order, so the tag goes in front of the handler of each route.
	app.Get("/users/:id", fiberprofile.Tag(), func(c fiber.Ctx) error {
		return c.SendString("user " + c.Params("id"))
	})

	log.Fatal(app.Listen(":8080"))
}
