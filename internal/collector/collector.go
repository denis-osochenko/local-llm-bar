// Package collector polls llama-server and the GPU and writes one sample per interval into a history buffer.
package collector

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/denis-osochenko/local-llm-bar/internal/gpu"
	"github.com/denis-osochenko/local-llm-bar/internal/history"
	"github.com/denis-osochenko/local-llm-bar/internal/llama"
	"github.com/denis-osochenko/local-llm-bar/internal/rate"
	"github.com/denis-osochenko/local-llm-bar/internal/sample"
)

type Config struct {
	SlotsEvery  time.Duration // 250 ms
	SampleEvery time.Duration // 1 s
	ModelEvery  time.Duration // 30 s
	FailAfter   int           // 3 consecutive timeouts → unavailable
}

type availability int

const (
	unknown availability = iota
	up
	down
)

type Collector struct {
	cfg Config
	gpu gpu.Source
	llm llama.Source
	his *history.Buffer
	log *slog.Logger

	mu       sync.Mutex // guards everything below
	est      *rate.Estimator
	state    availability
	timeouts int
	model    *string

	modelNow chan struct{} // asks the model goroutine for an immediate fetch
}

// New returns a Collector. A nil log discards logs.
func New(cfg Config, g gpu.Source, l llama.Source, h *history.Buffer, log *slog.Logger) *Collector {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if cfg.FailAfter < 1 {
		cfg.FailAfter = 1
	}
	return &Collector{
		cfg:      cfg,
		gpu:      g,
		llm:      l,
		his:      h,
		log:      log,
		est:      rate.New(rate.DefaultWindow),
		modelNow: make(chan struct{}, 1),
	}
}

// Model returns the served model alias, or nil until known.
func (c *Collector) Model() *string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.model
}

// Run blocks until ctx is done and all its goroutines have exited.
func (c *Collector) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); c.pollSlots(ctx) }()
	go func() { defer wg.Done(); c.pollModel(ctx) }()
	c.sampleLoop(ctx)
	wg.Wait()
}

func (c *Collector) sampleLoop(ctx context.Context) {
	t := time.NewTicker(c.cfg.SampleEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			c.his.Add(c.take(now))
		}
	}
}

func (c *Collector) take(now time.Time) sample.Sample {
	s := sample.Sample{T: now.UnixMilli()}
	r := c.gpu.Read()
	s.TempC, s.PowerW, s.FanPct = r.TempC, r.PowerW, r.FanPct

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == up {
		gen, pp, phase := c.est.Result(now)
		s.GenTPS, s.PPTPS, s.Phase = sample.Ptr(gen), sample.Ptr(pp), sample.Ptr(phase)
	}
	return s
}

func (c *Collector) pollSlots(ctx context.Context) {
	t := time.NewTicker(c.cfg.SlotsEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		slots, err := c.llm.Slots(ctx)
		if ctx.Err() != nil {
			return
		}
		c.record(time.Now(), slots, err)
	}
}

func (c *Collector) record(now time.Time, slots []llama.Slot, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case err == nil:
		c.timeouts = 0
		if c.state != up {
			c.state = up
			c.log.Info("llama-server available")
			select {
			case c.modelNow <- struct{}{}:
			default:
			}
		}
		c.est.Observe(now, slots)
	case llama.IsTimeout(err):
		c.timeouts++
		if c.timeouts >= c.cfg.FailAfter {
			c.markDown(err)
		}
	default:
		c.timeouts = 0
		c.markDown(err)
	}
}

// markDown must be called with c.mu held.
func (c *Collector) markDown(err error) {
	if c.state == down {
		return
	}
	c.state = down
	c.model = nil // spec: null while unavailable
	c.est.Reset()
	c.log.Warn("llama-server unavailable", "err", err.Error())
}

func (c *Collector) pollModel(ctx context.Context) {
	t := time.NewTicker(c.cfg.ModelEvery)
	defer t.Stop()
	for {
		if m, err := c.llm.Model(ctx); err == nil {
			c.mu.Lock()
			if c.state == up { // a fetch racing markDown must not revive it
				c.model = &m
			}
			c.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-c.modelNow:
		}
	}
}
