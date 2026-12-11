//go:build linux && cgo

package gpu

import "testing"

func TestNVMLReadsCard(t *testing.T) {
	s, err := OpenNVML(0)
	if err != nil {
		t.Skipf("NVML unavailable: %v", err)
	}
	r := s.Read()
	if r.TempC == nil || *r.TempC < 1 || *r.TempC > 120 {
		t.Fatalf("temp: %v", r.TempC)
	}
	if r.PowerW == nil || *r.PowerW <= 0 {
		t.Fatalf("power: %v", r.PowerW)
	}
	if len(r.FanPct) != s.FanCount() {
		t.Fatalf("fans %d != %d", len(r.FanPct), s.FanCount())
	}
	for _, f := range r.FanPct {
		if f < 0 || f > 100 {
			t.Fatalf("fan %d", f)
		}
	}
	if s.Name() == "" {
		t.Fatal("empty name")
	}
	t.Logf("name=%s temp=%d power=%d fans=%v", s.Name(), *r.TempC, *r.PowerW, r.FanPct)
}
