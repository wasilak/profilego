# Framework examples

One example per framework. Each starts the profiler and tags requests with their route. They share one Go module, built against the profilego in this repository.

```sh
cd examples/frameworks
go run ./gin      # or: echo, chi, gorilla, fiber
curl localhost:8080/users/7
```

A Pyroscope server is needed to see the profiles: `localhost:4040`, or set `PYROSCOPE_ADDR`. Without one, the service still runs.

How each framework gets the route is explained in [docs/FRAMEWORKS.md](../../docs/FRAMEWORKS.md).
