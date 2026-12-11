package menubar

import (
	"strings"
	"testing"

	"github.com/denis-osochenko/local-llm-bar/internal/sample"
)

const (
	testHost = "192.168.100.15:8090"
	tailFmt  = " | sfcolor1=#8e8e93 sfcolor2=%s sfcolor3=#8e8e93 sfcolor4=#8e8e93 webview=true href=http://%s/?popover=1 webvieww=520 webviewh=620"
)

var testCfg = Config{WarnTemp: 75, HotTemp: 83}

func f64(v float64) *float64 { return &v }

func tail(color, host string) string {
	return strings.Replace(strings.Replace(tailFmt, "%s", color, 1), "%s", host, 1)
}

func TestLine(t *testing.T) {
	const grey = "#8e8e93"
	writing := sample.PhaseWriting
	reading := sample.PhaseReading
	idle := sample.PhaseIdle

	tests := []struct {
		name   string
		s      sample.Sample
		host   string
		want   string // full line, when set
		prefix string // checked when want is empty
		subs   []string
	}{
		{
			name: "writing full",
			s: sample.Sample{
				GenTPS: f64(47.6), PPTPS: f64(0), Phase: &writing,
				TempC: sample.Ptr(61), PowerW: sample.Ptr(362), FanPct: []int{62, 64},
			},
			host: testHost,
			want: ":gauge.with.needle: 48 :thermometer.medium: 61° :bolt.fill: 362 :fan.fill: 64%" + tail(grey, testHost),
		},
		{
			name: "reading uses prompt rate",
			s: sample.Sample{
				GenTPS: f64(0), PPTPS: f64(2926), Phase: &reading,
				TempC: sample.Ptr(61), PowerW: sample.Ptr(362), FanPct: []int{62, 64},
			},
			host:   testHost,
			prefix: ":doc.text: 2.9k :thermometer.medium:",
		},
		{
			name: "idle",
			s: sample.Sample{
				GenTPS: f64(0), PPTPS: f64(0), Phase: &idle,
				TempC: sample.Ptr(61), PowerW: sample.Ptr(362), FanPct: []int{62, 64},
			},
			host:   testHost,
			prefix: ":gauge.with.needle: 0 :thermometer.medium:",
		},
		{
			name: "llama unavailable",
			s: sample.Sample{
				TempC: sample.Ptr(61), PowerW: sample.Ptr(362), FanPct: []int{62, 64},
			},
			host:   testHost,
			prefix: ":gauge.with.needle: — :thermometer.medium:",
		},
		{
			name: "nil rate under writing phase",
			s: sample.Sample{
				Phase: &writing, TempC: sample.Ptr(61), PowerW: sample.Ptr(362), FanPct: []int{64},
			},
			host:   testHost,
			prefix: ":gauge.with.needle: — :thermometer.medium:",
		},
		{
			name: "temp 74 is grey",
			s:    sample.Sample{TempC: sample.Ptr(74)},
			host: testHost,
			subs: []string{"sfcolor2=#8e8e93"},
		},
		{
			name: "temp 75 is orange",
			s:    sample.Sample{TempC: sample.Ptr(75)},
			host: testHost,
			subs: []string{"sfcolor2=#ff9f0a"},
		},
		{
			name: "temp 82 is orange",
			s:    sample.Sample{TempC: sample.Ptr(82)},
			host: testHost,
			subs: []string{"sfcolor2=#ff9f0a"},
		},
		{
			name: "temp 83 is red",
			s:    sample.Sample{TempC: sample.Ptr(83)},
			host: testHost,
			subs: []string{"sfcolor2=#ff453a"},
		},
		{
			name: "GPU all nil",
			s:    sample.Sample{},
			host: testHost,
			want: ":gauge.with.needle: — :thermometer.medium: — :bolt.fill: — :fan.fill: —" + tail(grey, testHost),
		},
		{
			name: "empty fans",
			s:    sample.Sample{TempC: sample.Ptr(61), FanPct: []int{}},
			host: testHost,
			subs: []string{":fan.fill: —"},
		},
		{
			name: "zero fans",
			s:    sample.Sample{FanPct: []int{0, 0}},
			host: testHost,
			subs: []string{":fan.fill: 0%"},
		},
		{
			name: "zero sample",
			s:    sample.Sample{},
			host: testHost,
			want: ":gauge.with.needle: — :thermometer.medium: — :bolt.fill: — :fan.fill: —" + tail(grey, testHost),
		},
		{
			name: "ipv6 host",
			s:    sample.Sample{},
			host: "[fd00::15]:8090",
			subs: []string{"href=http://[fd00::15]:8090/?popover=1 "},
		},
		{
			name: "hostname",
			s:    sample.Sample{},
			host: "ubuntu-server:8090",
			subs: []string{"href=http://ubuntu-server:8090/?popover=1 "},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Line(tc.s, tc.host, testCfg)
			if strings.Contains(got, "\n") {
				t.Fatalf("line contains newline: %q", got)
			}
			if tc.want != "" && got != tc.want {
				t.Fatalf("\n got: %q\nwant: %q", got, tc.want)
			}
			if tc.prefix != "" && !strings.HasPrefix(got, tc.prefix) {
				t.Fatalf("got %q, want prefix %q", got, tc.prefix)
			}
			for _, sub := range tc.subs {
				if !strings.Contains(got, sub) {
					t.Fatalf("got %q, want substring %q", got, sub)
				}
			}
		})
	}
}

func TestRate(t *testing.T) {
	tests := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{47.4, "47"},
		{47.5, "48"},
		{999.4, "999"},
		{999.6, "1.0k"},
		{2926, "2.9k"},
		{2950, "3.0k"},
		{12345, "12.3k"},
	}
	for _, tc := range tests {
		if got := Rate(tc.in); got != tc.want {
			t.Errorf("Rate(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
