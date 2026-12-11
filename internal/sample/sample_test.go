package sample

import (
	"encoding/json"
	"testing"
)

func TestSampleJSONNulls(t *testing.T) {
	b, err := json.Marshal(Sample{T: 1})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := `{"t":1,"gen_tps":null,"pp_tps":null,"phase":null,"temp_c":null,"power_w":null,"fan_pct":null}`
	if got := string(b); got != want {
		t.Errorf("nulls JSON mismatch:\n got: %s\nwant: %s", got, want)
	}
}

func TestSampleJSONValues(t *testing.T) {
	b, err := json.Marshal(Sample{
		T:      2,
		GenTPS: Ptr(48.2),
		PPTPS:  Ptr(0.0),
		Phase:  Ptr(PhaseWriting),
		TempC:  Ptr(61),
		PowerW: Ptr(362),
		FanPct: []int{62, 64},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := `{"t":2,"gen_tps":48.2,"pp_tps":0,"phase":"writing","temp_c":61,"power_w":362,"fan_pct":[62,64]}`
	if got := string(b); got != want {
		t.Errorf("values JSON mismatch:\n got: %s\nwant: %s", got, want)
	}
}
