package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

func TestRunnerToolDiscoveryAndDispatch(t *testing.T) {
	// Keep the installed declarations and record calls just before provider
	// execution, so no file, preview or side chat needs to be created.
	installed := newToolHost(nil).tools
	h := NewTransport()
	h.tools = &toolregistry.Registry{}
	var calls []string
	for _, owner := range installed.Providers() {
		entries := installed.ProviderTools(owner)
		for i := range entries {
			name := string(entries[i].Name)
			entries[i].Call = func(context.Context, toolapi.Invocation) (string, bool) {
				calls = append(calls, name)
				return "ok", false
			}
		}
		h.tools.Register(owner, entries)
	}
	h.tools.Freeze()
	var turn *grantsapi.AgentCapabilities
	if err := h.BindPlatform(func(ctx context.Context, _, _ string) (context.Context, *grantsapi.AgentCapabilities, error) {
		return ctx, turn, nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx := RunnerContext(t.Context())
	token := NewToken()
	check := func(t *testing.T, name string, allowed bool) {
		t.Helper()
		var want []string
		if allowed {
			want = []string{name}
		}
		if got := toolNames(h.PlatformTools(turn)); !slices.Equal(got, want) {
			t.Fatalf("initial discovery: got %v, want %v", got, want)
		}
		var list struct {
			Result struct{ Tools []map[string]any }
		}
		code, body := h.serveRPC(ctx, "chat", token, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		if code != 200 || json.Unmarshal(body, &list) != nil || !slices.Equal(toolNames(list.Result.Tools), want) {
			t.Fatalf("live discovery: got %d %s, want %v", code, body, want)
		}
		callCtx := ctx
		if name == string(toolNameRegisterArtifact) {
			callCtx = context.WithValue(ctx, uploadKey{}, upload{body: strings.NewReader("x"), size: 1})
		}
		calls = nil
		call := fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, name)
		code, body = h.serveRPC(callCtx, "chat", token, []byte(call))
		if code != 200 || !slices.Equal(calls, want) || !strings.Contains(string(body), fmt.Sprintf(`"isError":%t`, !allowed)) {
			t.Fatalf("dispatched %v, want %v, got %d %s", calls, want, code, body)
		}
	}
	for _, name := range grantsapi.GrantableTools() {
		t.Run(name, func(t *testing.T) {
			turn = &grantsapi.AgentCapabilities{Tools: []string{name}}
			h.SetActiveSession("chat", turn.Clone())
			check(t, name, true)
			turn = &grantsapi.AgentCapabilities{}
			check(t, name, false)
		})
	}
}

func TestRunnerPreviewRequiresTurnGrant(t *testing.T) {
	const id = "chat"
	token := NewToken()
	h := NewTransport()
	inputs := h.ToolInputs()
	calls := 0
	inputs.Preview.SetPreview = func(_ context.Context, call toolapi.Invocation) (string, bool) {
		calls++
		if call.SessionID != id || call.Token != token || call.Arguments["port"] != json.Number("5173") {
			t.Error("incorrect preview session or port")
		}
		return "registered", false
	}
	if err := h.InstallTools(inputs); err != nil {
		t.Fatal(err)
	}
	// The session may still allow previews after the turn loses its grant.
	h.SetActiveSession(id, capsPreview)
	turn := capsPreview
	if err := h.BindPlatform(func(ctx context.Context, session, bearer string) (context.Context, *grantsapi.AgentCapabilities, error) {
		if session != id || bearer != token {
			return ctx, nil, ErrUnauthorized
		}
		return ctx, turn, nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx := RunnerContext(t.Context())
	list := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	call := []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"set_preview","arguments":{"port":5173}}}`)
	check := func(allowed bool) {
		t.Helper()
		if names := toolNames(h.PlatformTools(turn)); slices.Contains(names, grantsapi.ToolSetPreview) != allowed {
			t.Errorf("initial tools for %v: %v", turn.Tools, names)
		}
		if code, reply := h.serveRPC(ctx, id, token, list); code != 200 || strings.Contains(string(reply), `"name":"set_preview"`) != allowed {
			t.Errorf("tools/list for %v: %d %s", turn.Tools, code, reply)
		}
		code, reply := h.serveRPC(ctx, id, token, call)
		if code != 200 || !strings.Contains(string(reply), fmt.Sprintf(`"isError":%t`, !allowed)) {
			t.Errorf("tools/call for %v: %d %s", turn.Tools, code, reply)
		}
	}
	check(true)
	turn = capsClarify
	check(false)
	if calls != 1 {
		t.Fatalf("preview registrations = %d, want 1", calls)
	}
}

func TestPlatformHostScopeAndRedaction(t *testing.T) {
	token := NewToken()
	callScope := toolapi.Invocation{SessionID: "first", Token: token}
	data, err := json.Marshal(callScope)
	if err != nil || strings.Contains(string(data)+fmt.Sprintf("%v %#v", callScope, callScope), token) {
		t.Fatal("credential in serialized provider input")
	}
	f := &conversationHistoryFake{err: errors.New("fixture failure " + token)}
	h := newToolHostWithHistory(nil, f)
	live := true
	source := func(ctx context.Context, id, bearer string) (context.Context, *grantsapi.AgentCapabilities, error) {
		if !live || id != "first" || bearer != token {
			return ctx, nil, ErrUnauthorized
		}
		return ctx, capsHistory, nil
	}
	if h.BindPlatform(nil) == nil || h.BindPlatform(source) != nil || h.BindPlatform(source) == nil {
		t.Fatal("ambiguous permission owner")
	}
	h.SetActiveSession("first", capsPreview)
	if h.RequireTool(t.Context(), "first", token, grantsapi.ToolSetPreview) == nil || h.AuthorizeSession("sibling", token) {
		t.Fatal("conversation state widened the original tool scope")
	}
	list := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	status, reply := h.ServeRPC("first", token, list)
	if status != 200 || !strings.Contains(string(reply), "get_history") || strings.Contains(string(reply), grantsapi.ToolSetPreview) {
		t.Fatal("invalid discovery scope")
	}
	h.SetAuditHook(func(_ string, _ string, _ map[string]any, result string, _ bool) {
		if strings.Contains(result, token) {
			t.Error("credential in audit event")
		}
	})
	call := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_history","arguments":{}}}`)
	status, reply = h.ServeRPC("first", token, call)
	if status != 200 || f.calls != 1 || strings.Contains(string(reply), token) || !strings.Contains(string(reply), `"isError":true`) {
		t.Fatal("provider error leaked a credential")
	}
	if status, reply = h.ServeRPC("first", token, []byte(`{"method":"ping","id":"`+token+`"}`)); status != 400 || len(reply) > 0 {
		t.Fatal("reflected bearer in request ID")
	}
	live = false
	if status, _ = h.ServeRPC("first", token, list); status != 401 || h.AuthorizeSession("first", token) {
		t.Fatal("ended grant still accepted")
	}
}
