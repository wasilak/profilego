# Web frameworks

Tag the profile samples of each request with its route, and a flame graph can be split by endpoint.

`profilego.HTTPMiddleware(route)` does this for `net/http`. It sets the Pyroscope labels `route` and `http_method` while the handler runs. With the pprof backend, or without a running profiler, it only calls the handler.

The one rule: **`route` runs before the handler.** It must return the route *template* (`/users/{id}`), never the raw path. A tag value per URL creates unlimited series. An empty result becomes `unmatched`.

That decides how to use it per router:

| Framework | Route known before the middleware? | What to do | Example |
| --- | --- | --- | --- |
| gin | yes (`c.FullPath()`) | middleware with `Use` | [`gin`](../examples/frameworks/gin) |
| echo | yes (`c.Path()`) | middleware with `Use` | [`echo`](../examples/frameworks/echo) |
| chi | no, not for top-level `Use` | `r.With(tag("/users/{id}"))` per route | [`chi`](../examples/frameworks/chi) |
| gorilla/mux | per route | wrap the handler with a fixed pattern | [`gorilla`](../examples/frameworks/gorilla) |
| fiber v2 | no `net/http` request | `TagWrapper` in a handler in front of the route | [`fiber`](../examples/frameworks/fiber) |
| net/http | `ServeMux` fills `r.Pattern` only after routing | wrap the handlers of single routes | |

Run an example (a Pyroscope server on `localhost:4040`, or set `PYROSCOPE_ADDR`):

```sh
cd examples/frameworks
go run ./gin
```

The examples are a separate Go module, so a framework never becomes a dependency of profilego.

## Plain net/http

```go
func tag(pattern string, h http.Handler) http.Handler {
	return profilego.HTTPMiddleware(func(*http.Request) string { return pattern })(h)
}

mux.Handle("GET /users/{id}", tag("/users/{id}", usersHandler))
```

## Tags inside a handler

`TagWrapper` adds a tag for the duration of a function. Use it for a part of a handler, such as one expensive step:

```go
err := profilego.TagWrapper(r.Context(), "step", "render", func(ctx context.Context) error {
	return render(ctx, w)
})
```

Do not use `AddTag`. With Pyroscope it tags nothing that runs later, because Pyroscope labels exist only while a function runs. It is deprecated.

## Goroutines

A goroutine started by a handler carries the labels only when it is started from the labelled context (for example with `pprof.Do(ctx, ...)`). A bare `go func() {...}()` inside the handler inherits the labels of the goroutine that started it, and loses them if it outlives the request in a pool.
