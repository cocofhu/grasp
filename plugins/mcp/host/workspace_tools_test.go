package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

func TestWorkspaceToolGrants(t *testing.T) {
	h := NewTransport()
	inputs := h.ToolInputs()
	const id = "child-of-child"
	token := grantScope(h, id)
	calls := 0
	handler := func(name string) toolapi.Handler {
		return func(_ context.Context, call toolapi.Invocation) (string, bool) {
			if call.SessionID != id || call.Token != token {
				t.Fatal("invoked with foreign identity")
			}
			calls++
			return name, false
		}
	}
	inputs.Projects.WorkspaceCreate = handler(grantsapi.ToolWorkspaceCreate)
	inputs.AgentLoop.AgentHandoff = handler(grantsapi.ToolAgentHandoff)
	if err := h.InstallTools(inputs); err != nil {
		t.Fatal(err)
	}
	checkCall := func(secret, name string, args map[string]any, allowed bool) {
		t.Helper()
		before := calls
		value, denied := h.runTool(t.Context(), id, secret, name, args)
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
		// The authenticated executor validates modes and checks creation
		// rights against the latest agent definition at admission time.
		checkCall(token, handoff, map[string]any{"workspaceMode": "inherit"}, slices.Contains(grants, handoff))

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

func TestHTTPWorkspaceCancellationAndMalformedArguments(t *testing.T) {
	const id = "workspace"
	h := NewTransport()
	inputs := h.ToolInputs()
	token := grantScope(h, id)
	h.SetActiveSession(id, &grantsapi.AgentCapabilities{Tools: []string{"workspace_create"}})
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	inputs.Projects.WorkspaceCreate = func(ctx context.Context, _ toolapi.Invocation) (string, bool) {
		calls++
		cancel()
		if ctx.Err() != context.Canceled {
			t.Errorf("tool context survived HTTP cancellation: %v", ctx.Err())
		}
		return ctx.Err().Error(), true
	}
	if err := h.InstallTools(inputs); err != nil {
		t.Fatal(err)
	}
	post := func(args string) string {
		t.Helper()
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"workspace_create","arguments":` + args + `}}`
		req := httptest.NewRequestWithContext(parent, http.MethodPost, "/mcp/sessions/"+id, strings.NewReader(body))
		w := httptest.NewRecorder()
		h.ServeSessionHTTP(w, req, id, token)
		if w.Code != http.StatusOK {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	if got := post(`[]`); !strings.Contains(got, `"code":-32602`) || calls != 0 {
		t.Fatalf("malformed arguments: %s, calls=%d", got, calls)
	}
	if got := post(`{"name":"draft"}`); !strings.Contains(got, `"isError":true`) || calls != 1 {
		t.Fatalf("cancelled in tool: %s, calls=%d", got, calls)
	}
	if got := post(`{"name":"draft"}`); !strings.Contains(got, `"isError":true`) || calls != 1 {
		t.Fatalf("cancelled before dispatch: %s, calls=%d", got, calls)
	}
}
