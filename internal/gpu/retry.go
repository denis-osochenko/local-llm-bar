package gpu

import (
	"errors"
	"sync"
	"time"
)

// ErrUnsupported is returned by OpenNVML in builds without NVML.
var ErrUnsupported = errors.New("gpu: NVML not available in this build")

type retrying struct {
	open  func() (Source, error)
	every time.Duration
	now   func() time.Time

	mu    sync.Mutex
	inner Source
	last  time.Time
	tried bool
}

// Retrying opens the source lazily, at most once per every, and reopens it
// when the inner source reports Broken() == true. Safe for concurrent use.
func Retrying(open func() (Source, error), every time.Duration, now func() time.Time) Source {
	return &retrying{open: open, every: every, now: now}
}

// get returns the live inner source or nil. Caller holds mu.
func (r *retrying) get() Source {
	if r.inner != nil {
		if b, ok := r.inner.(interface{ Broken() bool }); !ok || !b.Broken() {
			return r.inner
		}
		r.inner = nil
	}
	t := r.now()
	if r.tried && t.Sub(r.last) < r.every {
		return nil
	}
	r.tried, r.last = true, t
	// Known: open runs under r.mu, so Name/FanCount from /api/info and the
	// sample loop's Read wait while nvml.Init runs (seconds without persistence
	// mode). At most once per retry interval; accepted for v1.
	if s, err := r.open(); err == nil && s != nil {
		r.inner = s
	}
	return r.inner
}

func (r *retrying) Name() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.get(); s != nil {
		return s.Name()
	}
	return ""
}

func (r *retrying) FanCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.get(); s != nil {
		return s.FanCount()
	}
	return 0
}

func (r *retrying) Read() Reading {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.get(); s != nil {
		return s.Read()
	}
	return Reading{}
}
