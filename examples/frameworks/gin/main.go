// gin: tag every request with its route. Run it with: go run ./gin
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
	}); err != nil {
		log.Fatalf("profiler: %v", err)
	}

	return func() { _ = profilego.Stop() }
}

// gin matches the route before the middleware added with Use runs, so c.FullPath() is the
// template ("/users/:id") and "" for an unmatched request.
func tagRoute(c *gin.Context) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.Request = r // carries the labels
		c.Next()
	})

	profilego.HTTPMiddleware(func(*http.Request) string { return c.FullPath() })(handler).ServeHTTP(c.Writer, c.Request)
}

func main() {
	stop := startProfiler()
	defer stop()

	r := gin.New()
	r.Use(gin.Recovery(), tagRoute)
	r.GET("/users/:id", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"id": c.Param("id")}) })

	log.Fatal(r.Run(":8080"))
}
