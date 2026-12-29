package api

// Statistic preserves duration weighting and the original instant of a peak.
type Statistic struct {
	Average  float64 `json:"avg"`
	Min      float64 `json:"min"`
	Peak     float64 `json:"peak"`
	PeakAt   int64   `json:"peakAt"`
	Last     float64 `json:"last"`
	LastAt   int64   `json:"lastAt"`
	Duration int64   `json:"duration"`
	Count    int64   `json:"count"`
}

type MetricPoint struct {
	At     int64                `json:"at"`
	Values map[string]Statistic `json:"values"`
}

type MetricsWindow struct {
	From    int64                `json:"from"`
	To      int64                `json:"to"`
	Step    int64                `json:"step"`
	Points  []MetricPoint        `json:"points"`
	Summary map[string]Statistic `json:"summary"`
}
