package mcp

import (
	"context"
	"strings"
	"testing"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

func TestHandoffTargetScopeAndAudit(t *testing.T) {
	const name = grantsapi.ToolListHandoffTargets
	const id = "source"
	h := NewTransport()
	inputs := h.ToolInputs()
	calls := 0
	inputs.AgentLoop.ListHandoffTargets = func(context.Context, toolapi.Invocation) (string, bool) {
		calls++
		return "private title", false
	}
	if err := h.InstallTools(inputs); err != nil {
		t.Fatal(err)
	}
	token := NewToken()
	caps := &grantsapi.AgentCapabilities{Tools: []string{name, grantsapi.ToolAgentHandoff, grantsapi.ToolWorkspaceCreate}}
	if err := h.BindPlatform(func(ctx context.Context, session, bearer string) (context.Context, *grantsapi.AgentCapabilities, error) {
		if session != id || bearer != token {
			return ctx, nil, ErrUnauthorized
		}
		return ctx, caps, nil
	}); err != nil {
		t.Fatal(err)
	}
	checkWorkspaceToolsListed(t, h.PlatformTools(caps), []string{name})
	audits := 0
	h.SetAuditHook(func(_ string, tool string, args map[string]any, result string, failed bool) {
		audits++
		if tool != name || args != nil || strings.Contains(result, "private") || !failed && !strings.Contains(result, "body omitted") {
			t.Fatal("sensitive handoff audit")
		}
	})
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_handoff_targets","arguments":{"query":"private query"}}}`)
	ctx := RunnerContext(t.Context())
	if code, reply := h.serveRPC(ctx, id, token, body); code != 200 || !strings.Contains(string(reply), "private title") {
		t.Fatal("missing authorized result")
	}
	// Even a local owner advertising the same name cannot grant this read.
	local := grantScope(h, id)
	h.SetActiveSession(id, caps)
	list := []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if code, reply := h.ServeRPC(id, local, list); code != 200 || strings.Contains(string(reply), name) {
		t.Fatal("local scope offered discovery")
	}
	if code, reply := h.ServeRPC(id, local, body); code != 200 || !strings.Contains(string(reply), `"isError":true`) {
		t.Fatal("local scope allowed discovery")
	}
	if h.RequireTool(ctx, id, local, name) == nil || calls != 1 || audits != 2 || !caps.HasTool(name) {
		t.Fatalf("wrong scope or audit counts: calls %d audits %d", calls, audits)
	}
}
