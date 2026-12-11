package gpu

// Reading: nil field = that value couldn't be read.
type Reading struct {
	TempC  *int
	PowerW *int
	FanPct []int
}

type Source interface {
	Name() string  // "" if unknown
	FanCount() int // 0 if unknown
	Read() Reading // never blocks > ~100 ms; all-nil on failure
}
