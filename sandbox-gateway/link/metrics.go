package link

// MetricSample carries one instance-local measurement. Missing keys indicate
// unobservable values and must not be interpreted as zero.
type MetricSample struct {
	Version  int                `json:"version"`
	Boot     string             `json:"boot"`
	Sequence int64              `json:"sequence"`
	At       int64              `json:"at"`
	Millis   int64              `json:"millis"`
	Values   map[string]float64 `json:"values"`
}
