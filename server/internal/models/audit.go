package models

import "time"

// AuditEvent is an append-only operation audit record.
// Managers must not Update/Delete via public API; only List/Export are exposed.
type AuditEvent struct {
	ID             string    `gorm:"primaryKey" json:"id"`
	OccurredAt     time.Time `gorm:"index" json:"occurredAt"`
	Actor          string    `gorm:"index" json:"actor"`
	Unattributable bool      `json:"unattributable"`
	// CallerKind is the product-facing attribution class: member | apikey | system | external.
	CallerKind   string `gorm:"index" json:"callerKind"`
	Action       string `gorm:"index" json:"action"`
	ResourceType string `gorm:"index" json:"resourceType"`
	ResourceID   string `gorm:"index" json:"resourceId"`
	// RunID / NodeID are first-class filter fields (elevated from payload).
	// Empty means the event is not associated with a run/node — never fabricate.
	RunID     string         `gorm:"index" json:"runId"`
	NodeID    string         `gorm:"index" json:"nodeId"`
	Outcome   string         `json:"outcome"` // ok | fail
	Summary   string         `json:"summary"`
	Payload   map[string]any `gorm:"serializer:filejson" json:"payload"`
	CreatedAt time.Time      `json:"createdAt"`
}

// CallerKind values for audit attribution filters.
const (
	CallerKindMember   = "member"
	CallerKindAPIKey   = "apikey"
	CallerKindSystem   = "system"
	CallerKindExternal = "external"
)

// Audit action namespaces (aligned with Demo filters).
const (
	AuditActionWorkspaceConfig = "workspace.config"
	AuditActionWorkflowCreate  = "workflow.create"
	AuditActionWorkflowUpdate  = "workflow.update"
	AuditActionWorkflowDelete  = "workflow.delete"
	AuditActionWorkflowPublish = "workflow.publish"
	AuditActionGateDecide      = "gate.decide"
	AuditActionGateShareCreate = "gate.share.create"
	AuditActionGateShareRegen  = "gate.share.regen"
	AuditActionGateShareRevoke = "gate.share.revoke"
	AuditActionGateShareUse    = "gate.share.use"
	AuditActionRunStart        = "run.start"
	AuditActionRunCancel       = "run.cancel"
	AuditActionNodeTakeover    = "node.takeover"
	AuditActionRunCompleted    = "run.completed"
	AuditActionRunFailed       = "run.failed"
	AuditActionRunCancelled    = "run.cancelled"
	AuditActionMCPCall         = "mcp.call"
	AuditActionAuditExport     = "audit.export"
	AuditActionRunDiagnostics  = "run.diagnostics.export"
	AuditActionSoloDiagnostics = "solo.diagnostics.export"
)

// Audit outcome values.
const (
	AuditOutcomeOK   = "ok"
	AuditOutcomeFail = "fail"
)
