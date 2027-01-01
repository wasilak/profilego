package profiler

import (
	"bytes"
	"sync"
)

// syncBuffer is a bytes.Buffer that is safe to read while another goroutine writes to it.
// Tests that swap the default slog logger for a buffer need it: a Pyroscope session left
// running by an earlier test keeps logging through that logger.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}
