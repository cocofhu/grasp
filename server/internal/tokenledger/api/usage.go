// Package api defines the token ledger's recording and query contracts.
package api

import "time"

// Source is the owner of a measured operation.
//
//grasp:enum
type Source string

const (
	SourceWorkflow Source = "workflow"
	SourceSolo     Source = "solo"
)

// Phase classifies when an operation ran.
//
//grasp:enum
type Phase string

const (
	PhaseUnset       Phase = ""
	PhaseProduction  Phase = "production"
	PhaseInteractive Phase = "interactive"
	PhaseChat        Phase = "chat"
)

// Status describes the outcome of a measured operation.
//
//grasp:enum
type Status string

const (
	StatusUnset     Status = ""
	StatusOK        Status = "ok"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

// ModelSource describes how usage was attributed to a model.
//
//grasp:enum
type ModelSource string

const (
	ModelSourceUnset    ModelSource = ""
	ModelSourceUpstream ModelSource = "upstream"
	ModelSourceBridge   ModelSource = "via ACP_BRIDGE_MODEL"
	ModelSourceUnknown  ModelSource = "unknown"
)

// Usage contains the four token counters for a measurement.
type Usage struct {
	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
	LedgerRecorded   bool  `json:"-"`
}

// ModelUsage contains one model bucket and its attribution.
type ModelUsage struct {
	InputTokens      int64       `json:"inputTokens"`
	OutputTokens     int64       `json:"outputTokens"`
	CacheReadTokens  int64       `json:"cacheReadTokens"`
	CacheWriteTokens int64       `json:"cacheWriteTokens"`
	Source           ModelSource `json:"source,omitempty"`
	Filled           bool        `json:"filled,omitempty"`
}

// Entry is the token delta for one operation. A nil Usage denotes an
// unavailable flattened measurement. A non-nil zero Usage is a measured zero.
type Entry struct {
	ID           string
	Partial      bool
	At           time.Time
	Source       Source
	Phase        Phase
	Status       Status
	WorkflowID   string
	WorkflowName string
	RunID        string
	RunTitle     string
	NodeID       string
	NodeType     string
	ThreadID     string
	SandboxID    uint
	Usage        *Usage
	ByModel      map[string]ModelUsage
}

// Event is the recorded usage of one model for an operation.
type Event struct {
	ID           uint        `json:"id"`
	ReportID     string      `json:"-"`
	CreatedAt    time.Time   `json:"createdAt"`
	Source       Source      `json:"source"`
	Phase        Phase       `json:"phase,omitempty"`
	Status       Status      `json:"status"`
	WorkflowID   string      `json:"workflowId,omitempty"`
	WorkflowName string      `json:"workflowName,omitempty"`
	RunID        string      `json:"runId,omitempty"`
	RunTitle     string      `json:"runTitle,omitempty"`
	NodeID       string      `json:"nodeId,omitempty"`
	NodeType     string      `json:"nodeType,omitempty"`
	ThreadID     string      `json:"threadId,omitempty"`
	SandboxID    uint        `json:"sandboxId,omitempty"`
	ModelKey     string      `json:"modelKey"`
	ModelSource  ModelSource `json:"modelSource,omitempty"`
	ModelFilled  bool        `json:"modelFilled,omitempty"`

	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
}

func (e Event) Total() int64 {
	return e.InputTokens + e.OutputTokens + e.CacheReadTokens + e.CacheWriteTokens
}
