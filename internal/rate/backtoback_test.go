package rate

import (
	"testing"
	"time"

	"github.com/denis-osochenko/local-llm-bar/internal/llama"
	"github.com/denis-osochenko/local-llm-bar/internal/sample"
)

// Back-to-back requests without an idle second: the previous burst's last
// change point must not anchor the new burst's rate.
func TestBackToBackGenAfterPrefill(t *testing.T) {
	const sec = time.Second
	r := drive(30*sec, func(at time.Duration) []llama.Slot {
		var gen int64
		switch {
		case at < 10*sec:
			gen = 12 * int64(at/poll+1)
		case at < 19*sec:
			gen = 12 * int64(10*sec/poll)
		default:
			gen = 12*int64(10*sec/poll) + 12*int64((at-19*sec)/poll+1)
		}
		pp := 2048 * steps(at, 10700*time.Millisecond, 700*time.Millisecond, 12)
		return []llama.Slot{{ID: 0, IsProcessing: true, Decoded: gen, PromptProcessed: pp}}
	})
	n := 0
	for _, x := range r {
		if x.at < 20*sec || x.at > 29*sec {
			continue
		}
		n++
		if x.phase != sample.PhaseWriting || !within(x.gen, 48, 0.10) {
			t.Errorf("t=%v: %+v", x.at, x)
		}
	}
	if n == 0 {
		t.Fatal("nothing checked")
	}
}

func TestBackToBackPrefillAfterGen(t *testing.T) {
	const sec = time.Second
	const want = 2048 / 0.7
	r := drive(30*sec, func(at time.Duration) []llama.Slot {
		pp := 2048 * steps(at, 700*time.Millisecond, 700*time.Millisecond, 13)
		pp += 2048 * steps(at, 20700*time.Millisecond, 700*time.Millisecond, 20)
		var gen int64
		if at >= 9*sec {
			gen = 12 * int64((min(at, 20*sec)-9*sec)/poll+1)
		}
		return []llama.Slot{{ID: 0, IsProcessing: true, Decoded: gen, PromptProcessed: pp}}
	})
	n := 0
	for _, x := range r {
		if x.at < 22*sec || x.at > 27*sec {
			continue
		}
		n++
		if x.phase != sample.PhaseReading || !within(x.pp, want, 0.10) {
			t.Errorf("t=%v: %+v", x.at, x)
		}
	}
	if n == 0 {
		t.Fatal("nothing checked")
	}
}

// A prompt that grows the counter once reads pp from the run's first poll.
func TestSingleBatchPromptReadsNonZero(t *testing.T) {
	r := drive(4*time.Second, func(at time.Duration) []llama.Slot {
		s := llama.Slot{ID: 0, IsProcessing: true}
		if at >= 500*time.Millisecond {
			s.PromptProcessed = 1500
		}
		if at >= 750*time.Millisecond {
			s.Decoded = 12 * int64((at-750*time.Millisecond)/poll+1)
		}
		return []llama.Slot{s}
	})
	if len(r) == 0 {
		t.Fatal("no results")
	}
	if x := r[0]; x.at != time.Second || !within(x.pp, 3000, 0.10) {
		t.Errorf("first second: %+v, want pp ~3000", x)
	}
	for _, x := range r[1:] {
		if x.pp != 0 {
			t.Errorf("t=%v: pp=%v after prefill ended", x.at, x.pp)
		}
	}
}
