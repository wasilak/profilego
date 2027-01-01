// Package fiberprofile tags the profile samples of Fiber v3 requests with the route and the
// HTTP method (Pyroscope labels "route" and "http_method"), so a flame graph can be split by
// endpoint.
//
// It is built on profilego.TagWrapper and lives in its own module, so that the core profilego
// module does not depend on Fiber.
//
// Fiber matches routes in order, so a handler registered with app.Use does not know the route
// yet. Add Tag to the routes instead, in front of the handler:
//
//	app.Get("/users/:id", fiberprofile.Tag(), handler)
package fiberprofile

import (
	"context"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/wasilak/profilego"
)

// Tag tags the work of the rest of the handler chain with the route it is registered on (for
// example "/users/:id") and the request method. Registered with app.Use it finds no route and
// tags "unmatched", never the raw path. With the pprof backend, or when no profiler runs, it
// only calls the next handler.
//
// The next handlers see the labels in c.Context(). Pass that context on to code that should
// stay tagged.
func Tag() fiber.Handler {
	return func(c fiber.Ctx) error {
		route := "unmatched"
		if r := c.Route(); r != nil && !r.IsMiddleware() && r.Path != "" {
			route = r.Path
		}

		// Fiber reuses the request buffers; the label value must not point into them.
		method := strings.Clone(c.Method())

		var err error
		served := false
		original := c.Context()

		// TagWrapper returns an error without calling its function when no profiler runs.
		_ = profilego.TagWrapper(original, "route", route, func(ctx context.Context) error {
			return profilego.TagWrapper(ctx, "http_method", method, func(ctx context.Context) error {
				served = true
				c.SetContext(ctx)
				err = c.Next()
				return nil
			})
		})

		if !served {
			return c.Next()
		}

		c.SetContext(original)

		return err
	}
}
