package profiler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
)

// Stop must return when its context ends, even if the Pyroscope server does not answer.
func TestPyroscopeProfilerStopHonoursContext(t *testing.T) {
	release := make(chan struct{})
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		select { // hang until the test ends
		case <-release:
		case <-r.Context().Done():
		}
	}))
	p, _ := NewPyroscopeProfiler(config.Config{
		ApplicationName: "stop-ctx",
		ServerAddress:   srv.URL,
		ProfileTypes:    []core.ProfileType{core.ProfileCPU},
	})
	if err := p.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Let the hanging request go and end the session, so that it does not outlive the test and
	// log into whatever logger a later test installs.
	t.Cleanup(func() {
		close(release)
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = p.Stop(stopCtx)
		srv.Close()
	})
	// Queue an upload so that Stop has to talk to the hanging server.
	go p.profiler.Flush(false)
	time.Sleep(300 * time.Millisecond)

	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- p.Stop(ctx) }()

	select {
	case err := <-done:
		if err == nil && requests.Load() > 0 {
			t.Log("Stop returned without error although the server hung; acceptable only if nothing was pending")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Stop did not return within 3 s although its context ended after 500 ms")
	}
}
