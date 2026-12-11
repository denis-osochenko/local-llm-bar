package collector

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/denis-osochenko/local-llm-bar/internal/history"
	"github.com/denis-osochenko/local-llm-bar/internal/llama"
)

// Spec: model is null while unavailable, even if /v1/models still answers.
func TestModelNilAfterGoingDown(t *testing.T) {
	srv := httptest.NewServer(handler(func(n int64) (int, string, time.Duration) {
		if n > 30 {
			return 500, "boom", 0
		}
		return climbing(n)
	}))
	defer srv.Close()
	c := New(fastCfg(), readyGPU(), llama.NewClient(srv.URL, "", time.Second), history.New(100), nil)

	sawModel := make(chan struct{})
	go func() {
		for c.Model() == nil {
			time.Sleep(2 * time.Millisecond)
		}
		close(sawModel)
	}()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	select {
	case <-sawModel:
	case <-time.After(time.Second):
		t.Fatal("model never appeared")
	}
	time.Sleep(800 * time.Millisecond) // > 30 polls and several model polls
	if m := c.Model(); m != nil {
		t.Fatalf("Model = %q while down, want nil", *m)
	}
}
