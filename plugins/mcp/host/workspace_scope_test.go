package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
)

func TestOnlyGrantedWorkspaceToolsReachBoundSession(t *testing.T) {
	h := newToolHost(&memStore{})
	token := grantScope(h, "child")
	other := grantScope(h, "other")
	args := map[string]any{"prompt": "private task"}
	h.SetActiveSession("child", &grantsapi.AgentCapabilities{Tools: []string{"agent_handoff"}})
	if _, failed := h.runTool(t.Context(), "child", token, "agent_handoff", args); !failed {
		t.Fatal("unwired workspace service")
	}
	calls := 0
	h.SetWorkspaceTool(func(_ context.Context, id, auth, name string, in map[string]any) (string, error) {
		calls++
		if id != "child" || auth != token || name != "agent_handoff" || in["prompt"] != "private task" {
			t.Error("incorrect workspace tool scope")
		}
		if calls == 1 {
			return "", errors.New("expired")
		}
		return "started", nil
	})
	for _, deny := range []struct{ auth, name string }{{other, "agent_handoff"}, {token, "workspace_create"}} {
		if _, failed := h.runTool(t.Context(), "child", deny.auth, deny.name, args); !failed {
			t.Fatal("missing grant bypassed")
		}
	}
	if calls != 0 {
		t.Fatalf("unauthorized workspace tool calls: %d", calls)
	}
	if msg, failed := h.runTool(t.Context(), "child", token, "agent_handoff", args); !failed || msg != "expired" {
		t.Fatalf("expected workspace tool error, got %q", msg)
	}
	if msg, failed := h.runTool(t.Context(), "child", token, "agent_handoff", args); failed || msg != "started" || calls != 2 {
		t.Fatalf("started handoff: %q, calls %d", msg, calls)
	}
	h.SetActiveSession("child", &grantsapi.AgentCapabilities{})
	if _, failed := h.runTool(t.Context(), "child", token, "agent_handoff", args); !failed || calls != 2 {
		t.Fatal("revoked grant reused")
	}
}

func TestToolAuditDoesNotExposeTaskOrConversation(t *testing.T) {
	for _, name := range []string{"workspace_create", "agent_handoff", "list_artifacts", "read_reference", grantsapi.ToolAskQuestion, grantsapi.ToolAskForm, grantsapi.ToolSetPreview, ""} {
		for _, args := range []map[string]any{{"prompt": "private task", "message": "private message"}, {"port": 8000}, {"label": "docs"}} {
			audit := DescribeMCPAudit(name, args, "private result", false)
			if audit.Action == "" || strings.Contains(audit.Text+audit.Detail+audit.Reason, "private") {
				t.Fatalf("audit %q: %+v", name, audit)
			}
		}
	}
}
