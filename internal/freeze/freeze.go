// Package freeze keeps the SwiftBar menu bar line byte-identical while a
// popover page is polling, so SwiftBar does not redraw the open popover.
package freeze

import (
	"sync"
	"time"
)

// DefaultHold is how long the last line stays frozen after the most recent
// popover poll.
const DefaultHold = 5 * time.Second

// Freezer returns the previous menu bar line while a popover is polling.
// The zero value is not usable; create one with New.
type Freezer struct {
	hold time.Duration
	now  func() time.Time

	mu       sync.Mutex
	lastSeen time.Time         // zero until PopoverSeen is first called
	lines    map[string]string // last line per key (the client's Host)
	order    []string          // keys, oldest first
}

// maxKeys bounds the per-key cache: Host is client controlled.
const maxKeys = 8

// New returns a Freezer that holds the line for hold after each PopoverSeen.
// now supplies the current time.
func New(hold time.Duration, now func() time.Time) *Freezer {
	return &Freezer{hold: hold, now: now, lines: map[string]string{}}
}

// PopoverSeen records a popover poll. Call it on every /api/history?popover=1.
func (f *Freezer) PopoverSeen() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastSeen = f.now()
}

// Line returns the key's previous line byte-for-byte while a popover poll
// happened less than hold ago. Otherwise (or if the key has no line yet) it
// calls fresh, stores the result and returns it. The key is the line's
// audience (the request Host, which the line embeds), so one client never
// receives another's line. At most maxKeys keys are kept, oldest evicted.
func (f *Freezer) Line(key string, fresh func() string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	line, have := f.lines[key]
	// A zero lastSeen gives now.Sub(lastSeen) saturated to the maximum
	// Duration, so it never counts as frozen.
	if have && f.now().Sub(f.lastSeen) < f.hold {
		return line
	}
	line = fresh()
	if !have {
		if len(f.order) >= maxKeys {
			delete(f.lines, f.order[0])
			f.order = append(f.order[:0], f.order[1:]...)
		}
		f.order = append(f.order, key)
	}
	f.lines[key] = line
	return line
}
