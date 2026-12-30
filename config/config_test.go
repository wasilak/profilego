package config

import (
	"errors"
	"testing"
	"time"

	"github.com/wasilak/profilego/core"
)

func TestConfigValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		cfg       Config
		wantField string // empty means valid
	}{
		{"valid pyroscope", Config{ApplicationName: "app", ServerAddress: "localhost:4040", Backend: core.PyroscopeBackend}, ""},
		{"missing name", Config{ServerAddress: "localhost:4040", Backend: core.PyroscopeBackend}, "ApplicationName"},
		{"missing address for pyroscope", Config{ApplicationName: "app", Backend: core.PyroscopeBackend}, "ServerAddress"},
		{"missing address for empty backend", Config{ApplicationName: "app"}, "ServerAddress"},
		{"pprof needs no address", Config{ApplicationName: "app", Backend: core.PprofBackend}, ""},
		{"name checked first", Config{Backend: core.PyroscopeBackend}, "ApplicationName"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.cfg.Validate()
			if tc.wantField == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			var cfgErr *ConfigError
			if !errors.As(err, &cfgErr) {
				t.Fatalf("err = %v, want *ConfigError", err)
			}
			if cfgErr.Field != tc.wantField {
				t.Errorf("Field = %q, want %q", cfgErr.Field, tc.wantField)
			}
		})
	}
}

func TestDefaultConfig(t *testing.T) {
	t.Parallel()

	d := DefaultConfig
	if d.ApplicationName != "my-app" || d.Backend != core.PyroscopeBackend || d.ServerAddress != "127.0.0.1:4040" {
		t.Errorf("unexpected identity defaults: %+v", d)
	}
	if d.InitialState != core.ProfilingEnabled || d.MemoryLimitMB != 50 || d.LogLevel != "info" || d.Timeout != 10*time.Second {
		t.Errorf("unexpected runtime defaults: %+v", d)
	}
	if d.EnableTLS || d.SkipTLSVerify {
		t.Error("TLS flags must default to false")
	}
	if got := len(d.ProfileTypes); got != 10 {
		t.Errorf("len(ProfileTypes) = %d, want 10", got)
	}
	if d.Tags == nil {
		t.Error("Tags must be a non-nil map")
	}
	if err := d.Validate(); err != nil {
		t.Errorf("DefaultConfig must be valid: %v", err)
	}
}

func TestConfigError(t *testing.T) {
	t.Parallel()

	err := &ConfigError{Field: "test", Message: "test message"}
	if want := "config error (test): test message"; err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
}
