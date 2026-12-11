package sample

type Phase string

const (
	PhaseIdle    Phase = "idle"
	PhaseReading Phase = "reading"
	PhaseWriting Phase = "writing"
)

// Sample is one second of state. nil = source unavailable → JSON null.
type Sample struct {
	T      int64    `json:"t"`       // unix ms
	GenTPS *float64 `json:"gen_tps"` // rounded to 0.1
	PPTPS  *float64 `json:"pp_tps"`  // rounded to 0.1
	Phase  *Phase   `json:"phase"`
	TempC  *int     `json:"temp_c"`
	PowerW *int     `json:"power_w"`
	FanPct []int    `json:"fan_pct"` // nil → null; one entry per fan channel
}

type Info struct {
	Hostname       string  `json:"hostname"`
	GPUName        string  `json:"gpu_name"`
	Model          *string `json:"model"`
	FanCount       int     `json:"fan_count"`
	WarnTemp       int     `json:"warn_temp"`
	HotTemp        int     `json:"hot_temp"`
	HistorySeconds int     `json:"history_seconds"`
}

func Ptr[T any](v T) *T { return &v }
