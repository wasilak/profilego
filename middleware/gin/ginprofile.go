// Package ginprofile tags the profile samples of every Gin request with the route and the
// HTTP method (Pyroscope labels "route" and "http_method"), so a flame graph can be split by
// endpoint.
//
// It is a thin adapter over profilego.HTTPMiddleware and lives in its own module, so that the
// core profilego module does not depend on Gin.
//
//	r := gin.New()
//	r.Use(ginprofile.Middleware())
package ginprofile

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/wasilak/profilego"
)

// Middleware tags the work of each request with Gin's registered path (for example
// "/users/:id"). A request without a route gets the tag "unmatched", never the raw path.
// With the pprof backend, or when no profiler runs, it only calls the handlers.
//
// The handlers see the labels in c.Request.Context(). Pass that context on to code that
// should stay tagged.
func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// The route function runs before the handlers, and Gin has matched the route by then.
		tagged := profilego.HTTPMiddleware(func(*http.Request) string { return c.FullPath() })(
			http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				c.Request = r // the request with the labelled context
				c.Next()
			}),
		)
		tagged.ServeHTTP(c.Writer, c.Request)
	}
}
