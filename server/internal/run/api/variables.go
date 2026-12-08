package api

// Variable is a live Run variable as returned by the HTTP API.
type Variable struct {
	RunID  string `json:"runId"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Value  any    `json:"value"`
	Secret bool   `json:"secret,omitempty"`
}
