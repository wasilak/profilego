# profilego

![GitHub tag (with filter)](https://img.shields.io/github/v-tag/wasilak/profilego) ![GitHub go.mod Go version (branch & subdirectory of monorepo)](https://img.shields.io/github/go-mod/go-version/wasilak/profilego/main) [![Go Reference](https://pkg.go.dev/badge/github.com/wasilak/profilego.svg)](https://pkg.go.dev/github.com/wasilak/profilego) [![Maintainability](https://api.codeclimate.com/v1/badges/87dcca9e40f33cf221af/maintainability)](https://codeclimate.com/github/wasilak/profilego/maintainability)

Universal, safe, and easy-to-use Go profiling library that supports multiple profiling backends, provides robust concurrency safety, memory efficiency, and a delightful developer experience.

## Features

- **Multiple Backends**: Support for Pyroscope and pprof profiling backends
- **Thread-Safe**: All operations are safe for concurrent use
- **Memory Efficient**: Configurable memory limits to prevent excessive resource consumption
- **Secure**: TLS support for secure communication with profiling servers
- **Easy Integration**: Backward-compatible API with new enhanced functionality
- **Structured Logging**: Uses Go's standard `log/slog` package for consistent logging

## Installation

```bash
go get github.com/wasilak/profilego
```

## Usage

### Basic Usage (Legacy API)

The library maintains backward compatibility with the original API:

```go
package main

import (
	"log"
	"time"
	"github.com/wasilak/profilego"
)

func main() {
	config := profilego.Config{
		ApplicationName: "my-app",
		ServerAddress:   "localhost:4040",
		Type:            "pyroscope", // or "pprof"
		Tags:            map[string]string{"version": "1.0.0"},
	}

	err := profilego.Init(config)
	if err != nil {
		log.Fatalf("Failed to initialize profiling: %v", err)
	}

	// Your application logic here
	time.Sleep(10 * time.Second)

	// Stop profiling before exiting
	err = profilego.Stop()
	if err != nil {
		log.Printf("Failed to stop profiling: %v", err)
	}
}
```

### Advanced Usage (New API)

For more control, use the new configuration API:

```go
package main

import (
	"log"
	"time"
	"github.com/wasilak/profilego"
	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
)

func main() {
	// Initialize with new configuration API
	newConfig := config.Config{
		ApplicationName: "my-app",
		ServerAddress:   "localhost:4040",
		Backend:         core.PyroscopeBackend, // or core.PprofBackend
		Tags:            map[string]string{"env": "production", "version": "2.0"},
		ProfileTypes: []core.ProfileType{
			core.ProfileCPU,
			core.ProfileAllocObjects,
			core.ProfileGoroutines,
		},
		InitialState:    core.ProfilingEnabled,
		MemoryLimitMB:   500, // Do not start profiling above 500 MB of live heap (0 = no limit)
		EnableTLS:       true, // Enable TLS for secure communication
		SkipTLSVerify:   false, // Don't skip TLS verification in production
	}

	err := profilego.InitWithConfig(newConfig)
	if err != nil {
		log.Fatalf("Failed to initialize profiling: %v", err)
	}

	// Check if profiling is running
	if profilego.IsRunning() {
		log.Println("Profiling is active")
	}

	// Your application logic here
	time.Sleep(10 * time.Second)

	// Manually control profiling lifecycle
	err = profilego.Stop()
	if err != nil {
		log.Printf("Failed to stop profiling: %v", err)
	}
}
```

## Configuration Options

The library provides extensive configuration options:

- `ApplicationName`: Name of the application being profiled
- `Backend`: Profiling backend (Pyroscope or pprof)
- `ServerAddress`: Address of the profiling server
- `Tags`: Key-value pairs for tagging profile data
- `ProfileTypes`: Types of profiles to collect (CPU, memory, goroutines, etc.)
- `InitialState`: Whether profiling starts enabled or disabled. Unset means enabled, with a logged warning
- `MemoryLimitMB`: Refuse to start profiling when the process already uses more than this many MB of live heap (`MemStats.HeapAlloc`; memory the program already freed does not count). 0 means no limit. Nothing is defaulted for you: the pprof and Pyroscope backends use the config exactly as given
- `LogLevel`: Logging level
- `Timeout`: Timeout for profiler operations
- `EnableTLS`: Use HTTPS for the Pyroscope server. A `host:port` address gets `https://`; an explicit `http://` address with `EnableTLS` is rejected. Ignored by the pprof backend
- `TLSCAPath`: PEM file with the CA certificate(s) that verify the server. Empty means the system roots; ignored with `SkipTLSVerify`; used only with `EnableTLS`
- `TLSCertPath`, `TLSKeyPath`: Client certificate and key (mutual TLS). Set both or neither; used only with `EnableTLS`
- `SkipTLSVerify`: Skip verification of the server certificate (not recommended for production; used only with `EnableTLS`)

## Supported Profile Types

The library supports various profile types:

- `ProfileCPU`: CPU profiling
- `ProfileAllocObjects`: Allocated objects profiling
- `ProfileAllocSpace`: Allocated space profiling
- `ProfileInuseObjects`: In-use objects profiling
- `ProfileInuseSpace`: In-use space profiling
- `ProfileGoroutines`: Goroutine profiling
- `ProfileMutexCount`: Mutex contention count
- `ProfileMutexDuration`: Mutex contention duration
- `ProfileBlockCount`: Block profiling count
- `ProfileBlockDuration`: Block profiling duration

## Memory Management

The library includes built-in memory management controls:

```go
// Set memory limit to 100MB
newConfig.MemoryLimitMB = 100

// The profiler will check memory usage before starting
// and return an error if the limit would be exceeded
```

## Web frameworks

`profilego.HTTPMiddleware(route)` tags the samples of every request with its route and method, so a flame graph can be split by endpoint. Ready adapters for gin, Echo v5 and Fiber v3 are in `middleware/`. See [docs/FRAMEWORKS.md](docs/FRAMEWORKS.md) and the runnable examples for gin, echo, chi, gorilla/mux and fiber in [`examples/frameworks`](examples/frameworks).

```go
handler := profilego.HTTPMiddleware(func(*http.Request) string { return "/users/{id}" })(usersHandler)
```

Use `TagWrapper` to tag a part of a handler. `AddTag` is deprecated: with Pyroscope it tags nothing that runs after it.

## Security Features

TLS support is available for secure communication:

```go
// Enable TLS for secure communication
newConfig.EnableTLS = true
newConfig.SkipTLSVerify = false // Only set to true for development
newConfig.TLSCAPath = "/path/to/ca.pem" // optional CA for a private server certificate
newConfig.TLSCertPath = "/path/to/client-cert.pem" // optional client certificate (mutual TLS)
newConfig.TLSKeyPath = "/path/to/client-key.pem"
```

## Thread Safety

All public methods are safe for concurrent use:

```go
// Multiple goroutines can safely call profiling methods
go func() {
    profilego.IsRunning() // Safe to call from multiple goroutines
}()

go func() {
    profilego.Start() // Safe to call from multiple goroutines
}()
```

## Contributing

We welcome contributions! Please see our contribution guidelines for more information.

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.