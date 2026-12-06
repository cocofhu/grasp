package models

import "time"

const (
	DiagnosticOwnerSolo = "solo"
	DiagnosticOwnerRun  = "run"
)

// DiagnosticSandbox records the owner and lifetime of a sandbox. A
// gateway alias remains routable after the live sandbox row is removed.
type DiagnosticSandbox struct {
	SandboxID        uint       `gorm:"primaryKey;autoIncrement:false" json:"sandboxId"`
	OwnerKind        string     `gorm:"size:16;not null;index:idx_diag_sandbox_owner,priority:1" json:"-"`
	OwnerID          string     `gorm:"size:191;not null;index:idx_diag_sandbox_owner,priority:2" json:"-"`
	GatewayID        string     `gorm:"size:191" json:"gatewayId,omitempty"`
	RunID            string     `gorm:"size:191;index" json:"runId,omitempty"`
	NodeID           string     `gorm:"size:191" json:"nodeId,omitempty"`
	Iteration        int        `json:"iteration,omitempty"`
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

// DiagnosticEventRetention counts committed inserts from both collectors.
// Existing sessions initialize from their retained rows on the next write.
type DiagnosticEventRetention struct {
	OwnerKind  string `gorm:"size:16;primaryKey" json:"-"`
	OwnerID    string `gorm:"size:191;primaryKey" json:"-"`
	EventsSeen int64
}

type DiagnosticEvent struct {
	ID            uint64    `gorm:"primaryKey;autoIncrement;index:idx_diag_events_id,priority:3" json:"id"`
	OwnerKind     string    `gorm:"size:16;not null;index:idx_diag_events_at,priority:1;index:idx_diag_events_id,priority:1" json:"-"`
	OwnerID       string    `gorm:"size:191;not null;index:idx_diag_events_at,priority:2;index:idx_diag_events_id,priority:2" json:"-"`
	At            time.Time `gorm:"index:idx_diag_events_at,priority:3" json:"ts"`
	SandboxID     uint      `gorm:"uniqueIndex:idx_diag_gateway,priority:1" json:"sandboxId,omitempty"`
	GatewayID     *uint64   `gorm:"uniqueIndex:idx_diag_gateway,priority:2" json:"gatewayEventId,omitempty"`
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

// DiagnosticLog stores only scrubbed captures. Payloads are bounded bytes
// owned by the SQL row, so pruning or deleting the row also releases its data.
type DiagnosticLog struct {
	ID         uint64    `gorm:"primaryKey;autoIncrement"`
	OwnerKind  string    `gorm:"size:16;not null;index:idx_diag_log_at,priority:1" json:"-"`
	OwnerID    string    `gorm:"size:191;not null;index:idx_diag_log_at,priority:2" json:"-"`
	At         time.Time `gorm:"index:idx_diag_log_at,priority:3"`
	SandboxID  uint      `gorm:"index:idx_diag_log_kind,priority:1"`
	Source     string    `gorm:"size:32;index:idx_diag_log_kind,priority:2"`
	Stream     string    `gorm:"size:64"`
	FromOffset int64
	ToOffset   int64
	Gap        bool
	Truncated  bool
	Restricted bool
	Data       []byte
}

type DiagnosticStream struct {
	SandboxID uint   `gorm:"primaryKey;autoIncrement:false"`
	Stream    string `gorm:"size:64;primaryKey"`
	Offset    int64
}
