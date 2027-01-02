# Changelog

## Unreleased

- **Behaviour change:** an unset `InitialState` now means `enabled`, and the manager logs a warning. Before, the zero value left the profiler stopped without a sign, so a service that only forgot the field never sent a profile. Callers that relied on the zero value to keep profiling off must set `InitialState: core.ProfilingDisabled`.
- Add modules `github.com/wasilak/profilego/middleware/{gin,echo,fiber}`: ready request tagging for gin, Echo v5 and Fiber v3, released with tags `middleware/<name>/vX.Y.Z`. The core module gets no framework dependency.
- The release workflow no longer marks nested module tags as the latest release.
- The gin, echo and fiber examples use the adapters; the fiber example moves to Fiber v3. The echo example now keeps the route tag on nested `TagWrapper` work.
- Fix the framework examples: they did not set `InitialState`, whose zero value does not start the profiler, so they never sent profiles.

## v1.8.0

- Add `HTTPMiddleware`: tags request samples with `route` and `http_method` (net/http).
- Add runnable examples for gin, echo, chi, gorilla/mux and fiber in `examples/frameworks`. They are a separate Go module, so profilego no longer requires echo.
- Add `docs/FRAMEWORKS.md`.
- Deprecate `AddTag`: with Pyroscope it applied the tag around an empty function, so nothing that ran later was tagged. Use `TagWrapper` or `HTTPMiddleware`.

Earlier versions: see the [GitHub releases](https://github.com/wasilak/profilego/releases).
