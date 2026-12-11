package demo

import (
	"context"
	"testing"
	"time"

	"github.com/denis-osochenko/local-llm-bar/internal/llama"
)

// at returns a clock whose cycle position is offset (cycle starts at the Unix epoch).
func at(offset time.Duration) func() time.Time {
	t := time.Unix(0, 0).Add(offset)
	return func() time.Time { return t }
}

func slot(t *testing.T, now func() time.Time) llama.Slot {
	t.Helper()
	slots, err := NewLlama(now).Slots(context.Background())
	if err != nil {
		t.Fatalf("Slots: %v", err)
	}
	if len(slots) != 1 {
		t.Fatalf("got %d slots, want 1", len(slots))
	}
	return slots[0]
}

func TestLlamaModel(t *testing.T) {
	m, err := NewLlama(at(0)).Model(context.Background())
	if err != nil || m != "demo-model" {
		t.Fatalf("Model = %q, %v; want demo-model, nil", m, err)
	}
}

func TestLlamaIdle(t *testing.T) {
	s := slot(t, at(5*time.Second))
	if s.ID != 0 || s.IsProcessing || s.PromptProcessed != 0 || s.Decoded != 0 {
		t.Fatalf("at 5s got %+v; want idle slot 0", s)
	}
}

func TestLlamaPrefill(t *testing.T) {
	// Prefill starts at 20 s (idle 0-20 s), so 12 s is idle; check inside prefill.
	s := slot(t, at(25*time.Second))
	if !s.IsProcessing {
		t.Fatalf("at 25s IsProcessing = false; want true")
	}
	if s.PromptProcessed <= 0 || s.PromptProcessed%2048 != 0 {
		t.Fatalf("at 25s PromptProcessed = %d; want >0 multiple of 2048", s.PromptProcessed)
	}
}

func TestLlamaPrefillCapped(t *testing.T) {
	// 9 s of prefill = 12 full 700 ms steps = 12 * 2048.
	s := slot(t, at(40*time.Second))
	if s.PromptProcessed != 12*2048 {
		t.Fatalf("at 40s PromptProcessed = %d; want %d", s.PromptProcessed, 12*2048)
	}
}

func TestLlamaGeneration(t *testing.T) {
	s := slot(t, at(40*time.Second))
	if !s.IsProcessing {
		t.Fatalf("at 40s IsProcessing = false; want true")
	}
	if d := s.Decoded; d < 528-12 || d > 528+12 {
		t.Fatalf("at 40s Decoded = %d; want 528 +-12 ((40-29)*48)", d)
	}
}

func TestLlamaIdleAfterGeneration(t *testing.T) {
	s := slot(t, at(75*time.Second))
	if s.IsProcessing || s.PromptProcessed != 0 || s.Decoded != 0 {
		t.Fatalf("at 75s got %+v; want idle slot", s)
	}
}

func TestLlamaRepeatsEvery90s(t *testing.T) {
	a := slot(t, at(40*time.Second))
	b := slot(t, at(130*time.Second))
	if a != b {
		t.Fatalf("at 40s %+v != at 130s %+v", a, b)
	}
}

func TestGPUIdleFans(t *testing.T) {
	r := NewGPU(at(5 * time.Second)).Read()
	if len(r.FanPct) != 2 || r.FanPct[0] != 0 || r.FanPct[1] != 0 {
		t.Fatalf("at 5s FanPct = %v; want [0 0]", r.FanPct)
	}
}

func TestGPUBusy(t *testing.T) {
	r := NewGPU(at(60 * time.Second)).Read()
	if r.TempC == nil || *r.TempC <= 60 {
		t.Fatalf("at 60s TempC = %v; want > 60", r.TempC)
	}
	if r.PowerW == nil || *r.PowerW <= 300 {
		t.Fatalf("at 60s PowerW = %v; want > 300", r.PowerW)
	}
	if len(r.FanPct) != 2 || r.FanPct[0] < 55 || r.FanPct[0] > 65 || r.FanPct[1] < 60 || r.FanPct[1] > 70 {
		t.Fatalf("at 60s FanPct = %v; want ~60 and ~65", r.FanPct)
	}
}

func TestGPUStaticInfo(t *testing.T) {
	g := NewGPU(at(0))
	if g.Name() != "Demo GPU" || g.FanCount() != 2 {
		t.Fatalf("Name=%q FanCount=%d; want Demo GPU, 2", g.Name(), g.FanCount())
	}
}
