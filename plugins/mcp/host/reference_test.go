package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/i18n"
	conversationmsg "github.com/cocofhu/grasp/plugins/conversation/messages"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

type referenceFake struct {
	conversationHistoryFake
	refID string
	err   error
	calls int
}

func (f *referenceFake) ReadAttached(_ context.Context, sessionID, refID string, req message.ConversationHistoryRequest) (message.ConversationHistoryPage, error) {
	f.calls++
	f.sessionID, f.refID, f.req = sessionID, refID, req
	return message.ConversationHistoryPage{ConversationID: "other", Ref: refID, Messages: []message.ConversationHistoryMessage{{ID: "m1", Role: "user", Content: "登录重构要求"}}}, f.err
}

func TestReadReferenceAuthorizesAndValidates(t *testing.T) {
	plugintest.Requires(t, "reference")
	h := newToolHostWithReferences(&memStore{}, nil, nil, nil)
	token := grantScope(h, "current")
	h.SetActiveSession("current", capsHistory)
	if text, failed := h.runTool(t.Context(), "current", token, "read_reference", map[string]any{"ref": "ref-1"}); !failed || !strings.Contains(text, "unavailable") {
		t.Fatalf("missing reader must fail: %s", text)
	}
	f := &referenceFake{}
	h = newToolHostWithReferences(&memStore{}, nil, nil, f)
	token = grantScope(h, "current")
	h.SetActiveSession("current", capsHistory)
	for _, tc := range []struct {
		name  string
		token string
		args  map[string]any
	}{
		{"wrong token", "other", map[string]any{"ref": "ref-1"}},
		{"missing ref", token, nil},
		{"non-text ref", token, map[string]any{"ref": 3}},
		{"non-text cursor", token, map[string]any{"ref": "ref-1", "cursor": false}},
		{"session selector", token, map[string]any{"ref": "ref-1", "sessionId": "x"}},
		{"source override", token, map[string]any{"ref": "ref-1", "kind": "artifact"}},
		{"revision override", token, map[string]any{"ref": "ref-1", "revision": 2}},
		{"unknown view", token, map[string]any{"ref": "ref-1", "view": "all"}},
		{"limit too large", token, map[string]any{"ref": "ref-1", "limit": 51}},
		{"negative limit", token, map[string]any{"ref": "ref-1", "limit": -2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if text, failed := h.runTool(t.Context(), "current", tc.token, "read_reference", tc.args); !failed || text == "" || (tc.token == token && !strings.Contains(text, "read_reference failed")) {
				t.Fatalf("accepted: %s", text)
			}
		})
	}
	if f.calls != 0 {
		t.Fatalf("invalid input reached provider: %d", f.calls)
	}
	text, failed := h.runTool(t.Context(), "current", token, "read_reference", map[string]any{"ref": "ref-1"})
	if failed || !strings.Contains(text, "登录重构要求") || !strings.Contains(text, `"ref":"ref-1"`) || f.req.View != "summary" || f.req.Limit != 20 || f.sessionID != "current" {
		t.Fatalf("default read: %s %+v", text, f.req)
	}
	if _, failed = h.runTool(t.Context(), "current", token, "read_reference", map[string]any{"ref": "ref-1", "view": "messages", "cursor": "c", "limit": 5}); failed || f.req.Cursor != "c" || f.req.Limit != 5 {
		t.Fatalf("paged read: %+v", f.req)
	}
	f.err = &chatref.ReferenceHintError{Hint: "gh issue view 3 -R acme/web"}
	if text, failed = h.runTool(t.Context(), "current", token, "read_reference", map[string]any{"ref": "ref-2"}); failed || text != f.err.Error() {
		t.Fatalf("hint must be a normal answer: %q %v", text, failed)
	}
	f.err = errors.New("引用的会话已被删除或不可用")
	if text, failed = h.runTool(t.Context(), "current", token, "read_reference", map[string]any{"ref": "ref-3"}); !failed || !strings.Contains(text, f.err.Error()) {
		t.Fatalf("provider error lost: %s", text)
	}
}

func TestReadReferenceAlwaysListedForConversation(t *testing.T) {
	plugintest.Requires(t, "reference")
	h := newToolHostWithReferences(&memStore{}, nil, &conversationHistoryFake{}, nil)
	grantScope(h, "current")
	h.SetActiveSession("current", capsHistory)
	listed := func() bool {
		for _, tool := range h.listedTools("current") {
			if tool["name"] == "read_reference" {
				return true
			}
		}
		return false
	}
	if listed() {
		t.Fatal("history-only provider cannot read references")
	}
	h = newToolHost(&memStore{})
	token := grantScope(h, "current")
	h.SetActiveSession("current", capsHistory)
	if !listed() {
		t.Fatal("read_reference must be listed before the first @")
	}
	h.SetActiveSession("current", nil)
	if listed() {
		t.Fatal("revoked access")
	}
	if text, failed := h.runTool(t.Context(), "current", token, "read_reference", map[string]any{"ref": "ref-1"}); !failed {
		t.Fatalf("direct call after revocation: %s", text)
	}
	grantScope(h, "idle")
	for _, tool := range h.listedTools("idle") {
		if tool["name"] == "read_reference" {
			t.Fatal("read_reference advertised without an active session")
		}
	}
	if got := DescribeMCPAudit("read_reference", map[string]any{"ref": "ref-1"}, "secret text", false).Text; !strings.Contains(got, "read reference") || !strings.Contains(got, "ref-1") || strings.Contains(got, "secret") {
		t.Fatalf("audit summary: %q", got)
	}
}

func TestHistoryToolsUseEnglish(t *testing.T) {
	f := &referenceFake{}
	h := newToolHostWithReferences(&memStore{}, nil, &f.conversationHistoryFake, f)
	sessionID := message.IDPrefix + "en"
	token := grantScope(h, sessionID)
	h.SetActiveSession(sessionID, capsHistory)
	if _, failed := h.runTool(t.Context(), sessionID, token, "get_history", nil); failed || f.req.Language != i18n.EN {
		t.Fatalf("get_history language = %q", f.req.Language)
	}
	if plugintest.Selected("reference") {
		f.req = message.ConversationHistoryRequest{}
		if _, failed := h.runTool(t.Context(), sessionID, token, "read_reference", map[string]any{"ref": "ref-1"}); failed || f.req.Language != i18n.EN {
			t.Fatalf("read_reference language = %q", f.req.Language)
		}
	}
	described := map[string]string{}
	for _, tool := range h.listedTools(sessionID) {
		name, _ := tool["name"].(string)
		described[name], _ = tool["description"].(string)
	}
	if described["get_history"] != i18n.Text(i18n.EN, conversationmsg.ToolGetHistoryDescription, nil) {
		t.Fatalf("tools/list descriptions = %v", described)
	}
	tool, registered := h.tools.Lookup("read_reference")
	description, listed := described["read_reference"]
	if registered != plugintest.Selected("reference") || listed != registered {
		t.Fatalf("read_reference registered=%v, listed=%v", registered, listed)
	}
	if listed && (description == "" || hasHan(description) || description != tool.Describe(i18n.EN)["description"]) {
		t.Fatalf("read_reference description = %q", description)
	}
}

func TestHistoryDiscoveryFollowsGrants(t *testing.T) {
	h := newToolHost(&memStore{})
	for _, id := range []string{"bound", "unbound"} {
		token := grantScope(h, id)
		if id == "bound" {
			h.SetActiveSession(id, capsHistory)
		}
		listed := false
		for _, tool := range h.listedTools(id) {
			if tool["name"] == "get_history" {
				listed = true
			}
		}
		if listed != (id == "bound") {
			t.Fatalf("listed history for %s: %v", id, listed)
		}
		if listed {
			var summary string
			h.SetAuditHook(func(_, _ string, _ map[string]any, result string, _ bool) { summary = result })
			status, body := h.ServeRPC(id, token, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_history","arguments":{"view":"messages"}}}`))
			if status != 200 || !strings.Contains(string(body), "current-thread") {
				t.Fatalf("history result: %s", body)
			}
			if !strings.HasPrefix(summary, "[conversation body omitted:") {
				t.Fatalf("history summary: %s", summary)
			}
		}
	}
}
