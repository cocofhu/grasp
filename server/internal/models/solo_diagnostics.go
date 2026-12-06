package models

import (
	"encoding/json"
	"time"
)

// SoloDiagnosticTurn augments the saved ACP replay with observed timestamps
// and a bounded tail. Optional text was scrubbed using the values installed
// during the turn. A missing detail is expected for older turns.
type SoloDiagnosticTurn struct {
	StartedAt     time.Time               `json:"startedAt"`
	OffsetsMS     []int64                 `json:"offsetsMs,omitempty"`
	Received      int                     `json:"received"`
	Tail          []DiagnosticFrame       `json:"tail,omitempty"`
	Input         string                  `json:"input,omitempty"`
	Reply         string                  `json:"reply,omitempty"`
	Details       map[int]json.RawMessage `json:"details,omitempty"`
	ContentReady  bool                    `json:"contentReady,omitempty"`
	ContentCapped bool                    `json:"contentCapped,omitempty"`
}

// DiagnosticFrame is the allowlisted view of a bridge frame. Free-form
// errors and tool titles are never diagnostic fields.
type DiagnosticFrame struct {
	At       time.Time `json:"ts"`
	TimeKind string    `json:"tsKind"`
	Index    int       `json:"seq"`
	Kind     string    `json:"kind"`
	OpID     string    `json:"opId,omitempty"`
	ToolID   string    `json:"toolCallId,omitempty"`
	Status   string    `json:"status,omitempty"`
}
