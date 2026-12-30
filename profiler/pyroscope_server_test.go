package profiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
)

// Runs against a real Pyroscope server. Set PROFILEGO_TEST_PYROSCOPE_ADDR to its address, for
// example http://127.0.0.1:14040 (docker run -p 14040:4040 grafana/pyroscope).
func TestPyroscopeProfilerAgainstRealServer(t *testing.T) {
	addr := os.Getenv("PROFILEGO_TEST_PYROSCOPE_ADDR")
	if addr == "" {
		t.Skip("PROFILEGO_TEST_PYROSCOPE_ADDR is not set")
	}
	app := fmt.Sprintf("profilego-it-%d", time.Now().UnixNano())

	p, err := NewPyroscopeProfiler(config.Config{
		ApplicationName: app,
		ServerAddress:   addr,
		ProfileTypes:    []core.ProfileType{core.ProfileCPU},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Start(t.Context()); err != nil {
		t.Fatal(err)
	}

	// Give the CPU profiler something to record, then upload.
	end := time.Now().Add(2 * time.Second)
	for x := 0; time.Now().Before(end); x++ {
		_ = fmt.Sprint(x * x)
	}
	p.profiler.Flush(true)
	if err := p.Stop(t.Context()); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// Ingestion is asynchronous. A fresh Pyroscope v2 server lists the application only about a
	// minute after the upload ("no v2 data ingested for tenant" until then), so allow for that.
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if names := serviceNames(t, addr); strings.Contains(names, app) {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("the server never listed %q", app)
}

func serviceNames(t *testing.T, addr string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"name": "service_name"})
	resp, err := http.Post(strings.TrimRight(addr, "/")+"/querier.v1.QuerierService/LabelValues", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out bytes.Buffer
	_, _ = out.ReadFrom(resp.Body)
	return out.String()
}
