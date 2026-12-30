package profilego

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// captureSlog swaps the default slog logger for a buffer-backed one at debug level.
// slog.Default is process-global, so callers must not use t.Parallel.
func captureSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	orig := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(orig) })
	return &buf
}

func TestHandleMessage(t *testing.T) {
	t.Parallel()

	tests := []struct{ in, want string }{
		{"test message", "profilego - test message"},
		{"  padded  ", "profilego - padded"},
		{"prefix: detail: more", "profilego - prefix"},
		{"", "profilego - "},
	}
	for _, tc := range tests {
		if got := (ProfilingLogger{}).handleMessage(tc.in); got != tc.want {
			t.Errorf("handleMessage(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLogLevels(t *testing.T) {
	logger := ProfilingLogger{}
	ctx := t.Context()

	tests := []struct {
		name  string
		log   func()
		level string
		msg   string
	}{
		{"InfoContext", func() { logger.InfoContext(ctx, "ctx info", "key", "value") }, "INFO", "profilego - ctx info"},
		{"DebugContext", func() { logger.DebugContext(ctx, "ctx debug", "key", "value") }, "DEBUG", "profilego - ctx debug"},
		{"ErrorContext", func() { logger.ErrorContext(ctx, "ctx error", "key", "value") }, "ERROR", "profilego - ctx error"},
		// The legacy methods deliberately log at debug level to keep library noise out of app logs.
		{"Infof", func() { logger.Infof("legacy info") }, "DEBUG", "profilego - legacy info"},
		{"Debugf", func() { logger.Debugf("legacy debug") }, "DEBUG", "profilego - legacy debug"},
		{"Errorf", func() { logger.Errorf("legacy error") }, "ERROR", "profilego - legacy error"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			buf := captureSlog(t)
			tc.log()

			out := buf.String()
			if !strings.Contains(out, "level="+tc.level) {
				t.Errorf("want level=%s in %q", tc.level, out)
			}
			if !strings.Contains(out, "msg=\""+tc.msg+"\"") {
				t.Errorf("want msg %q in %q", tc.msg, out)
			}
		})
	}
}

func TestLogKeyValuePairs(t *testing.T) {
	buf := captureSlog(t)
	ProfilingLogger{}.InfoContext(t.Context(), "test message", "testkey", "testvalue")

	if out := buf.String(); !strings.Contains(out, "testkey=testvalue") {
		t.Errorf("attributes missing from %q", out)
	}
}
