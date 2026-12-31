package profilego

import (
	"context"
	"net/http"
)

// HTTPMiddleware tags the profile samples of every request with the route and the HTTP method
// (Pyroscope labels "route" and "http_method"), so a flame graph can be split by endpoint.
// With the pprof backend, or when no profiler runs, it only calls the handler: serving never
// depends on profiling.
//
// route returns the route template of the request ("/users/{id}"). It runs BEFORE the handler,
// so use it where the router has matched already (gin, echo), or wrap the handlers of single
// routes. Return "" when there is no match: the tag is then "unmatched", because a tag value
// per URL would blow up the number of series. Do not return the raw path.
//
// The handler gets a context that carries the labels. Pass r.Context() on to code that should
// stay tagged. A goroutine started by the handler is tagged only when it is started with that
// context (pprof.Do) or inherits it.
func HTTPMiddleware(route func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tag := route(r)
			if tag == "" {
				tag = "unmatched"
			}

			served := false
			serve := func(ctx context.Context) error {
				served = true
				next.ServeHTTP(w, r.WithContext(ctx))
				return nil
			}

			// TagWrapper returns an error without calling its function when no profiler runs.
			_ = TagWrapper(r.Context(), "route", tag, func(ctx context.Context) error {
				return TagWrapper(ctx, "http_method", r.Method, serve)
			})

			if !served {
				next.ServeHTTP(w, r)
			}
		})
	}
}
