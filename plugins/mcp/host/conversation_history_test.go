package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type conversationHistoryFake struct {
	sessionID string
	req       ConversationHistoryRequest
	calls     int
	err       error
}

func (f *conversationHistoryFake) ReadConversationHistory(_ context.Context, sessionID string, req ConversationHistoryRequest) (ConversationHistoryPage, error) {
	f.calls++
	f.sessionID, f.req = sessionID, req
	return ConversationHistoryPage{ConversationID: "current-thread", HistoryVersion: "snapshot", Messages: []ConversationHistoryMessage{{ID: "original", Role: "user", Content: "保留圆角要求"}}}, f.err
}

func TestGetHistoryAuthorizesScopeAndValidatesInput(t *testing.T) {
	h := newToolHost(&memStore{})
	token := grantScope(h, "current")
	h.SetActiveSession("current", capsHistory)
	f := &conversationHistoryFake{}
	h.SetConversationHistoryProvider(f)
	for _, tc := range []struct {
		name  string
		token string
		args  map[string]any
	}{
		{"wrong token", "other", nil},
		{"foreign session selector", token, map[string]any{"conversationId": "other"}},
		{"unknown view", token, map[string]any{"view": "everything"}},
		{"negative limit", token, map[string]any{"limit": -1}},
		{"excessive limit", token, map[string]any{"limit": 51}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, failed := h.runTool(t.Context(), "current", tc.token, "get_history", tc.args)
			if !failed || text == "" || (tc.token == token && !strings.Contains(text, "get_history failed")) {
				t.Fatalf("invalid request accepted: %s", text)
			}
		})
	}
	if f.calls != 0 {
		t.Fatalf("unauthorized input reached provider: %d", f.calls)
	}
	text, failed := h.runTool(t.Context(), "current", token, "get_history", nil)
	if failed || !strings.Contains(text, "保留圆角要求") || f.sessionID != "current" || f.req.View != "summary" || f.req.Limit != 20 {
		t.Fatalf("default request: %s %+v", text, f)
	}
	text, failed = h.runTool(t.Context(), "current", token, "get_history", map[string]any{"view": "messages", "cursor": "opaque", "limit": 3})
	if failed || f.req.Cursor != "opaque" || f.req.Limit != 3 || f.req.View != "messages" {
		t.Fatalf("paging request: %s %+v", text, f.req)
	}
	f.err = errors.New("current sandbox expired")
	if text, failed = h.runTool(t.Context(), "current", token, "get_history", nil); !failed || !strings.Contains(text, f.err.Error()) {
		t.Fatalf("provider error lost: %s", text)
	}
	h.SetConversationHistoryProvider(nil)
	if _, failed := h.runTool(t.Context(), "current", token, "get_history", nil); !failed {
		t.Fatal("missing provider must fail")
	}
}

func TestGetHistoryIsListedOnlyForConversationWithProvider(t *testing.T) {
	h := newToolHost(&memStore{})
	const sessionID = "conversation-current"
	grantScope(h, sessionID)
	h.SetActiveSession(sessionID, capsHistory)
	listed := func() bool {
		for _, tool := range h.listedTools(sessionID) {
			if tool["name"] == "get_history" {
				annotations, _ := tool["annotations"].(map[string]any)
				if annotations["readOnlyHint"] != true || annotations["destructiveHint"] != false || annotations["idempotentHint"] != true || annotations["openWorldHint"] != false {
					t.Error("current conversation history must advertise its truthful read-only, closed-world semantics")
				}
				return true
			}
		}
		return false
	}
	if listed() {
		t.Fatal("unavailable history advertised")
	}
	h.SetConversationHistoryProvider(&conversationHistoryFake{})
	if !listed() {
		t.Fatal("Conversation cannot discover history")
	}
	h.SetActiveSession(sessionID, nil)
	if listed() {
		t.Fatal("history advertised after revocation")
	}
	if got := DescribeMCPAudit("get_history", nil, "private conversation", false).Text; got != "read session history" {
		t.Fatalf("audit summary: %q", got)
	}
}
