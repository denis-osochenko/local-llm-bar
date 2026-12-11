// Package history keeps a fixed-size, in-memory ring of recent samples.
package history

import (
	"sync"

	"github.com/denis-osochenko/local-llm-bar/internal/sample"
)

// Buffer is a ring of the most recent samples. Safe for one writer and many readers.
type Buffer struct {
	mu    sync.RWMutex
	buf   []sample.Sample
	start int // index of the oldest sample
	n     int // number of valid samples
}

// New returns a Buffer that holds up to capacity samples. It panics if capacity < 1.
func New(capacity int) *Buffer {
	if capacity < 1 {
		panic("history: capacity must be >= 1")
	}
	return &Buffer{buf: make([]sample.Sample, capacity)}
}

// Add appends s, dropping the oldest sample when the buffer is full.
func (b *Buffer) Add(s sample.Sample) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.n < len(b.buf) {
		b.buf[(b.start+b.n)%len(b.buf)] = s
		b.n++
		return
	}
	b.buf[b.start] = s
	b.start = (b.start + 1) % len(b.buf)
}

// Since returns a new slice of samples with T > t, oldest first.
func (b *Buffer) Since(t int64) []sample.Sample {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]sample.Sample, 0, b.n)
	for i := 0; i < b.n; i++ {
		s := b.buf[(b.start+i)%len(b.buf)]
		if s.T > t {
			out = append(out, s)
		}
	}
	return out
}

// Latest returns the newest sample and whether one exists.
func (b *Buffer) Latest() (sample.Sample, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.n == 0 {
		return sample.Sample{}, false
	}
	return b.buf[(b.start+b.n-1)%len(b.buf)], true
}
