package httpapi

import (
	"strings"
	"testing"
	"time"

	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	"github.com/cocofhu/grasp/plugins/identity/audit/api/redact"
)

func TestFormatAuditText(t *testing.T) {
	txt := formatAuditText([]auditapi.Event{{
		Actor: "alice", Action: "installation.config", ResourceType: "installation", ResourceID: "installation",
		Outcome: "ok", Summary: "upd", OccurredAt: time.Now(),
		Payload: map[string]any{"token": redact.SecretMask},
	}})
	if !strings.Contains(txt, "alice") || !strings.Contains(txt, "installation.config") {
		t.Fatalf("text export missing fields: %s", txt)
	}
}
