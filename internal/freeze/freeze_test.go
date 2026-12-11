package freeze

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// fakeClock is a settable clock for tests.
type fakeClock struct {
	t time.Time
}

func (c *fakeClock) now() time.Time { return c.t }

// seq returns a fresh func that yields the given values in order.
func seq(vals ...string) func() string {
	i := 0
	return func() string {
		v := vals[i]
		i++
		return v
	}
}

func TestNoPopoverAlwaysFresh(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	f := New(DefaultHold, c.now)
	fresh := seq("a", "b")
	if got := f.Line("h", fresh); got != "a" {
		t.Fatalf("first Line = %q, want %q", got, "a")
	}
	if got := f.Line("h", fresh); got != "b" {
		t.Fatalf("second Line = %q, want %q", got, "b")
	}
}

func TestFrozenWhilePolled(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	f := New(DefaultHold, c.now)
	if got := f.Line("h", seq("a")); got != "a" {
		t.Fatalf("Line = %q, want %q", got, "a")
	}
	f.PopoverSeen() // t0
	c.t = c.t.Add(4900 * time.Millisecond)
	called := false
	got := f.Line("h", func() string { called = true; return "b" })
	if got != "a" {
		t.Fatalf("frozen Line = %q, want %q", got, "a")
	}
	if called {
		t.Fatalf("fresh called while frozen")
	}
}

func TestUnfreezesAfterHold(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	f := New(DefaultHold, c.now)
	f.Line("h", seq("a"))
	f.PopoverSeen() // t0
	c.t = c.t.Add(5 * time.Second)
	if got := f.Line("h", seq("b")); got != "b" {
		t.Fatalf("Line at hold = %q, want %q", got, "b")
	}
}

func TestPollsKeepItFrozen(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	f := New(DefaultHold, c.now)
	f.Line("h", seq("a"))
	f.PopoverSeen() // t0
	c.t = c.t.Add(2 * time.Second)
	f.PopoverSeen() // t0+2
	c.t = c.t.Add(2 * time.Second)
	f.PopoverSeen()                // t0+4
	c.t = c.t.Add(4 * time.Second) // t0+8
	if got := f.Line("h", seq("b")); got != "a" {
		t.Fatalf("Line at t0+8 = %q, want %q (frozen)", got, "a")
	}
	c.t = c.t.Add(1 * time.Second) // t0+9
	if got := f.Line("h", seq("b")); got != "b" {
		t.Fatalf("Line at t0+9 = %q, want %q (fresh)", got, "b")
	}
}

func TestPopoverBeforeFirstLine(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	f := New(DefaultHold, c.now)
	f.PopoverSeen()
	if got := f.Line("h", seq("a")); got != "a" {
		t.Fatalf("first Line after PopoverSeen = %q, want %q", got, "a")
	}
	if got := f.Line("h", seq("b")); got != "a" {
		t.Fatalf("second Line within hold = %q, want %q", got, "a")
	}
}

func TestConcurrent(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	f := New(DefaultHold, c.now)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				f.PopoverSeen()
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_ = f.Line("h", func() string { return "x" })
			}
		}()
	}
	wg.Wait()
}

func TestKeysAreIndependent(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	f := New(DefaultHold, c.now)
	f.Line("a", seq("A1"))
	f.PopoverSeen()
	if got := f.Line("b", seq("B1")); got != "B1" {
		t.Fatalf("other key during hold = %q, want its own fresh line", got)
	}
	if got := f.Line("a", seq("A2")); got != "A1" {
		t.Fatalf("same key during hold = %q, want A1", got)
	}
	if got := f.Line("b", seq("B2")); got != "B1" {
		t.Fatalf("other key frozen = %q, want B1", got)
	}
}

func TestKeyCacheBounded(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	f := New(DefaultHold, c.now)
	for i := 0; i < 100; i++ {
		f.Line(fmt.Sprint("k", i), seq("x"))
	}
	if len(f.lines) > maxKeys || len(f.order) > maxKeys {
		t.Fatalf("lines=%d order=%d, want <= %d", len(f.lines), len(f.order), maxKeys)
	}
	// the oldest was evicted: with a popover active it gets a fresh line again
	f.PopoverSeen()
	if got := f.Line("k0", seq("new")); got != "new" {
		t.Fatalf("evicted key = %q, want fresh", got)
	}
}
