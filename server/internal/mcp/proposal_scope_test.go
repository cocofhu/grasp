package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestOnlyGrantedProposalsReachBoundSession(t *testing.T) {
	h := NewHost(&memStore{})
	token := grantScope(h, "child")
	other := grantScope(h, "other")
	args := map[string]any{"summary": "private draft"}
	h.SetActiveNode("child", "solo", &models.AgentCapabilities{Tools: []string{"agent_handoff"}}, "")
	if _, failed := h.runTool("child", token, "agent_handoff", args); !failed {
		t.Fatal("unwired approval service")
	}
	calls := 0
	h.SetProposalTool(func(_ context.Context, id, auth, name string, in map[string]any) (string, error) {
		calls++
		if id != "child" || auth != token || name != "agent_handoff" || in["summary"] != "private draft" {
			t.Error("incorrect proposal scope")
		}
		if calls == 1 {
			return "", errors.New("expired")
		}
		return "pending", nil
	})
	for _, deny := range []struct{ auth, name string }{{other, "agent_handoff"}, {token, "workspace_create"}} {
		if _, failed := h.runTool("child", deny.auth, deny.name, args); !failed {
			t.Fatal("missing grant bypassed")
		}
	}
	if calls != 0 {
		t.Fatalf("unauthorized proposal calls: %d", calls)
	}
	if msg, failed := h.runTool("child", token, "agent_handoff", args); !failed || msg != "expired" {
		t.Fatalf("expected proposal error, got %q", msg)
	}
	if msg, failed := h.runTool("child", token, "agent_handoff", args); failed || msg != "pending" || calls != 2 {
		t.Fatalf("pending proposal: %q, calls %d", msg, calls)
	}
	h.SetActiveNode("child", "solo", &models.AgentCapabilities{}, "")
	if _, failed := h.runTool("child", token, "agent_handoff", args); !failed || calls != 2 {
		t.Fatal("revoked grant reused")
	}
}

func TestToolAuditDoesNotExposeDraftOrConversation(t *testing.T) {
	for _, name := range []string{"workspace_create", "agent_handoff", "list_artifacts", "read_reference", models.ToolAskQuestion, models.ToolAskForm, models.ToolSetPreview, ""} {
		for _, args := range []map[string]any{{"summary": "private draft", "message": "private message"}, {"port": 8000}, {"label": "docs"}} {
			audit := DescribeMCPAudit(name, args, "private result", false)
			if audit.Action == "" || strings.Contains(audit.Text+audit.Detail+audit.Reason, "private") {
				t.Fatalf("audit %q: %+v", name, audit)
			}
		}
	}
}
