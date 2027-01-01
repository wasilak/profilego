package ginprofile_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"runtime/pprof"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/wasilak/profilego"
	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
	ginprofile "github.com/wasilak/profilego/middleware/gin"
)

// Tests use the process-global profiler: no t.Parallel. The no-profiler test must stay first,
// it relies on nothing having been initialised yet.

type probe struct {
	ran           int
	route, method string
	goroutine     string // the goroutine profile (debug=1) taken inside the handler
}

// goroutineLabels returns the goroutine profile with labels. Pyroscope samples the labels of
// the goroutine, which exist only while the handler runs inside the tagged region; a context
// that merely carries the labels does not prove that.
func goroutineLabels() string {
	var buf bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&buf, 1)
	return buf.String()
}

func (p *probe) handler(c *gin.Context) {
	p.ran++
	p.route, _ = pprof.Label(c.Request.Context(), "route")
	p.method, _ = pprof.Label(c.Request.Context(), "http_method")
	p.goroutine = goroutineLabels()
	c.String(http.StatusOK, "ok")
}

func newApp(p *probe) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(ginprofile.Middleware())
	r.GET("/users/:id", p.handler)
	r.GET("/teapot", func(c *gin.Context) { c.String(http.StatusTeapot, "tea") })
	r.NoRoute(p.handler)
	return r
}

func do(r *gin.Engine, target string) int {
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec.Code
}

func startPyroscope(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	cfg := config.Config{ApplicationName: "ginprofile-test", Backend: core.PyroscopeBackend, ServerAddress: "localhost:4040"}
	if _, err := profilego.InitWithConfig(t.Context(), cfg); err != nil {
		t.Fatalf("InitWithConfig: %v", err)
	}
	t.Cleanup(func() { _ = profilego.Stop() })
}

func TestServesWithoutProfiler(t *testing.T) {
	p := &probe{}
	if status := do(newApp(p), "/users/1"); status != http.StatusOK || p.ran != 1 {
		t.Fatalf("status %d, handler ran %d times; want 200 and exactly once", status, p.ran)
	}
}

func TestTagsRouteTemplateAndMethod(t *testing.T) {
	startPyroscope(t)
	p := &probe{}

	do(newApp(p), "/users/42")

	if p.ran != 1 {
		t.Fatalf("handler ran %d times, want 1", p.ran)
	}
	if p.route != "/users/:id" {
		t.Errorf("route label = %q, want the template /users/:id (not the raw path)", p.route)
	}
	if p.method != "GET" {
		t.Errorf("http_method label = %q, want GET", p.method)
	}
	if !strings.Contains(p.goroutine, `"route":"/users/:id"`) || !strings.Contains(p.goroutine, `"http_method":"GET"`) {
		t.Errorf("the handler goroutine carries no route and method labels (it ran outside the tagged region)")
	}
}

func TestUnmatchedRequestIsTaggedUnmatched(t *testing.T) {
	startPyroscope(t)
	p := &probe{}

	do(newApp(p), "/no/such/path")

	if p.route != "unmatched" {
		t.Errorf("route label = %q, want unmatched (a raw path would make series unbounded)", p.route)
	}
}

func TestStatusReachesTheClient(t *testing.T) {
	startPyroscope(t)

	if status := do(newApp(&probe{}), "/teapot"); status != http.StatusTeapot {
		t.Errorf("status = %d, want 418", status)
	}
}
