package gpu

import (
	"errors"
	"testing"
	"time"
)

func ip(v int) *int { return &v }

type brokenSrc struct {
	Fake
	broken bool
}

func (b *brokenSrc) Broken() bool { return b.broken }

func TestRetryingRecovers(t *testing.T) {
	clock := time.Unix(1000, 0)
	now := func() time.Time { return clock }
	calls := 0
	open := func() (Source, error) {
		calls++
		if calls <= 2 {
			return nil, errors.New("no driver")
		}
		return &Fake{GPUName: "RTX", Fans: 2, Next: Reading{TempC: ip(61)}}, nil
	}
	s := Retrying(open, 10*time.Second, now)
	r := s.Read()
	if r.TempC != nil || r.PowerW != nil || r.FanPct != nil || s.Name() != "" || s.FanCount() != 0 {
		t.Fatalf("expected empty while closed: %+v", r)
	}
	clock = clock.Add(11 * time.Second)
	if r := s.Read(); r.TempC != nil {
		t.Fatalf("second open still fails: %+v", r)
	}
	clock = clock.Add(11 * time.Second)
	r = s.Read()
	if r.TempC == nil || *r.TempC != 61 {
		t.Fatalf("want temp 61, got %+v", r)
	}
	if s.Name() != "RTX" || s.FanCount() != 2 {
		t.Fatalf("name/fans: %q %d", s.Name(), s.FanCount())
	}
}

func TestRetryingRateLimited(t *testing.T) {
	clock := time.Unix(1000, 0)
	calls := 0
	open := func() (Source, error) { calls++; return nil, errors.New("x") }
	s := Retrying(open, 10*time.Second, func() time.Time { return clock })
	for i := 0; i < 5; i++ {
		s.Read()
		s.Name()
		s.FanCount()
		clock = clock.Add(time.Second)
	}
	if calls != 1 {
		t.Fatalf("want 1 open in 5s, got %d", calls)
	}
	clock = clock.Add(10 * time.Second)
	s.Read()
	if calls != 2 {
		t.Fatalf("want 2 opens, got %d", calls)
	}
}

func TestRetryingReopensBroken(t *testing.T) {
	clock := time.Unix(1000, 0)
	var first *brokenSrc
	calls := 0
	open := func() (Source, error) {
		calls++
		b := &brokenSrc{Fake: Fake{GPUName: "g", Next: Reading{TempC: ip(50 + calls)}}}
		if calls == 1 {
			first = b
		}
		return b, nil
	}
	s := Retrying(open, 10*time.Second, func() time.Time { return clock })
	if r := s.Read(); *r.TempC != 51 {
		t.Fatalf("got %+v", r)
	}
	first.broken = true
	clock = clock.Add(11 * time.Second)
	r := s.Read()
	if calls != 2 || r.TempC == nil || *r.TempC != 52 {
		t.Fatalf("calls=%d r=%+v", calls, r)
	}
}
