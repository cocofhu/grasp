package httpapi

import (
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/textutil"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
)

func TestFormatAuditText(t *testing.T) {
	txt := formatAuditText([]auditapi.Event{{
		Actor: "alice", Action: "installation.config", ResourceType: "installation", ResourceID: "installation",
		Outcome: "ok", Summary: "upd", OccurredAt: time.Now(),
		Payload: map[string]any{"token": textutil.SecretMask},
	}})
	if !strings.Contains(txt, "alice") || !strings.Contains(txt, "installation.config") {
		t.Fatalf("text export missing fields: %s", txt)
	}
}
