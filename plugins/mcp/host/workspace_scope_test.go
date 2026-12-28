package mcp

import (
	"context"
	"slices"
	"strings"
	"testing"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

func TestOnlyGrantedWorkspaceToolsReachBoundSession(t *testing.T) {
	h := NewTransport()
	inputs := h.ToolInputs()
	token := grantSessionScope(t, h, "child")
	other := NewToken()
	args := map[string]any{"prompt": "private task"}
	calls := 0
	inputs.AgentLoop.SendMessage = func(_ context.Context, call toolapi.Invocation) (string, bool) {
		calls++
		if call.SessionID != "child" || call.Token != token || call.Arguments["prompt"] != "private task" {
			t.Error("incorrect workspace tool scope")
		}
		if calls == 1 {
			return "expired", true
		}
		return "started", false
	}
	if err := h.InstallTools(inputs); err != nil {
		t.Fatal(err)
	}
	h.SetActiveSession("child", &grantsapi.AgentCapabilities{Tools: []string{grantsapi.ToolSendMessage}})

	for _, deny := range []struct{ auth, name string }{{other, "send_message"}, {token, "create_session"}} {
		if _, failed := h.runTool(t.Context(), "child", deny.auth, deny.name, args); !failed {
			t.Fatal("missing grant bypassed")
		}
	}
	if calls != 0 {
		t.Fatalf("unauthorized workspace tool calls: %d", calls)
	}
	if msg, failed := h.runTool(t.Context(), "child", token, "send_message", args); !failed || msg != "expired" {
		t.Fatalf("expected workspace tool error, got %q", msg)
	}
	if msg, failed := h.runTool(t.Context(), "child", token, "send_message", args); failed || msg != "started" || calls != 2 {
		t.Fatalf("started handoff: %q, calls %d", msg, calls)
	}
	h.SetActiveSession("child", &grantsapi.AgentCapabilities{})
	if _, failed := h.runTool(t.Context(), "child", token, "send_message", args); !failed || calls != 2 {
		t.Fatal("revoked grant reused")
	}
}

func TestToolAuditDoesNotExposeTaskOrConversation(t *testing.T) {
	for _, name := range []string{"create_session", "send_message", "list_artifacts", "read_reference", grantsapi.ToolAskQuestion, grantsapi.ToolAskForm, grantsapi.ToolSetPreview, ""} {
		for _, args := range []map[string]any{{"prompt": "private task", "message": "private message"}, {"port": 8000}, {"label": "docs"}} {
			audit := DescribeMCPAudit(name, args, "private result", false)
			if audit.Action == "" || strings.Contains(audit.Text+audit.Detail+audit.Reason, "private") {
				t.Fatalf("audit %q: %+v", name, audit)
			}
		}
	}
}

func TestWorkspaceToolsAreIndependentlyAvailable(t *testing.T) {
	const id = "session"
	both := []string{grantsapi.ToolCreateSession, grantsapi.ToolSendMessage}
	for _, available := range [][]string{nil, both[:1], both[1:], both} {
		h := NewTransport()
		token := grantSessionScope(t, h, id)
		h.SetActiveSession(id, &grantsapi.AgentCapabilities{Tools: both})
		inputs := h.ToolInputs()
		if slices.Contains(available, grantsapi.ToolCreateSession) {
			inputs.AgentLoop.CreateSession = func(context.Context, toolapi.Invocation) (string, bool) { return grantsapi.ToolCreateSession, false }
		}
		if slices.Contains(available, grantsapi.ToolSendMessage) {
			inputs.AgentLoop.SendMessage = func(context.Context, toolapi.Invocation) (string, bool) { return grantsapi.ToolSendMessage, false }
		}
		if err := h.InstallTools(inputs); err != nil {
			t.Fatal(err)
		}
		checkWorkspaceToolsListed(t, h.listedTools(id), available)
		for _, name := range both {
			got, failed := h.runTool(t.Context(), id, token, name, nil)
			if failed == slices.Contains(available, name) || (!failed && got != name) {
				t.Fatalf("available %v, %s returned %s, failed=%v", available, name, got, failed)
			}
		}
	}
}
