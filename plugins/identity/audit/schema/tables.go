// Package schema defines the audit tables for a fresh installation.
package schema

import (
	"time"

	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
)

// AuditEvent is an append-only operation audit record.
// Managers must not Update/Delete via public API; only List/Export are exposed.
type AuditEvent struct {
	ID             string    `gorm:"primaryKey" json:"id"`
	OccurredAt     time.Time `gorm:"index" json:"occurredAt"`
	Actor          string    `gorm:"index" json:"actor"`
	Unattributable bool      `json:"unattributable"`
	// CallerKind is the product-facing attribution class: member | apikey | system | external.
	CallerKind   auditapi.CallerKind `gorm:"index" json:"callerKind"`
	Action       string              `gorm:"index" json:"action"`
	ResourceType string              `gorm:"index" json:"resourceType"`
	ResourceID   string              `gorm:"index" json:"resourceId"`
	// SessionID is a first-class filter (elevated from payload).
	// Events outside a conversation leave it empty.
	SessionID string `gorm:"index" json:"sessionId"`

	Outcome   auditapi.AuditOutcome `json:"outcome"` // ok | fail
	Summary   string                `json:"summary"`
	Payload   map[string]any        `gorm:"serializer:filejson" json:"payload"`
	CreatedAt time.Time             `json:"createdAt"`
	TenantID  string                `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
}

func Tables() []any { return []any{&AuditEvent{}} }
