// Package menubar formats a sample as one SwiftBar plugin line.
package menubar

import (
	"fmt"
	"math"
	"strconv"

	"github.com/denis-osochenko/local-llm-bar/internal/sample"
)

const (
	dash      = "—"
	colorGrey = "#8e8e93"
	colorWarn = "#ff9f0a"
	colorHot  = "#ff453a"
)

// Config holds the GPU temperature thresholds (°C) for the temp colour.
type Config struct{ WarnTemp, HotTemp int }

// Line returns one SwiftBar line (no trailing newline) for s.
func Line(s sample.Sample, host string, cfg Config) string {
	icon, rate := rateField(s)
	return fmt.Sprintf(
		"%s %s :thermometer.medium: %s :bolt.fill: %s :fan.fill: %s"+
			" | sfcolor1=%s sfcolor2=%s sfcolor3=%s sfcolor4=%s webview=true href=http://%s/?popover=1 webvieww=520 webviewh=620",
		icon, rate,
		tempField(s.TempC), powerField(s.PowerW), fanField(s.FanPct),
		colorGrey, tempColor(s.TempC, cfg), colorGrey, colorGrey, host,
	)
}

// Rate formats tokens/s: integer below 1000, else one decimal with "k".
// Rounding is half away from zero.
func Rate(v float64) string {
	r := math.Round(v)
	if r < 1000 {
		return strconv.FormatInt(int64(r), 10)
	}
	k := int64(math.Round(r / 100)) // tenths of a thousand
	return fmt.Sprintf("%d.%dk", k/10, k%10)
}

func rateField(s sample.Sample) (icon, rate string) {
	const writingIcon = ":gauge.with.needle:"
	if s.Phase == nil {
		return writingIcon, dash
	}
	switch *s.Phase {
	case sample.PhaseWriting:
		return writingIcon, optRate(s.GenTPS)
	case sample.PhaseReading:
		return ":doc.text:", optRate(s.PPTPS)
	case sample.PhaseIdle:
		return writingIcon, "0"
	default:
		return writingIcon, dash
	}
}

func optRate(v *float64) string {
	if v == nil {
		return dash
	}
	return Rate(*v)
}

func tempField(t *int) string {
	if t == nil {
		return dash
	}
	return fmt.Sprintf("%d°", *t)
}

func powerField(w *int) string {
	if w == nil {
		return dash
	}
	return strconv.Itoa(*w)
}

func fanField(fans []int) string {
	if len(fans) == 0 {
		return dash
	}
	top := fans[0]
	for _, f := range fans[1:] {
		if f > top {
			top = f
		}
	}
	return fmt.Sprintf("%d%%", top)
}

func tempColor(t *int, cfg Config) string {
	switch {
	case t == nil:
		return colorGrey
	case *t >= cfg.HotTemp:
		return colorHot
	case *t >= cfg.WarnTemp:
		return colorWarn
	default:
		return colorGrey
	}
}
