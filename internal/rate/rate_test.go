package rate

import (
	"math"
	"testing"
	"time"

	"github.com/denis-osochenko/local-llm-bar/internal/llama"
	"github.com/denis-osochenko/local-llm-bar/internal/sample"
)

var t0 = time.Unix(1000, 0)

const poll = 250 * time.Millisecond

type res struct {
	at    time.Duration
	gen   float64
	pp    float64
	phase sample.Phase
}

// drive feeds the scenario to a fresh estimator: Observe every 250 ms from
// t=0 to dur inclusive, Result at every whole second >= 1 s right after that
// instant's Observe.
func drive(dur time.Duration, scenario func(t time.Duration) []llama.Slot) []res {
	e := New(DefaultWindow)
	var out []res
	for t := time.Duration(0); t <= dur; t += poll {
		e.Observe(t0.Add(t), scenario(t))
		if t >= time.Second && t%time.Second == 0 {
			g, p, ph := e.Result(t0.Add(t))
			out = append(out, res{t, g, p, ph})
		}
	}
	return out
}

// steps returns how many step events happened by t: first, first+period, ...
func steps(t, first, period time.Duration, n int) int64 {
	if t < first {
		return 0
	}
	c := int64((t-first)/period) + 1
	if c > int64(n) {
		c = int64(n)
	}
	return c
}

func prefill(first time.Duration, n int) func(time.Duration) []llama.Slot {
	return func(t time.Duration) []llama.Slot {
		return []llama.Slot{{ID: 0, IsProcessing: true, PromptProcessed: 2048 * steps(t, first, 700*time.Millisecond, n)}}
	}
}

// generation: +12 tokens per poll (48 tok/s) from `from` on, on top of base.
func generation(from time.Duration, base int64) func(time.Duration) []llama.Slot {
	return func(t time.Duration) []llama.Slot {
		var d int64
		if t >= from {
			d = 12 * int64((t-from)/poll+1)
		}
		return []llama.Slot{{ID: 0, IsProcessing: true, Decoded: base + d}}
	}
}

func within(got, want, frac float64) bool { return math.Abs(got-want) <= want*frac }

func TestIdle(t *testing.T) {
	r := drive(5*time.Second, func(time.Duration) []llama.Slot {
		return []llama.Slot{{ID: 0}}
	})
	if len(r) == 0 {
		t.Fatal("no results")
	}
	for _, x := range r {
		if x.gen != 0 || x.pp != 0 || x.phase != sample.PhaseIdle {
			t.Fatalf("t=%v: got %+v", x.at, x)
		}
	}
}

func TestMissingFieldsZero(t *testing.T) {
	r := drive(3*time.Second, func(time.Duration) []llama.Slot {
		return []llama.Slot{{}}
	})
	if len(r) == 0 {
		t.Fatal("no results")
	}
	for _, x := range r {
		if x.gen != 0 || x.pp != 0 || x.phase != sample.PhaseIdle {
			t.Fatalf("t=%v: got %+v", x.at, x)
		}
	}
}

func TestSteadyPrefillWithin10Percent(t *testing.T) {
	const want = 2048 / 0.7
	for _, first := range []time.Duration{700 * time.Millisecond, 300 * time.Millisecond} {
		last := first + 12*700*time.Millisecond
		// Two steps seen (3 change points) cannot beat 250 ms poll quantization:
		// 1.25 s observed vs 1.4 s real is +12%. From the third step it is within 10%.
		from := 2 * time.Second
		if first == 300*time.Millisecond {
			from = 3 * time.Second
		}
		minPP, maxPP := math.Inf(1), math.Inf(-1)
		n := 0
		for _, r := range drive(last+2*time.Second, prefill(first, 13)) {
			if r.at < from || r.at > last {
				continue
			}
			n++
			pp := (r.pp - want) / want * 100
			minPP, maxPP = math.Min(minPP, pp), math.Max(maxPP, pp)
			if r.phase != sample.PhaseReading {
				t.Errorf("first=%v t=%v: phase %v", first, r.at, r.phase)
			}
			if !within(r.pp, want, 0.10) {
				t.Errorf("first=%v t=%v: pp=%v (%.1f%%)", first, r.at, r.pp, pp)
			}
			if r.gen != 0 {
				t.Errorf("first=%v t=%v: gen=%v", first, r.at, r.gen)
			}
		}
		if n == 0 {
			t.Fatal("no results checked")
		}
		t.Logf("first=%v: pp error min %.1f%% max %.1f%% over %d results", first, minPP, maxPP, n)
	}
}

func TestSteadyGeneration(t *testing.T) {
	n := 0
	for _, r := range drive(10*time.Second, generation(0, 0)) {
		if r.at < 2*time.Second {
			continue
		}
		n++
		if r.phase != sample.PhaseWriting || !within(r.gen, 48, 0.10) {
			t.Errorf("t=%v: %+v", r.at, r)
		}
	}
	if n == 0 {
		t.Fatal("nothing checked")
	}
}

func TestPrefillThenWriting(t *testing.T) {
	gen := generation(4*time.Second, 0)
	pf := prefill(700*time.Millisecond, 5) // 5 steps: done by 3.5 s
	r := drive(10*time.Second, func(at time.Duration) []llama.Slot {
		return []llama.Slot{{ID: 0, IsProcessing: true,
			PromptProcessed: pf(at)[0].PromptProcessed, Decoded: gen(at)[0].Decoded}}
	})
	writing, sawReading := false, false
	for _, x := range r {
		switch x.phase {
		case sample.PhaseIdle:
			t.Fatalf("t=%v: idle", x.at)
		case sample.PhaseReading:
			sawReading = true
			if writing {
				t.Fatalf("t=%v: reading after writing", x.at)
			}
		case sample.PhaseWriting:
			writing = true
		}
		if x.at >= 6*time.Second && x.phase != sample.PhaseWriting {
			t.Errorf("t=%v: phase %v", x.at, x.phase)
		}
	}
	if !sawReading || !writing {
		t.Fatalf("reading=%v writing=%v", sawReading, writing)
	}
}

func TestHoldDuringSlowBatch(t *testing.T) {
	r := drive(20*time.Second, func(at time.Duration) []llama.Slot {
		return []llama.Slot{{ID: 0, IsProcessing: true,
			PromptProcessed: 2048 * steps(at, 2500*time.Millisecond, 2500*time.Millisecond, 100)}}
	})
	if len(r) == 0 {
		t.Fatal("no results")
	}
	for _, x := range r {
		if x.phase != sample.PhaseReading {
			t.Errorf("t=%v: phase %v", x.at, x.phase)
		}
	}
}

func TestCachedPromptHold(t *testing.T) {
	r := drive(8*time.Second, func(time.Duration) []llama.Slot {
		return []llama.Slot{{ID: 0, IsProcessing: true}}
	})
	if len(r) == 0 {
		t.Fatal("no results")
	}
	for _, x := range r {
		if x.phase != sample.PhaseReading || x.gen != 0 || x.pp != 0 {
			t.Errorf("t=%v: %+v", x.at, x)
		}
	}
}

func TestRequestBoundaryReset(t *testing.T) {
	r := drive(8*time.Second, func(at time.Duration) []llama.Slot {
		switch {
		case at < time.Second:
			return []llama.Slot{{ID: 0, IsProcessing: true, Decoded: 300}}
		case at <= 2*time.Second:
			return []llama.Slot{{ID: 0, Decoded: 0}}
		default:
			return []llama.Slot{{ID: 0, IsProcessing: true, Decoded: 12 * int64((at-2*time.Second)/poll)}}
		}
	})
	for _, x := range r {
		if x.gen < 0 || x.pp < 0 {
			t.Errorf("t=%v: negative %+v", x.at, x)
		}
		switch {
		case x.at == 2*time.Second:
			if x.phase != sample.PhaseIdle || x.gen != 0 || x.pp != 0 {
				t.Errorf("t=%v: want idle, got %+v", x.at, x)
			}
		case x.at >= 4*time.Second:
			if x.phase != sample.PhaseWriting || !within(x.gen, 48, 0.10) {
				t.Errorf("t=%v: %+v", x.at, x)
			}
		}
	}
}

func TestCounterDropMidStream(t *testing.T) {
	r := drive(8*time.Second, func(at time.Duration) []llama.Slot {
		if at < time.Second {
			return []llama.Slot{{ID: 0, IsProcessing: true, Decoded: 500}}
		}
		return []llama.Slot{{ID: 0, IsProcessing: true, Decoded: 10 + 12*int64((at-time.Second)/poll)}}
	})
	for _, x := range r {
		if x.gen < 0 || x.pp < 0 {
			t.Errorf("t=%v: negative %+v", x.at, x)
		}
		if x.at >= 5*time.Second && (x.phase != sample.PhaseWriting || !within(x.gen, 48, 0.10)) {
			t.Errorf("t=%v: %+v", x.at, x)
		}
	}
	// The drop is counted as a delta of 10 (the new value), not -490.
	e := New(DefaultWindow)
	e.Observe(t0, []llama.Slot{{ID: 0, IsProcessing: true, Decoded: 500}})
	e.Observe(t0.Add(poll), []llama.Slot{{ID: 0, IsProcessing: true, Decoded: 10}})
	e.Observe(t0.Add(2*poll), []llama.Slot{{ID: 0, IsProcessing: true, Decoded: 22}})
	// 10 then 12 over 250 ms between the two change points: 12 / 0.25 = 48.
	if g, _, _ := e.Result(t0.Add(2 * poll)); g != 48 {
		t.Fatalf("gen=%v, want 48", g)
	}
}

func TestTwoSlots(t *testing.T) {
	pf := prefill(700*time.Millisecond, 100)
	g := generation(0, 0)
	n := 0
	r := drive(12*time.Second, func(at time.Duration) []llama.Slot {
		return []llama.Slot{
			{ID: 0, IsProcessing: true, Decoded: g(at)[0].Decoded},
			{ID: 1, IsProcessing: true, PromptProcessed: pf(at)[0].PromptProcessed},
		}
	})
	for _, x := range r {
		if x.at < 2*time.Second {
			continue
		}
		n++
		if x.phase != sample.PhaseWriting || !within(x.gen, 48, 0.10) || !within(x.pp, 2048/0.7, 0.10) {
			t.Errorf("t=%v: %+v", x.at, x)
		}
	}
	if n == 0 {
		t.Fatal("nothing checked")
	}
}

func TestReset(t *testing.T) {
	e := New(DefaultWindow)
	for i := 0; i < 8; i++ {
		e.Observe(t0.Add(time.Duration(i)*poll), []llama.Slot{{ID: 0, IsProcessing: true, Decoded: int64(12 * i)}})
	}
	e.Reset()
	g, p, ph := e.Result(t0.Add(2 * time.Second))
	if g != 0 || p != 0 || ph != sample.PhaseIdle {
		t.Fatalf("got %v %v %v", g, p, ph)
	}
	// Counters are forgotten: a large counter after Reset is a baseline, not a delta.
	e.Observe(t0.Add(3*time.Second), []llama.Slot{{ID: 0, IsProcessing: true, Decoded: 90000}})
	if g, _, _ := e.Result(t0.Add(3 * time.Second)); g != 0 {
		t.Fatalf("spike after reset: %v", g)
	}
}

// A generation request's own short prompt must not leave pp_tps lingering
// for the whole window while phase is writing.
func TestInactivePhaseZeroedWriting(t *testing.T) {
	g := generation(time.Second, 0)
	r := drive(8*time.Second, func(at time.Duration) []llama.Slot {
		var pp int64
		switch {
		case at >= 500*time.Millisecond:
			pp = 10
		case at >= 250*time.Millisecond:
			pp = 5
		}
		return []llama.Slot{{ID: 0, IsProcessing: true, PromptProcessed: pp, Decoded: g(at)[0].Decoded}}
	})
	n := 0
	for _, x := range r {
		if x.at < 2*time.Second {
			continue
		}
		n++
		if x.phase != sample.PhaseWriting || x.pp != 0 || !within(x.gen, 48, 0.10) {
			t.Errorf("t=%v: %+v", x.at, x)
		}
	}
	if n == 0 {
		t.Fatal("nothing checked")
	}
}

// Mirror: a few generated tokens, then a prefill; gen must not linger.
func TestInactivePhaseZeroedReading(t *testing.T) {
	pf := prefill(1250*time.Millisecond, 100)
	r := drive(10*time.Second, func(at time.Duration) []llama.Slot {
		var d int64
		switch {
		case at >= 500*time.Millisecond:
			d = 8
		case at >= 250*time.Millisecond:
			d = 4
		}
		return []llama.Slot{{ID: 0, IsProcessing: true, Decoded: d, PromptProcessed: pf(at)[0].PromptProcessed}}
	})
	n := 0
	for _, x := range r {
		if x.at < 2*time.Second {
			continue
		}
		n++
		if x.phase != sample.PhaseReading || x.gen != 0 || !within(x.pp, 2048/0.7, 0.12) {
			t.Errorf("t=%v: %+v", x.at, x)
		}
	}
	if n == 0 {
		t.Fatal("nothing checked")
	}
}
