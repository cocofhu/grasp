package mcp

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestWorkspaceToolGrants(t *testing.T) {
	h := NewHost(nil)
	const id = "child-of-child"
	token := grantScope(h, id)
	calls := 0
	h.SetWorkspaceTool(func(_ context.Context, sid, secret, name string, args map[string]any) (string, error) {
		if sid != id || secret != token {
			t.Fatal("invoked with foreign identity")
		}
		calls++
		return name, nil
	})
	names := []string{"workspace_create", "agent_handoff"}
	for mask := range 4 {
		caps := &models.AgentCapabilities{}
		for i, name := range names {
			if mask&(1<<i) != 0 {
				caps.Tools = append(caps.Tools, name)
			}
		}
		h.SetActiveNode(id, models.SoloNodeID, caps, "")
		listed := h.listedTools(id)
		if len(listed) != len(caps.Tools) {
			t.Fatalf("grants %d listed %v", mask, listed)
		}
		for i, name := range names {
			shown := false
			for _, tool := range listed {
				shown = shown || tool["name"] == name
			}
			allowed := mask&(1<<i) != 0
			before := calls
			value, denied := h.runTool(id, token, name, nil)
			if shown != allowed || denied == allowed || allowed && (value != name || calls != before+1) || !allowed && calls != before {
				t.Fatalf("grants %d, tool %s, listed %t, denied %t, result %s", mask, name, shown, denied, value)
			}
			if _, denied := h.runTool(id, "foreign", name, nil); !denied {
				t.Fatalf("unauthorized %s", name)
			}
		}
		for _, key := range []string{"workspace", "Workspace"} {
			before := calls
			_, denied := h.runTool(id, token, "agent_handoff", map[string]any{key: map[string]any{"name": "review"}})
			if denied != (mask != 3) || denied && calls != before {
				t.Fatalf("grants %d, inline creation denied %t, calls %d", mask, denied, calls)
			}
		}
	}
	h.SetActiveNode(id, models.SoloNodeID, nil, "")
	if len(h.listedTools(id)) != 0 {
		t.Fatal("revoked tools are visible")
	}
	if _, denied := h.runTool(id, token, "agent_handoff", nil); !denied {
		t.Fatal("stale authorization")
	}
}
