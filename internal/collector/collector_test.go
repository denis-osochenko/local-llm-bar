package collector

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/denis-osochenko/local-llm-bar/internal/gpu"
	"github.com/denis-osochenko/local-llm-bar/internal/history"
	"github.com/denis-osochenko/local-llm-bar/internal/llama"
	"github.com/denis-osochenko/local-llm-bar/internal/sample"
)

func fastCfg() Config {
	return Config{
		SlotsEvery:  10 * time.Millisecond,
		SampleEvery: 40 * time.Millisecond,
		ModelEvery:  100 * time.Millisecond,
		FailAfter:   3,
	}
}

func readyGPU() *gpu.Fake {
	return &gpu.Fake{GPUName: "X", Fans: 1, Next: gpu.Reading{
		TempC: sample.Ptr(60), PowerW: sample.Ptr(200), FanPct: []int{40},
	}}
}

// slotsFn gets the 1-based call number and returns status, body and a delay.
type slotsFn func(n int64) (int, string, time.Duration)

func slotsBody(decoded int64) string {
	return fmt.Sprintf(`[{"id":0,"is_processing":true,"n_prompt_tokens_processed":0,"next_token":[{"n_decoded":%d}]}]`, decoded)
}

func handler(fn slotsFn) http.Handler {
	var n atomic.Int64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slots":
			code, body, delay := fn(n.Add(1))
			if delay > 0 {
				select {
				case <-time.After(delay):
				case <-r.Context().Done():
					return
				}
			}
			w.WriteHeader(code)
			io.WriteString(w, body)
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"alias"}]}`)
		default:
			http.NotFound(w, r)
		}
	})
}

func climbing(n int64) (int, string, time.Duration) { return 200, slotsBody(n * 5), 0 }

// runFor runs c for d, then cancels and requires Run to return.
func runFor(t *testing.T, c *Collector, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	time.Sleep(d)
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

func TestEmitsOneSamplePerInterval(t *testing.T) {
	srv := httptest.NewServer(handler(climbing))
	defer srv.Close()
	h := history.New(100)
	c := New(fastCfg(), readyGPU(), llama.NewClient(srv.URL, "", time.Second), h, nil)
	runFor(t, c, time.Second)
	got := h.Since(0)
	if len(got) < 22 || len(got) > 28 {
		t.Fatalf("samples = %d, want 22..28", len(got))
	}
	for i := 1; i < len(got); i++ {
		if got[i].T <= got[i-1].T {
			t.Fatalf("T not increasing at %d: %d <= %d", i, got[i].T, got[i-1].T)
		}
	}
	if got[0].TempC == nil || *got[0].TempC != 60 || got[0].PowerW == nil || len(got[0].FanPct) != 1 {
		t.Fatalf("GPU fields not set: %+v", got[0])
	}
}

func TestGenerationFlowsThrough(t *testing.T) {
	srv := httptest.NewServer(handler(climbing))
	defer srv.Close()
	h := history.New(100)
	c := New(fastCfg(), readyGPU(), llama.NewClient(srv.URL, "", time.Second), h, nil)
	runFor(t, c, 500*time.Millisecond)
	got := h.Since(0)
	if len(got) < 4 {
		t.Fatalf("too few samples: %d", len(got))
	}
	for _, s := range got[len(got)-3:] {
		if s.Phase == nil || *s.Phase != sample.PhaseWriting {
			t.Fatalf("phase = %v, want writing", s.Phase)
		}
		if s.GenTPS == nil || *s.GenTPS <= 0 {
			t.Fatalf("gen_tps = %v, want > 0", s.GenTPS)
		}
	}
}

func TestUnauthorizedNullsLlamaFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	h := history.New(100)
	c := New(fastCfg(), readyGPU(), llama.NewClient(srv.URL, "k", time.Second), h, nil)
	runFor(t, c, 300*time.Millisecond)
	got := h.Since(0)
	if len(got) == 0 {
		t.Fatal("no samples")
	}
	for _, s := range got {
		if s.GenTPS != nil || s.PPTPS != nil || s.Phase != nil {
			t.Fatalf("llama fields should be nil: %+v", s)
		}
		if s.TempC == nil || s.PowerW == nil || s.FanPct == nil {
			t.Fatalf("GPU fields should be set: %+v", s)
		}
	}
	if c.Model() != nil {
		t.Fatalf("Model = %v, want nil", *c.Model())
	}
}

func TestServerDownThenUp(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close() // port now refuses connections

	srv := httptest.NewUnstartedServer(handler(climbing))
	srv.Listener.Close()
	defer srv.Close()

	h := history.New(100)
	c := New(fastCfg(), readyGPU(), llama.NewClient("http://"+addr, "", 200*time.Millisecond), h, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	time.Sleep(150 * time.Millisecond)
	if c.Model() != nil {
		t.Fatal("Model should be nil while down")
	}
	if s, ok := h.Latest(); !ok || s.Phase != nil || s.GenTPS != nil {
		t.Fatalf("llama fields should be nil while down: %+v ok=%v", s, ok)
	}

	l2, err := net.Listen("tcp", addr)
	if err != nil {
		t.Skipf("port reuse failed: %v", err)
	}
	srv.Listener = l2
	srv.Start()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		m := c.Model()
		s, ok := h.Latest()
		if m != nil && ok && s.Phase != nil {
			if *m != "alias" {
				t.Fatalf("Model = %q", *m)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("did not recover after server started")
}

func TestSingleTimeoutSkipped(t *testing.T) {
	srv := httptest.NewServer(handler(func(n int64) (int, string, time.Duration) {
		if n == 10 {
			return 200, slotsBody(n * 5), 300 * time.Millisecond
		}
		return climbing(n)
	}))
	defer srv.Close()
	h := history.New(100)
	c := New(fastCfg(), readyGPU(), llama.NewClient(srv.URL, "", 30*time.Millisecond), h, nil)
	runFor(t, c, 700*time.Millisecond)
	got := h.Since(0)
	if len(got) < 5 {
		t.Fatalf("too few samples: %d", len(got))
	}
	// the first sample may precede the first successful poll; none after it may be nil
	for _, s := range got[1:] {
		if s.Phase == nil {
			t.Fatalf("nil phase after single timeout: %+v", s)
		}
	}
}

func TestRepeatedTimeoutsNull(t *testing.T) {
	srv := httptest.NewServer(handler(func(n int64) (int, string, time.Duration) {
		if n <= 20 {
			return climbing(n)
		}
		return 200, slotsBody(n * 5), 300 * time.Millisecond
	}))
	defer srv.Close()
	h := history.New(100)
	c := New(fastCfg(), readyGPU(), llama.NewClient(srv.URL, "", 30*time.Millisecond), h, nil)
	runFor(t, c, 900*time.Millisecond)
	s, ok := h.Latest()
	if !ok {
		t.Fatal("no samples")
	}
	if s.Phase != nil || s.GenTPS != nil || s.PPTPS != nil {
		t.Fatalf("llama fields should be nil after repeated timeouts: %+v", s)
	}
	if s.TempC == nil {
		t.Fatal("GPU fields should still be set")
	}
}

func TestGPUNil(t *testing.T) {
	srv := httptest.NewServer(handler(climbing))
	defer srv.Close()
	h := history.New(100)
	c := New(fastCfg(), &gpu.Fake{}, llama.NewClient(srv.URL, "", time.Second), h, nil)
	runFor(t, c, 400*time.Millisecond)
	s, ok := h.Latest()
	if !ok {
		t.Fatal("no samples")
	}
	if s.TempC != nil || s.PowerW != nil || s.FanPct != nil {
		t.Fatalf("GPU fields should be nil: %+v", s)
	}
	if s.Phase == nil || s.GenTPS == nil {
		t.Fatalf("llama fields should be set: %+v", s)
	}
}

type lockedBuf struct {
	mu sync.Mutex
	sb strings.Builder
}

func (b *lockedBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sb.Write(p)
}

func (b *lockedBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sb.String()
}

func TestLogsNoKey(t *testing.T) {
	srv := httptest.NewServer(handler(func(int64) (int, string, time.Duration) { return 401, "no", 0 }))
	defer srv.Close()
	buf := &lockedBuf{}
	log := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c := New(fastCfg(), readyGPU(), llama.NewClient(srv.URL, "SECRET-KEY-123", time.Second), history.New(10), log)
	runFor(t, c, 300*time.Millisecond)
	out := buf.String()
	if strings.Contains(out, "SECRET-KEY-123") {
		t.Fatalf("log leaks key: %s", out)
	}
	if !strings.Contains(out, "unavailable") {
		t.Fatalf("expected transition log, got: %q", out)
	}
	if n := strings.Count(out, "unavailable"); n != 1 {
		t.Fatalf("want exactly one unavailable log, got %d: %s", n, out)
	}
}
