package mcp

import (
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	host "github.com/cocofhu/grasp/plugins/mcp/host"
)

// The dispatcher omits private bodies before invoking the hook. Persist a bounded
// result and the tool-specific summary with the identity-owned recorder.
func auditHook(auditSvc auditapi.Recorder) host.AuditHook {
	return func(sessionID, tool string, args map[string]any, resultText string, isError bool) {
		outcome := auditapi.AuditOutcomeOK
		if isError {
			outcome = auditapi.AuditOutcomeFail
		}
		// Identity masks the structured payload before persistence.
		resultPayload := resultText
		if len(resultText) > 2000 {
			resultPayload = resultText[:2000] + "…"
		}
		summary := host.DescribeMCPAudit(tool, args, resultText, isError)
		auditSvc.Record(auditapi.Record{
			Actor:        auditapi.SystemActor(), // MCP host has no Session
			CallerKind:   string(auditapi.CallerKindSystem),
			Action:       auditapi.AuditActionMCPCall,
			ResourceType: "mcp",
			ResourceID:   tool,
			SessionID:    sessionID,
			Outcome:      string(outcome),
			Summary:      summary.Text,
			Payload: map[string]any{
				"tool":       tool,
				"sessionId":  sessionID,
				"mcpSummary": map[string]any{"action": summary.Action, "detail": summary.Detail, "reason": summary.Reason},
				"arguments":  args,
				"result":     resultPayload,
				"isError":    isError,
			},
		})
	}
}
