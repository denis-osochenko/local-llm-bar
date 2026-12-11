// Package rate turns polled llama-server slot counters into smoothed token
// rates (generation and prompt reading) and a phase.
package rate

import (
	"math"
	"time"

	"github.com/denis-osochenko/local-llm-bar/internal/llama"
	"github.com/denis-osochenko/local-llm-bar/internal/sample"
)

const DefaultWindow = 5 * time.Second

type point struct {
	at    time.Time
	total int64
	delta int64
}

// series is a running total of tokens plus its change points: the instants
// at which the total grew. Counters advance in batches, so rates are taken
// between change points rather than per poll.
type series struct {
	total  int64
	points []point
}

func (s *series) add(at time.Time, delta int64) {
	if delta <= 0 {
		return
	}
	s.total += delta
	s.points = append(s.points, point{at, s.total, delta})
}

// prune keeps the points within window of at, plus the newest older one (the
// anchor), unless the anchor is more than a window before its successor: then
// it belongs to an earlier burst and would dilute the rate of the new one.
func (s *series) prune(at time.Time, window time.Duration) {
	cut := at.Add(-window)
	i := 0
	for i+1 < len(s.points) && !s.points[i+1].at.After(cut) {
		i++
	}
	if i > 0 {
		s.points = append(s.points[:0], s.points[i:]...)
	}
	for len(s.points) > 1 && s.points[1].at.Sub(s.points[0].at) > window {
		s.points = append(s.points[:0], s.points[1:]...)
	}
}

// rate is tokens/s between the oldest and newest retained change points;
// 0 with fewer than two points or when nothing grew within the window.
func (s *series) rate(at time.Time, window time.Duration) float64 {
	n := len(s.points)
	if n < 2 || !s.points[n-1].at.After(at.Add(-window)) {
		return 0
	}
	first, last := s.points[0], s.points[n-1]
	dt := last.at.Sub(first.at).Seconds()
	if dt <= 0 {
		return 0
	}
	return math.Max(0, float64(last.total-first.total)/dt)
}

// singleRate covers a prompt that grew the counter once: its growth over the
// time since the run started. 0 when that is unknown or older than window.
func (s *series) singleRate(start, at time.Time, window time.Duration) float64 {
	if len(s.points) != 1 || start.IsZero() {
		return 0
	}
	p := s.points[0]
	dt := p.at.Sub(start)
	if dt <= 0 || dt > window || !p.at.After(at.Add(-window)) {
		return 0
	}
	return float64(p.delta) / dt.Seconds()
}

type counters struct{ pp, gen int64 }

// Estimator is not safe for concurrent use: one collector goroutine owns it
// and calls Observe, Result and Reset.
type Estimator struct {
	window time.Duration
	last   map[int]counters
	gen    series
	pp     series

	// start of the current processing run: the first poll with a processing
	// slot after none was, or after a counter drop (a new request)
	runStart       time.Time
	prevProcessing bool

	// since the previous Result
	genGrew, ppGrew, processing bool
	lastActive                  sample.Phase // "" = none yet
}

func New(window time.Duration) *Estimator {
	return &Estimator{window: window, last: map[int]counters{}}
}

// delta is new-old, or new when the counter dropped (a new request).
func delta(old, cur int64) int64 {
	if cur < old {
		return cur
	}
	return cur - old
}

// Observe records one /slots poll (~every 250 ms). A slot seen for the first
// time only sets a baseline.
func (e *Estimator) Observe(at time.Time, slots []llama.Slot) {
	var dGen, dPP int64
	var anyProcessing, dropped bool
	for _, s := range slots {
		cur := counters{pp: s.PromptProcessed, gen: s.Decoded}
		if old, ok := e.last[s.ID]; ok {
			dropped = dropped || cur.gen < old.gen || cur.pp < old.pp
			dGen += delta(old.gen, cur.gen)
			dPP += delta(old.pp, cur.pp)
		}
		e.last[s.ID] = cur
		if s.IsProcessing {
			e.processing = true
			anyProcessing = true
		}
	}
	if anyProcessing && (!e.prevProcessing || dropped) {
		e.runStart = at
		// a new request: the previous one's change points are no anchor
		e.gen.points, e.pp.points = e.gen.points[:0], e.pp.points[:0]
	}
	e.prevProcessing = anyProcessing
	if dGen > 0 {
		e.genGrew = true
		e.gen.add(at, dGen)
	}
	if dPP > 0 {
		e.ppGrew = true
		e.pp.add(at, dPP)
	}
	e.gen.prune(at, e.window)
	e.pp.prune(at, e.window)
}

// Result returns the rates (tokens/s, rounded to 0.1) and the phase for the
// observations since the previous Result. Call it once per second.
func (e *Estimator) Result(at time.Time) (gen, pp float64, phase sample.Phase) {
	switch {
	case e.genGrew:
		phase = sample.PhaseWriting
	case e.ppGrew:
		phase = sample.PhaseReading
	case e.processing && e.lastActive != "":
		phase = e.lastActive
	case e.processing:
		phase = sample.PhaseReading
	default:
		phase = sample.PhaseIdle
	}
	genGrew, ppGrew := e.genGrew, e.ppGrew
	e.genGrew, e.ppGrew, e.processing = false, false, false

	if phase == sample.PhaseIdle {
		// don't average the next request across the gap
		e.gen.points, e.pp.points = e.gen.points[:0], e.pp.points[:0]
		e.lastActive = ""
		return 0, 0, phase
	}
	e.lastActive = phase
	e.gen.prune(at, e.window)
	e.pp.prune(at, e.window)
	gen, pp = e.gen.rate(at, e.window), e.pp.rate(at, e.window)
	if pp == 0 && ppGrew {
		pp = e.pp.singleRate(e.runStart, at, e.window)
	}
	// the inactive phase's rate must not linger for the whole window
	if phase == sample.PhaseWriting && !ppGrew {
		pp = 0
	}
	if phase == sample.PhaseReading && !genGrew {
		gen = 0
	}
	return round1(gen), round1(pp), phase
}

// Reset forgets everything (llama-server went unavailable).
func (e *Estimator) Reset() {
	*e = *New(e.window)
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
