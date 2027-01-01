// Package echoprofile tags the profile samples of every Echo v5 request with the route and the
// HTTP method (Pyroscope labels "route" and "http_method"), so a flame graph can be split by
// endpoint.
//
// It is a thin adapter over profilego.HTTPMiddleware and lives in its own module, so that the
// core profilego module does not depend on Echo.
//
//	e := echo.New()
//	e.Use(echoprofile.Middleware())
package echoprofile

import (
	"net/http"

	"github.com/labstack/echo/v5"
	"github.com/wasilak/profilego"
)

// Middleware tags the work of each request with Echo's registered path (for example
// "/users/:id"). A request without a route gets the tag "unmatched", never the raw path.
// With the pprof backend, or when no profiler runs, it only calls the handler.
//
// The handler sees the labels in c.Request().Context(). Pass that context on to code that
// should stay tagged.
func Middleware() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			var err error

			// The route function runs before the handler, and Echo has matched the route by then.
			tagged := profilego.HTTPMiddleware(func(*http.Request) string { return c.Path() })(
				http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					c.SetRequest(r) // the request with the labelled context
					err = next(c)
				}),
			)
			tagged.ServeHTTP(c.Response(), c.Request())

			return err
		}
	}
}
