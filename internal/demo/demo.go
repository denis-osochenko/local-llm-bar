// Package demo provides synthetic llama and GPU sources for -demo.
// Both are pure functions of the clock: a 90 s cycle measured from the Unix epoch.
package demo

import (
	"context"
	"math"
	"time"

	"github.com/denis-osochenko/local-llm-bar/internal/gpu"
	"github.com/denis-osochenko/local-llm-bar/internal/llama"
)

const (
	cycle        = 90 * time.Second
	prefillStart = 20 * time.Second // prompt processing begins
	genStart     = 29 * time.Second // generation begins (prefill lasts 9 s)
	busyEnd      = 69 * time.Second // processing stops
	prefillCap   = 9 * time.Second
	prefillStep  = 700 * time.Millisecond
	prefillTok   = 2048 // prompt tokens per prefill step
	genTokPerSec = 48
)

// cyclePos returns the position inside the 90 s cycle, in [0, cycle).
func cyclePos(now func() time.Time) time.Duration {
	p := now().UnixNano() % int64(cycle)
	if p < 0 {
		p += int64(cycle)
	}
	return time.Duration(p)
}

type llamaSource struct{ now func() time.Time }

// NewLlama returns a synthetic llama-server source with one slot (ID 0).
func NewLlama(now func() time.Time) llama.Source { return llamaSource{now: now} }

func (s llamaSource) Slots(context.Context) ([]llama.Slot, error) {
	pos := cyclePos(s.now)
	slot := llama.Slot{
		ID:           0,
		IsProcessing: pos >= prefillStart && pos < busyEnd,
	}
	if slot.IsProcessing {
		slot.PromptProcessed = promptProcessed(pos)
		if pos >= genStart {
			slot.Decoded = decoded(pos)
		}
	}
	return []llama.Slot{slot}, nil
}

func (s llamaSource) Model(context.Context) (string, error) { return "demo-model", nil }

// promptProcessed: 2048 tokens per full 700 ms step since prefillStart, capped at 9 s of steps.
func promptProcessed(pos time.Duration) int64 {
	elapsed := pos - prefillStart
	if elapsed > prefillCap {
		elapsed = prefillCap
	}
	return int64(elapsed/prefillStep) * prefillTok
}

// decoded: whole tokens generated since genStart at 48 tok/s.
func decoded(pos time.Duration) int64 {
	return int64(pos-genStart) * genTokPerSec / int64(time.Second)
}

type gpuSource struct{ now func() time.Time }

// NewGPU returns a synthetic GPU with two fans, following the llama cycle.
func NewGPU(now func() time.Time) gpu.Source { return gpuSource{now: now} }

func (g gpuSource) Name() string  { return "Demo GPU" }
func (g gpuSource) FanCount() int { return 2 }

func (g gpuSource) Read() gpu.Reading {
	load := gpuLoad(cyclePos(g.now))
	temp := 40 + int(math.Round(38*load))
	power := 30 + int(math.Round(390*load))
	return gpu.Reading{
		TempC:  &temp,
		PowerW: &power,
		FanPct: []int{int(math.Round(60 * load)), int(math.Round(65 * load))},
	}
}

// gpuLoad in [0, 1]: ramps 20→30 s up, holds to 69 s, ramps down to 79 s, idle otherwise.
func gpuLoad(pos time.Duration) float64 {
	s := pos.Seconds()
	switch {
	case s < 20 || s >= 79:
		return 0
	case s < 30:
		return (s - 20) / 10
	case s < 69:
		return 1
	default:
		return (79 - s) / 10
	}
}
