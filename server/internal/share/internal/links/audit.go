package gateshare

import (
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

// AuditEntry describes an action on a share link.
type AuditEntry struct {
	ActorUsername string
	CallerKind    models.CallerKind
	Action        string
	RunID         string
	NodeID        string
	Summary       string
	Payload       map[string]any
}

// AuditSink appends a share action through the audit service.
type AuditSink func(AuditEntry)

func (s *Service) recordShareAudit(runID, nodeID string, iteration int, action, actor string, extra map[string]any) {
	if s == nil || s.audit == nil {
		return
	}
	payload := map[string]any{
		"runId":     runID,
		"nodeId":    nodeID,
		"iteration": iteration,
	}
	for k, v := range extra {
		payload[k] = v
	}
	s.audit(AuditEntry{
		ActorUsername: actor,
		Action:        action,
		RunID:         runID,
		NodeID:        nodeID,
		Summary:       action,
		Payload:       payload,
	})
}

// RecordUseAudit writes gate.share.use (no plaintext token).
func (s *Service) RecordUseAudit(runID, nodeID, action, externalName, maskedIP, uaSummary string, createdAt, expiresAt time.Time, revokedAt, usedAt *time.Time) {
	if s == nil || s.audit == nil {
		return
	}
	name := strings.TrimSpace(externalName)
	display := name
	if display == "" {
		display = "anonymous"
	}
	payload := map[string]any{
		"action":       action,
		"externalName": name,
		"external":     true,
		"ip":           maskedIP,
		"ua":           uaSummary,
		"createdAt":    createdAt,
		"expiresAt":    expiresAt,
	}
	if revokedAt != nil {
		payload["revokedAt"] = *revokedAt
	}
	if usedAt != nil {
		payload["usedAt"] = *usedAt
	}
	s.audit(AuditEntry{
		CallerKind: models.CallerKindExternal,
		Action:     models.AuditActionGateShareUse,
		RunID:      runID,
		NodeID:     nodeID,
		Summary:    "external " + action + " · " + display,
		Payload:    payload,
	})
}
