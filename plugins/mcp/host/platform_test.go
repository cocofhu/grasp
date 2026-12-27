package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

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
