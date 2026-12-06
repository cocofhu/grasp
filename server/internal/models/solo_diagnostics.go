package models

import (
	"encoding/json"
	"time"
)

// SoloDiagnosticSandbox is the durable ownership link for a Solo sandbox. A
// gateway alias remains routable after the live sandbox row is removed.
type SoloDiagnosticSandbox struct {
	SandboxID        uint       `gorm:"primaryKey;autoIncrement:false" json:"sandboxId"`
	SessionID        string     `gorm:"size:191;index" json:"sessionId"`
	GatewayID        string     `gorm:"size:191" json:"gatewayId,omitempty"`
	RunID            string     `gorm:"size:191;index" json:"runId,omitempty"`
	OpenedAt         time.Time  `json:"openedAt"`
	EndedAt          *time.Time `json:"endedAt,omitempty"`
	GatewayCursor    uint64     `json:"-"`
	GatewayPruned    uint64     `json:"gatewayPrunedThrough,omitempty"`
	GatewayState     string     `gorm:"size:32" json:"gatewayState,omitempty"`
	ProviderInstance string     `gorm:"size:191" json:"providerInstance,omitempty"`
	LastGatewayAt    *time.Time `json:"lastGatewayReadAt,omitempty"`
	RuntimeState     string     `gorm:"size:32" json:"runtimeState,omitempty"`
	LastRuntimeAt    *time.Time `json:"lastRuntimeReadAt,omitempty"`
	UnavailableAt    *time.Time `json:"unavailableAt,omitempty"`
	RuntimePruned    int64      `json:"runtimePrunedBytes,omitempty"`
	ContainerPruned  int64      `json:"containerPrunedBytes,omitempty"`
	Attribution      string     `gorm:"-" json:"attribution"`
}

// SoloDiagnosticEventRetention counts committed inserts from both collectors.
// Existing sessions initialize from their retained rows on the next write.
type SoloDiagnosticEventRetention struct {
	SessionID  string `gorm:"size:191;primaryKey"`
	EventsSeen int64
}

type SoloDiagnosticEvent struct {
	ID            uint64    `gorm:"primaryKey;autoIncrement;index:idx_solo_diag_events_id,priority:2" json:"id"`
	SessionID     string    `gorm:"size:191;index:idx_solo_diag_events_at,priority:1;index:idx_solo_diag_events_id,priority:1" json:"sessionId"`
	At            time.Time `gorm:"index:idx_solo_diag_events_at,priority:2" json:"ts"`
	SandboxID     uint      `gorm:"uniqueIndex:idx_solo_diag_gateway,priority:1" json:"sandboxId,omitempty"`
	GatewayID     *uint64   `gorm:"uniqueIndex:idx_solo_diag_gateway,priority:2" json:"gatewayEventId,omitempty"`
	Source        string    `gorm:"size:32" json:"source"`
	Kind          string    `gorm:"size:80" json:"kind"`
	Level         string    `gorm:"size:12" json:"level,omitempty"`
	Tool          string    `gorm:"size:80" json:"tool,omitempty"`
	TurnID        string    `gorm:"size:191" json:"turnId,omitempty"`
	OpID          string    `gorm:"size:191" json:"opId,omitempty"`
	RequestID     string    `gorm:"size:64" json:"requestId,omitempty"`
	Instance      string    `gorm:"size:191" json:"providerInstance,omitempty"`
	PriorInstance string    `gorm:"size:191" json:"previousProviderInstance,omitempty"`
	Status        string    `gorm:"size:32" json:"status,omitempty"`
	Previous      string    `gorm:"size:32" json:"previous,omitempty"`
	Count         int64     `json:"count,omitempty"`
	Detail        []byte    `json:"-"`
}

// SoloDiagnosticLog stores only scrubbed captures. Payloads are bounded bytes
// owned by the SQL row, so pruning or deleting the row also releases its data.
type SoloDiagnosticLog struct {
	ID         uint64    `gorm:"primaryKey;autoIncrement"`
	SessionID  string    `gorm:"size:191;index:idx_solo_diag_log_at,priority:1"`
	At         time.Time `gorm:"index:idx_solo_diag_log_at,priority:2"`
	SandboxID  uint      `gorm:"index:idx_solo_diag_log_kind,priority:1"`
	Source     string    `gorm:"size:32;index:idx_solo_diag_log_kind,priority:2"`
	Stream     string    `gorm:"size:64"`
	FromOffset int64
	ToOffset   int64
	Gap        bool
	Truncated  bool
	Restricted bool
	Data       []byte
}

type SoloDiagnosticStream struct {
	SandboxID uint   `gorm:"primaryKey;autoIncrement:false"`
	Stream    string `gorm:"size:64;primaryKey"`
	Offset    int64
}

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
