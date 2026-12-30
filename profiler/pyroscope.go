package profiler

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/grafana/pyroscope-go"

	"github.com/wasilak/profilego/config"
	"github.com/wasilak/profilego/core"
	"github.com/wasilak/profilego/internal/memory"
)

// pyroscopeLogger implements the logging interface required by pyroscope library
type pyroscopeLogger struct{}

// Infof implements the pyroscope logger interface
func (l pyroscopeLogger) Infof(msg string, params ...interface{}) {
	// As a library, use debug level to avoid polluting application logs
	slog.Debug(l.format(msg, params))
}

// Debugf implements the pyroscope logger interface
func (l pyroscopeLogger) Debugf(msg string, params ...interface{}) {
	slog.Debug(l.format(msg, params))
}

// Errorf implements the pyroscope logger interface
func (l pyroscopeLogger) Errorf(msg string, params ...interface{}) {
	slog.Error(l.format(msg, params))
}

// format applies the printf verbs (if any params were given) and prefixes the message
func (l pyroscopeLogger) format(msg string, params []interface{}) string {
	if len(params) > 0 {
		msg = fmt.Sprintf(msg, params...)
	}
	return l.handleMessage(msg)
}

// handleMessage formats the log message
func (l pyroscopeLogger) handleMessage(msg string) string {
	return fmt.Sprintf("profilego - %s", strings.TrimSpace(msg))
}

// formatServerAddressAsURL formats a server address as a proper URL
// If the address is already a valid URL, it returns it as-is
// If the address is just a host:port, it adds the http:// scheme
func formatServerAddressAsURL(serverAddress string) (string, error) {
	if strings.TrimSpace(serverAddress) == "" {
		return "", errors.New("server address is empty")
	}

	// First, try to parse as URL to see if it's already valid.
	// "host:port" parses with the host as scheme, so require "://" and a host.
	parsedURL, err := url.Parse(serverAddress)
	if err == nil && strings.Contains(serverAddress, "://") && parsedURL.Host != "" {
		// Already a valid URL
		return serverAddress, nil
	}

	// If parsing failed or no scheme, try to add http:// scheme
	httpURL := "http://" + serverAddress
	_, err = url.Parse(httpURL)
	if err == nil {
		return httpURL, nil
	}

	// If that also fails, try https://
	httpsURL := "https://" + serverAddress
	_, err = url.Parse(httpsURL)
	if err == nil {
		return httpsURL, nil
	}

	// If all attempts fail, return the original and let Pyroscope handle it
	return serverAddress, fmt.Errorf("failed to format server address as URL: %s", serverAddress)
}

// applyTLSScheme makes EnableTLS use https. A bare host:port gets https://; an explicit http://
// address contradicts EnableTLS and is rejected instead of silently sending plain HTTP.
func applyTLSScheme(original, formatted string) (string, error) {
	if !strings.Contains(original, "://") {
		return "https://" + strings.TrimPrefix(formatted, "http://"), nil
	}
	if strings.HasPrefix(formatted, "http://") {
		return "", fmt.Errorf("EnableTLS is set but server address %q uses http://", original)
	}
	return formatted, nil
}

// newTLSClient builds the HTTP client for EnableTLS: SkipTLSVerify disables certificate
// verification, TLSCAPath sets the CA that verifies the server, TLSCertPath and TLSKeyPath
// set a client certificate (mutual TLS).
func newTLSClient(cfg config.Config) (*http.Client, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: cfg.SkipTLSVerify} //nolint:gosec // opt-in via SkipTLSVerify
	if cfg.TLSCAPath != "" {
		caPEM, err := os.ReadFile(cfg.TLSCAPath)
		if err != nil {
			return nil, fmt.Errorf("failed to read TLS CA file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caPEM) {
			return nil, fmt.Errorf("TLS CA file %q contains no PEM certificates", cfg.TLSCAPath)
		}
		tlsCfg.RootCAs = pool
	}
	if cfg.TLSCertPath != "" || cfg.TLSKeyPath != "" {
		if cfg.TLSCertPath == "" || cfg.TLSKeyPath == "" {
			return nil, errors.New("TLSCertPath and TLSKeyPath must be set together")
		}
		cert, err := tls.LoadX509KeyPair(cfg.TLSCertPath, cfg.TLSKeyPath)
		if err != nil {
			return nil, fmt.Errorf("failed to load TLS client certificate: %w", err)
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsCfg
	return &http.Client{Transport: transport}, nil
}

// stopWithContext calls profiler.Stop, which pyroscope-go does not let us cancel (it may wait for
// a final upload). When ctx ends first, it returns ctx.Err() and leaves the stop running.
func stopWithContext(ctx context.Context, profiler *pyroscope.Profiler) error {
	done := make(chan error, 1)
	go func() { done <- profiler.Stop() }()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return fmt.Errorf("stopping the Pyroscope profiler: %w", ctx.Err())
	}
}

// PyroscopeProfiler implements the Profiler interface for Pyroscope
type PyroscopeProfiler struct {
	mu       sync.RWMutex
	config   config.Config
	profiler *pyroscope.Profiler
	running  bool
}

// NewPyroscopeProfiler creates a new Pyroscope profiler
func NewPyroscopeProfiler(cfg config.Config) (*PyroscopeProfiler, error) {
	// Use the config as-is (merging should be handled at the InitWithConfig level)
	finalConfig := cfg

	pp := &PyroscopeProfiler{
		config: finalConfig,
	}

	return pp, nil
}

// Name returns the profiler's identifier
func (pp *PyroscopeProfiler) Name() string {
	return "pyroscope"
}

// Start begins profiling
func (pp *PyroscopeProfiler) Start(ctx context.Context) error {
	pp.mu.Lock()
	defer pp.mu.Unlock()

	if pp.running {
		return nil // Already running
	}

	// Check memory limit before starting
	if pp.config.MemoryLimitMB > 0 {
		if err := memory.CheckMemoryLimit(pp.config.MemoryLimitMB); err != nil {
			return err
		}
	}

	// Convert profile types to pyroscope profile types
	profileTypes := make([]pyroscope.ProfileType, 0, len(pp.config.ProfileTypes))
	for _, pt := range pp.config.ProfileTypes {
		pyroPT, ok := pp.convertProfileType(pt)
		if ok {
			profileTypes = append(profileTypes, pyroPT)
		}
	}

	// Format server address as proper URL for Pyroscope library
	formattedServerAddress, err := formatServerAddressAsURL(pp.config.ServerAddress)
	if err != nil {
		return fmt.Errorf("failed to format server address: %w", err)
	}

	var httpClient *http.Client
	if pp.config.EnableTLS {
		formattedServerAddress, err = applyTLSScheme(pp.config.ServerAddress, formattedServerAddress)
		if err != nil {
			return err
		}
		httpClient, err = newTLSClient(pp.config)
		if err != nil {
			return err
		}
	}

	pyroscopeConfig := pyroscope.Config{
		Logger:          pyroscopeLogger{}, // Use logger specifically for pyroscope
		ApplicationName: pp.config.ApplicationName,
		ServerAddress:   formattedServerAddress,
		Tags:            pp.config.Tags,
		ProfileTypes:    profileTypes,
	}
	if httpClient != nil {
		pyroscopeConfig.HTTPClient = httpClient
	}

	profiler, err := pyroscope.Start(pyroscopeConfig)
	if err != nil {
		return err
	}

	pp.profiler = profiler
	pp.running = true
	return nil
}

// Stop gracefully stops profiling
func (pp *PyroscopeProfiler) Stop(ctx context.Context) error {
	pp.mu.Lock()
	defer pp.mu.Unlock()

	if !pp.running || pp.profiler == nil {
		return nil
	}

	// The profiler is released even when ctx ends first: the stop then finishes in the background.
	err := stopWithContext(ctx, pp.profiler)
	pp.profiler = nil
	pp.running = false
	return err
}

// Pause temporarily stops profiling
func (pp *PyroscopeProfiler) Pause(ctx context.Context) error {
	// Pyroscope doesn't support pausing, so we stop and remember the state
	pp.mu.Lock()
	defer pp.mu.Unlock()

	if !pp.running || pp.profiler == nil {
		return nil
	}

	// The profiler is released even when ctx ends first: the stop then finishes in the background.
	err := stopWithContext(ctx, pp.profiler)
	pp.profiler = nil
	pp.running = false
	return err
}

// Resume after pause
func (pp *PyroscopeProfiler) Resume(ctx context.Context) error {
	// Since Pyroscope doesn't support pausing, resume is the same as start
	return pp.Start(ctx)
}

// IsRunning returns the current state of the profiler
func (pp *PyroscopeProfiler) IsRunning() bool {
	pp.mu.RLock()
	defer pp.mu.RUnlock()
	return pp.running
}

// convertProfileType converts internal profile type to pyroscope profile type
func (pp *PyroscopeProfiler) convertProfileType(pt core.ProfileType) (pyroscope.ProfileType, bool) {
	switch pt {
	case core.ProfileCPU:
		return pyroscope.ProfileCPU, true
	case core.ProfileAllocObjects:
		return pyroscope.ProfileAllocObjects, true
	case core.ProfileAllocSpace:
		return pyroscope.ProfileAllocSpace, true
	case core.ProfileInuseObjects:
		return pyroscope.ProfileInuseObjects, true
	case core.ProfileInuseSpace:
		return pyroscope.ProfileInuseSpace, true
	case core.ProfileGoroutines:
		return pyroscope.ProfileGoroutines, true
	case core.ProfileMutexCount:
		return pyroscope.ProfileMutexCount, true
	case core.ProfileMutexDuration:
		return pyroscope.ProfileMutexDuration, true
	case core.ProfileBlockCount:
		return pyroscope.ProfileBlockCount, true
	case core.ProfileBlockDuration:
		return pyroscope.ProfileBlockDuration, true
	default:
		return "", false
	}
}
