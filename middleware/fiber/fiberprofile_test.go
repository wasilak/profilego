package fiberprofile_test

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime/pprof"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/wasilak/profilego"
	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
	fiberprofile "github.com/wasilak/profilego/middleware/fiber"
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

func (p *probe) handler(c fiber.Ctx) error {
	p.ran++
	p.route, _ = pprof.Label(c.Context(), "route")
	p.method, _ = pprof.Label(c.Context(), "http_method")
	p.goroutine = goroutineLabels()
	return c.SendString("ok")
}

func newApp(p *probe) *fiber.App {
	app := fiber.New()
	app.Get("/users/:id", fiberprofile.Tag(), p.handler)
	app.Get("/teapot", fiberprofile.Tag(), func(c fiber.Ctx) error { return fiber.NewError(http.StatusTeapot, "tea") })
	app.Get("/boom", fiberprofile.Tag(), func(c fiber.Ctx) error { return errors.New("plain") })
	return app
}

func do(t *testing.T, app *fiber.App, target string) int {
	t.Helper()
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, target, nil))
	if err != nil {
		t.Fatalf("GET %s: %v", target, err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func startPyroscope(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	cfg := config.Config{ApplicationName: "fiberprofile-test", Backend: core.PyroscopeBackend, ServerAddress: "localhost:4040"}
	if _, err := profilego.InitWithConfig(t.Context(), cfg); err != nil {
		t.Fatalf("InitWithConfig: %v", err)
	}
	t.Cleanup(func() { _ = profilego.Stop() })
}

func TestServesWithoutProfiler(t *testing.T) {
	p := &probe{}
	if status := do(t, newApp(p), "/users/1"); status != http.StatusOK || p.ran != 1 {
		t.Fatalf("status %d, handler ran %d times; want 200 and exactly once", status, p.ran)
	}
}

func TestTagsRouteTemplateAndMethod(t *testing.T) {
	startPyroscope(t)
	p := &probe{}

	do(t, newApp(p), "/users/42")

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

// Registered globally, Tag cannot know the route yet (Fiber matches routes in order), so it must
// fall back to "unmatched" and never tag the raw path or the middleware route.
func TestGlobalUseFallsBackToUnmatched(t *testing.T) {
	startPyroscope(t)
	p := &probe{}
	app := fiber.New()
	app.Use(fiberprofile.Tag())
	app.Get("/users/:id", p.handler)

	do(t, app, "/users/42")

	if p.route != "unmatched" {
		t.Errorf("route label = %q, want unmatched", p.route)
	}
}

func TestErrorsReachFibersErrorHandler(t *testing.T) {
	startPyroscope(t)
	app := newApp(&probe{})

	if status := do(t, app, "/teapot"); status != http.StatusTeapot {
		t.Errorf("status = %d, want 418: the middleware must pass the error on", status)
	}
	if status := do(t, app, "/boom"); status != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", status)
	}
}
