package store

import "time"

// Session is a server-side login session bound to an account revision.
type Session struct {
	ID             string    `gorm:"size:64;primaryKey" json:"-"` // Digest of the bearer token.
	Username       string    `gorm:"size:32;not null;index" json:"username"`
	AccountVersion uint64    `gorm:"not null" json:"-"`
	ExpiresAt      time.Time `gorm:"not null;index" json:"expiresAt"`
	CreatedAt      time.Time `json:"createdAt"`
}

func (Session) TableName() string { return "sessions" }

// WorkflowAPIKey is a per-workflow external API credential. Plaintext is shown
// only once at creation; only KeyHash is persisted (bcrypt). Revoked keys
// (RevokedAt set) are rejected immediately.
type WorkflowAPIKey struct {
	ID         string     `gorm:"primaryKey" json:"id"`
	WorkflowID string     `gorm:"index" json:"workflowId"`
	Name       string     `json:"name"`
	KeyPrefix  string     `json:"keyPrefix"` // masked display suffix (last 4 chars)
	KeyHash    string     `json:"-"`
	CreatedBy  string     `gorm:"size:32" json:"-"`
	CreatedAt  time.Time  `json:"createdAt"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
}

func (WorkflowAPIKey) TableName() string { return "workflow_api_keys" }
