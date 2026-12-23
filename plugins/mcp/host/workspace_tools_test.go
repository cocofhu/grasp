package mcp

import (
	"context"
	"slices"
	"testing"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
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
	checkCall := func(secret, name string, args map[string]any, allowed bool) {
		t.Helper()
		before := calls
		value, denied := h.runTool(id, secret, name, args)
		if allowed {
			if denied || value != name || calls != before+1 {
				t.Fatalf("expected one call to %s(%v), denied %t, result %q, calls %d", name, args, denied, value, calls-before)
			}
		} else if !denied || calls != before {
			t.Fatalf("expected %s(%v) to be blocked, denied %t, calls %d", name, args, denied, calls-before)
		}
	}

	const create = string(grantsapi.WorkspaceToolCreate)
	const handoff = string(grantsapi.WorkspaceToolHandoff)
	for _, grants := range [][]string{nil, {create}, {handoff}, {create, handoff}} {
		h.SetActiveSession(id, &grantsapi.AgentCapabilities{Tools: grants})
		checkWorkspaceToolsListed(t, h.listedTools(id), grants)
		for _, name := range []string{create, handoff} {
			checkCall(token, name, nil, slices.Contains(grants, name))
			checkCall("foreign", name, nil, false)
		}
		bothGranted := slices.Contains(grants, create) && slices.Contains(grants, handoff)
		for _, key := range []string{"workspace", "Workspace"} {
			checkCall(token, handoff, map[string]any{key: nil}, slices.Contains(grants, handoff))
			checkCall(token, handoff, map[string]any{key: map[string]any{"name": "review"}}, bothGranted)
		}
		checkCall(token, handoff, map[string]any{"workspace": nil, "Workspace": map[string]any{"name": "review"}}, bothGranted)
	}
	h.SetActiveSession(id, nil)
	checkWorkspaceToolsListed(t, h.listedTools(id), nil)
	checkCall(token, handoff, nil, false)
}

func checkWorkspaceToolsListed(t *testing.T, listed []map[string]any, grants []string) {
	t.Helper()
	if len(listed) != len(grants) {
		t.Fatalf("grants %v listed %v", grants, listed)
	}
	for _, name := range grants {
		if !slices.ContainsFunc(listed, func(tool map[string]any) bool { return tool["name"] == name }) {
			t.Fatalf("granted tool %s missing from %v", name, listed)
		}
	}
}
