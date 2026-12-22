package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
)

// formatAuditText renders events as human-readable plain text.
func formatAuditText(events []auditapi.Event) string {
	var b strings.Builder
	b.WriteString("=== Grasp Audit Export ===\n")
	b.WriteString(fmt.Sprintf("Exported: %s\n", time.Now().Format(time.RFC3339)))
	b.WriteString(fmt.Sprintf("Count: %d\n\n", len(events)))
	for i, ev := range events {
		actor := ev.Actor
		if ev.Unattributable {
			actor = ev.Actor + " (unattributable)"
		}
		b.WriteString(fmt.Sprintf("--- #%d ---\n", i+1))
		b.WriteString(fmt.Sprintf("Time: %s\n", ev.OccurredAt.Format(time.RFC3339)))
		b.WriteString(fmt.Sprintf("Actor: %s\n", actor))
		b.WriteString(fmt.Sprintf("Action: %s\n", ev.Action))
		b.WriteString(fmt.Sprintf("Resource: %s/%s\n", ev.ResourceType, ev.ResourceID))
		b.WriteString(fmt.Sprintf("Outcome: %s\n", ev.Outcome))
		if ev.Summary != "" {
			b.WriteString(fmt.Sprintf("Summary: %s\n", ev.Summary))
		}
		if len(ev.Payload) > 0 {
			raw, _ := json.MarshalIndent(ev.Payload, "", "  ")
			b.WriteString("Payload:\n")
			b.Write(raw)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}
