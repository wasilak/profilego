package profiler

import (
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
)

// newIngestServer returns a fake Pyroscope server that accepts every request.
func newIngestServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestNewPyroscopeProfiler(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		ApplicationName: "test-app",
		ServerAddress:   "localhost:4040",
		Backend:         core.PyroscopeBackend,
	}

	p, err := NewPyroscopeProfiler(cfg)
	if err != nil {
		t.Fatalf("NewPyroscopeProfiler returned error: %v", err)
	}
	if p.config.ApplicationName != "test-app" {
		t.Errorf("ApplicationName = %q, want %q", p.config.ApplicationName, "test-app")
	}
	if p.Name() != "pyroscope" {
		t.Errorf("Name() = %q, want %q", p.Name(), "pyroscope")
	}
	if p.IsRunning() {
		t.Error("new profiler must not be running")
	}
}

func TestConvertProfileType(t *testing.T) {
	t.Parallel()

	p, _ := NewPyroscopeProfiler(config.Config{})
	tests := []struct {
		input core.ProfileType
		want  bool
	}{
		{core.ProfileCPU, true},
		{core.ProfileAllocObjects, true},
		{core.ProfileAllocSpace, true},
		{core.ProfileInuseObjects, true},
		{core.ProfileInuseSpace, true},
		{core.ProfileGoroutines, true},
		{core.ProfileMutexCount, true},
		{core.ProfileMutexDuration, true},
		{core.ProfileBlockCount, true},
		{core.ProfileBlockDuration, true},
		{core.ProfileType("invalid"), false},
	}
	for _, tc := range tests {
		t.Run(string(tc.input), func(t *testing.T) {
			t.Parallel()
			got, ok := p.convertProfileType(tc.input)
			if ok != tc.want {
				t.Fatalf("convertProfileType(%q) ok = %v, want %v", tc.input, ok, tc.want)
			}
			if ok && got == "" {
				t.Errorf("convertProfileType(%q) returned empty pyroscope type", tc.input)
			}
		})
	}
}

func TestFormatServerAddressAsURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, in, want string
		wantErr        bool
	}{
		{name: "ip and port", in: "127.0.0.1:4040", want: "http://127.0.0.1:4040"},
		{name: "http url", in: "http://pyroscope:4040", want: "http://pyroscope:4040"},
		{name: "https url", in: "https://pyroscope.example.com", want: "https://pyroscope.example.com"},
		{name: "bare host", in: "pyroscope", want: "http://pyroscope"},
		{name: "hostname and port", in: "localhost:4040", want: "http://localhost:4040"},
		{name: "ipv4 and port", in: "10.0.0.1:4040", want: "http://10.0.0.1:4040"},
		{name: "http url with port", in: "http://x:4040", want: "http://x:4040"},
		{name: "https host only", in: "https://x", want: "https://x"},
		{name: "empty", in: "", want: "", wantErr: true},
		{name: "invalid", in: "bad host\x7f", want: "bad host\x7f", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := formatServerAddressAsURL(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPyroscopeLogger(t *testing.T) {
	var buf syncBuffer
	orig := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(orig) })

	// A pyroscope session that an earlier test left running logs through the default logger
	// while this test reads the buffer. The goroutine stands in for it and keeps that covered.
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				pyroscopeLogger{}.Debugf("background")
			}
		}
	}()
	t.Cleanup(func() { close(stop); <-done })

	l := pyroscopeLogger{}
	if got := l.handleMessage("  hello: world "); got != "profilego - hello: world" {
		t.Errorf("handleMessage = %q", got)
	}
	l.Infof("info-plain")
	l.Debugf("debug-plain")
	l.Errorf("error-plain")
	l.Infof("info-args: %s %d", "x", 7)
	l.Debugf("debug-args: %s", "y")
	l.Errorf("error-args: %v", "z")

	out := buf.String()
	for _, want := range []string{"profilego - info-plain", "profilego - debug-plain", "level=ERROR", "profilego - error-plain", "profilego - info-args: x 7", "profilego - debug-args: y", "profilego - error-args: z"} {
		if !strings.Contains(out, want) {
			t.Errorf("log output missing %q:\n%s", want, out)
		}
	}
}

// Pyroscope starts process-global runtime profiling, so lifecycle tests are not parallel.
func TestPyroscopeProfilerLifecycle(t *testing.T) {
	srv := newIngestServer(t)
	p, err := NewPyroscopeProfiler(config.Config{
		ApplicationName: "lifecycle-app",
		ServerAddress:   srv.URL,
		Tags:            map[string]string{"env": "test"},
		ProfileTypes:    []core.ProfileType{core.ProfileAllocObjects, core.ProfileGoroutines, "bogus"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()

	// Stop/Pause before Start are no-ops.
	if err := p.Stop(ctx); err != nil {
		t.Fatalf("Stop before Start: %v", err)
	}
	if err := p.Pause(ctx); err != nil {
		t.Fatalf("Pause before Start: %v", err)
	}

	if err := p.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !p.IsRunning() {
		t.Fatal("expected running after Start")
	}
	// Second Start is a no-op.
	if err := p.Start(ctx); err != nil {
		t.Fatalf("second Start: %v", err)
	}

	if err := p.Pause(ctx); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if p.IsRunning() {
		t.Fatal("expected stopped after Pause")
	}

	if err := p.Resume(ctx); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if !p.IsRunning() {
		t.Fatal("expected running after Resume")
	}

	if err := p.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if p.IsRunning() {
		t.Fatal("expected stopped after Stop")
	}
}

func TestPyroscopeProfilerStartErrors(t *testing.T) {
	t.Run("memory limit exceeded", func(t *testing.T) {
		p, _ := NewPyroscopeProfiler(config.Config{
			ApplicationName: "mem-app",
			ServerAddress:   "localhost:4040",
			MemoryLimitMB:   1, // the test binary always uses more than 1 MB
		})
		if err := p.Start(t.Context()); err == nil {
			_ = p.Stop(t.Context())
			t.Fatal("expected memory limit error")
		}
		if p.IsRunning() {
			t.Error("must not be running after failed Start")
		}
	})

	t.Run("invalid server address", func(t *testing.T) {
		p, _ := NewPyroscopeProfiler(config.Config{
			ApplicationName: "addr-app",
			ServerAddress:   "bad host\x7f",
		})
		err := p.Start(t.Context())
		if err == nil || !strings.Contains(err.Error(), "failed to format server address") {
			t.Fatalf("err = %v, want format error", err)
		}
	})

	t.Run("missing application name", func(t *testing.T) {
		p, _ := NewPyroscopeProfiler(config.Config{ServerAddress: "localhost:4040"})
		if err := p.Start(t.Context()); err == nil {
			_ = p.Stop(t.Context())
			t.Fatal("expected pyroscope to reject empty application name")
		}
	})
}

func newTLSIngestServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/ingest") {
			hits.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	// the self-signed server logs handshake failures to stderr
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	t.Cleanup(srv.Close)
	return srv, &hits
}

func runTLSProfiler(t *testing.T, cfg config.Config) error {
	t.Helper()
	cfg.ApplicationName = "tls-app"
	cfg.ProfileTypes = []core.ProfileType{core.ProfileCPU} // Flush hangs in pyroscope-go without the CPU collector
	p, _ := NewPyroscopeProfiler(cfg)
	if err := p.Start(t.Context()); err != nil {
		return err
	}
	p.profiler.Flush(false) // upload now instead of waiting for the upload interval
	return p.Stop(t.Context())
}

func TestPyroscopeProfilerTLSSkipVerifyReachesServer(t *testing.T) {
	srv, hits := newTLSIngestServer(t)
	// bare host:port + EnableTLS must use https://
	addr := strings.TrimPrefix(srv.URL, "https://")
	if err := runTLSProfiler(t, config.Config{ServerAddress: addr, EnableTLS: true, SkipTLSVerify: true}); err != nil {
		t.Fatalf("run: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for hits.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if hits.Load() == 0 {
		t.Fatal("profiler never reached /ingest over TLS")
	}
}

func TestPyroscopeProfilerTLSVerifyRejectsSelfSigned(t *testing.T) {
	srv, hits := newTLSIngestServer(t)
	if err := runTLSProfiler(t, config.Config{ServerAddress: srv.URL, EnableTLS: true}); err != nil {
		t.Fatalf("run: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	if hits.Load() != 0 {
		t.Fatalf("self-signed server was reached %d times without SkipTLSVerify", hits.Load())
	}
}

func TestPyroscopeProfilerTLSConfigErrors(t *testing.T) {
	srv := newIngestServer(t)
	tests := []struct {
		name string
		cfg  config.Config
	}{
		{"explicit http with EnableTLS", config.Config{ServerAddress: srv.URL, EnableTLS: true}},
		{"cert without key", config.Config{ServerAddress: "https://x", EnableTLS: true, TLSCertPath: "cert.pem"}},
		{"unreadable key pair", config.Config{ServerAddress: "https://x", EnableTLS: true, TLSCertPath: "/nope/c.pem", TLSKeyPath: "/nope/k.pem"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := runTLSProfiler(t, tc.cfg); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
