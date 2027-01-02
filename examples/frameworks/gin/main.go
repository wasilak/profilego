// gin: tag every request with its route and method using the ginprofile adapter.
// Run it with: go run ./gin
package main

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/wasilak/profilego"
	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
	ginprofile "github.com/wasilak/profilego/middleware/gin"
)

func startProfiler() func() {
	addr := os.Getenv("PYROSCOPE_ADDR")
	if addr == "" {
		addr = "localhost:4040"
	}

	// Profiling needs a Pyroscope server. Without one the service still runs: uploads fail and are logged.
	if _, err := profilego.InitWithConfig(context.Background(), config.Config{
		ApplicationName: "gin-example",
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

	r := gin.New()
	r.Use(gin.Recovery(), ginprofile.Middleware())
	r.GET("/users/:id", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"id": c.Param("id")}) })

	log.Fatal(r.Run(":8080"))
}
