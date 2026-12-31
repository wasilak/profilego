// fiber v2: fasthttp has no net/http request, so tag with TagWrapper. Run it with: go run ./fiber
package main

import (
	"context"
	"log"
	"os"

	"github.com/gofiber/fiber/v2"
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
		ApplicationName: "fiber-example",
		ServerAddress:   addr,
		Backend:         core.PyroscopeBackend,
	}); err != nil {
		log.Fatalf("profiler: %v", err)
	}

	return func() { _ = profilego.Stop() }
}

// tagRoute tags the work of one route. Register it in front of the handler of that route.
// TagWrapper returns an error without running the function when no profiler runs, so this
// example starts the profiler first. Keep that order in your service.
func tagRoute(pattern string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		return profilego.TagWrapper(c.UserContext(), "route", pattern, func(ctx context.Context) error {
			c.SetUserContext(ctx) // carries the labels
			return c.Next()
		})
	}
}

func main() {
	stop := startProfiler()
	defer stop()

	app := fiber.New()
	app.Get("/users/:id", tagRoute("/users/:id"), func(c *fiber.Ctx) error {
		return c.SendString("user " + c.Params("id"))
	})

	log.Fatal(app.Listen(":8080"))
}
