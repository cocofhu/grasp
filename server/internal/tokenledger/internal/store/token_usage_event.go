package store

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

// TokenUsageEvent is one append-only token-consumption ledger row. Every LLM
// usage report (workflow node save/flush, Solo) writes one row
// per model bucket, so analytics can GROUP BY any dimension without joining
// through mutable workflow rows. Name fields are snapshots taken at
// write time and survive workflow deletion.
type TokenUsageEvent struct {
	ID           uint                         `gorm:"primaryKey" json:"id"`
	ReportID     string                       `gorm:"index;size:64" json:"-"`
	CreatedAt    time.Time                    `gorm:"index" json:"createdAt"`
	Source       models.TokenLedgerSource     `gorm:"index;size:16" json:"source"`
	Phase        models.TokenLedgerPhase      `gorm:"size:32" json:"phase,omitempty"`
	Status       models.TokenLedgerStatus     `gorm:"index;size:16" json:"status"`
	WorkflowID   string                       `gorm:"index" json:"workflowId,omitempty"`
	WorkflowName string                       `json:"workflowName,omitempty"`
	RunID        string                       `gorm:"index" json:"runId,omitempty"`
	RunTitle     string                       `json:"runTitle,omitempty"`
	NodeID       string                       `json:"nodeId,omitempty"`
	NodeType     string                       `gorm:"size:64" json:"nodeType,omitempty"`
	ThreadID     string                       `gorm:"index" json:"threadId,omitempty"`
	SandboxID    uint                         `json:"sandboxId,omitempty"`
	ModelKey     string                       `gorm:"index" json:"modelKey"`
	ModelSource  models.ModelTokenUsageSource `gorm:"size:32" json:"modelSource,omitempty"`
	ModelFilled  bool                         `json:"modelFilled,omitempty"`

	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
}

// TableName fixes the persisted event table name.
func (TokenUsageEvent) TableName() string { return "token_usage_events" }

// TokenUsageReport receipts identify actual model turns independently of model
// buckets. A receipt without reported usage tracks an unavailable measurement,
// rather than inventing a zero-token event. Receipt and buckets commit together.
type TokenUsageReport struct {
	// Committed distinguishes a new transactional receipt from an existing
	// one even when a driver counts matched rows on ON CONFLICT/duplicate key.
	Committed  bool                     `gorm:"not null;default:false" json:"-"`
	ID         string                   `gorm:"primaryKey;size:64" json:"id"`
	CreatedAt  time.Time                `gorm:"index" json:"createdAt"`
	Source     models.TokenLedgerSource `gorm:"index;size:16" json:"source"`
	Phase      models.TokenLedgerPhase  `gorm:"size:32" json:"phase"`
	Status     models.TokenLedgerStatus `gorm:"size:16" json:"status"`
	RunID      string                   `gorm:"index" json:"runId,omitempty"`
	WorkflowID string                   `gorm:"index" json:"workflowId,omitempty"`
	NodeID     string                   `json:"nodeId,omitempty"`
	NodeType   string                   `json:"nodeType,omitempty"`
	ThreadID   string                   `gorm:"index" json:"threadId,omitempty"`
	Reported   bool                     `gorm:"index" json:"reported"`
	Partial    bool                     `json:"partial"`
	Total      int64                    `json:"total"`
}

// TableName fixes the persisted receipt table name.
func (TokenUsageReport) TableName() string { return "token_usage_reports" }

// Total returns the four-component sum.
func (e TokenUsageEvent) Total() int64 {
	return e.InputTokens + e.OutputTokens + e.CacheReadTokens + e.CacheWriteTokens
}
