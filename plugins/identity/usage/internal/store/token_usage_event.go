package store

import (
	"time"

	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
)

// TokenUsageEvent stores one model bucket of a conversation turn.
type TokenUsageEvent struct {
	ID          uint                         `gorm:"primaryKey" json:"id"`
	ReportID    string                       `gorm:"index;size:64" json:"-"`
	CreatedAt   time.Time                    `gorm:"index" json:"createdAt"`
	Source      tokens.TokenLedgerSource     `gorm:"index;size:16" json:"source"`
	Phase       tokens.TokenLedgerPhase      `gorm:"size:32" json:"phase,omitempty"`
	Status      tokens.TokenLedgerStatus     `gorm:"index;size:16" json:"status"`
	SessionID   string                       `gorm:"index" json:"sessionId,omitempty"`
	SandboxID   uint                         `json:"sandboxId,omitempty"`
	ModelKey    string                       `gorm:"index" json:"modelKey"`
	ModelSource tokens.ModelTokenUsageSource `gorm:"size:32" json:"modelSource,omitempty"`
	ModelFilled bool                         `json:"modelFilled,omitempty"`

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
	Committed bool                     `gorm:"not null;default:false" json:"-"`
	ID        string                   `gorm:"primaryKey;size:64" json:"id"`
	CreatedAt time.Time                `gorm:"index" json:"createdAt"`
	Source    tokens.TokenLedgerSource `gorm:"index;size:16" json:"source"`
	Phase     tokens.TokenLedgerPhase  `gorm:"size:32" json:"phase"`
	Status    tokens.TokenLedgerStatus `gorm:"size:16" json:"status"`
	SessionID string                   `gorm:"index" json:"sessionId,omitempty"`
	Reported  bool                     `gorm:"index" json:"reported"`
	Partial   bool                     `json:"partial"`
	Total     int64                    `json:"total"`
}

// TableName fixes the persisted receipt table name.
func (TokenUsageReport) TableName() string { return "token_usage_reports" }

// Total returns the four-component sum.
func (e TokenUsageEvent) Total() int64 {
	return e.InputTokens + e.OutputTokens + e.CacheReadTokens + e.CacheWriteTokens
}
