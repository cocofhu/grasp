package mcp

import (
	"errors"
	"github.com/cocofhu/grasp/internal/plugintest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

type referenceFake struct {
	conversationHistoryFake
	refID string
	err   error
	calls int
}

func (f *referenceFake) ReadReference(sessionID, refID string, req ConversationHistoryRequest) (ConversationHistoryPage, error) {
	f.calls++
	f.sessionID, f.refID, f.req = sessionID, refID, req
	return ConversationHistoryPage{ConversationID: "other", Ref: refID, Messages: []ConversationHistoryMessage{{ID: "m1", Role: "user", Content: "登录重构要求"}}}, f.err
}

func TestReadReferenceAuthorizesAndValidates(t *testing.T) {
	plugintest.Requires(t, "reference")
	h := NewHost(&memStore{})
	token := grantScope(h, "current")
	h.SetActiveSession("current", capsHistory, "")
	if text, failed := h.runTool("current", token, "read_reference", map[string]any{"ref": "ref-1"}); !failed || !strings.Contains(text, "不可用") {
		t.Fatalf("missing reader must fail: %s", text)
	}
	f := &referenceFake{}
	h.SetConversationHistoryProvider(f)
	for _, tc := range []struct {
		name  string
		token string
		args  map[string]any
	}{
		{"wrong token", "other", map[string]any{"ref": "ref-1"}},
		{"missing ref", token, nil},
		{"session selector", token, map[string]any{"ref": "ref-1", "sessionId": "x"}},
		{"unknown view", token, map[string]any{"ref": "ref-1", "view": "all"}},
		{"limit too large", token, map[string]any{"ref": "ref-1", "limit": 51}},
		{"negative limit", token, map[string]any{"ref": "ref-1", "limit": -2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if text, failed := h.runTool("current", tc.token, "read_reference", tc.args); !failed || text == "" || (tc.token == token && !strings.Contains(text, "read_reference failed")) {
				t.Fatalf("accepted: %s", text)
			}
		})
	}
	if f.calls != 0 {
		t.Fatalf("invalid input reached provider: %d", f.calls)
	}
	text, failed := h.runTool("current", token, "read_reference", map[string]any{"ref": "ref-1"})
	if failed || !strings.Contains(text, "登录重构要求") || !strings.Contains(text, `"ref":"ref-1"`) || f.req.View != "summary" || f.req.Limit != 20 || f.sessionID != "current" {
		t.Fatalf("default read: %s %+v", text, f.req)
	}
	if _, failed = h.runTool("current", token, "read_reference", map[string]any{"ref": "ref-1", "view": "messages", "cursor": "c", "limit": 5}); failed || f.req.Cursor != "c" || f.req.Limit != 5 {
		t.Fatalf("paged read: %+v", f.req)
	}
	f.err = &ReferenceHintError{Hint: "gh issue view 3 -R acme/web"}
	if text, failed = h.runTool("current", token, "read_reference", map[string]any{"ref": "ref-2"}); failed || text != f.err.Error() {
		t.Fatalf("hint must be a normal answer: %q %v", text, failed)
	}
	f.err = errors.New("引用的会话已被删除或不可用")
	if text, failed = h.runTool("current", token, "read_reference", map[string]any{"ref": "ref-3"}); !failed || !strings.Contains(text, f.err.Error()) {
		t.Fatalf("provider error lost: %s", text)
	}
}

func TestReadReferenceAlwaysListedForConversation(t *testing.T) {
	plugintest.Requires(t, "reference")
	h := NewHost(&memStore{})
	grantScope(h, "current")
	h.SetActiveSession("current", capsHistory, "")
	listed := func() bool {
		for _, tool := range h.listedTools("current") {
			if tool["name"] == "read_reference" {
				return true
			}
		}
		return false
	}
	h.SetConversationHistoryProvider(&conversationHistoryFake{})
	if listed() {
		t.Fatal("history-only provider cannot read references")
	}
	h.SetConversationHistoryProvider(&referenceFake{})
	if !listed() {
		t.Fatal("read_reference must be listed before the first @")
	}
	h.SetActiveSession("current", nil, "")
	if listed() {
		t.Fatal("revoked access")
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

func TestHistoryToolsFollowTheReadingAgentLanguage(t *testing.T) {
	h := NewHost(&memStore{})
	sessionID := conversationwire.IDPrefix + "en"
	token := grantScope(h, sessionID)
	f := &referenceFake{}
	h.SetConversationHistoryProvider(f)
	h.SetActiveSession(sessionID, capsHistory, lang.EN)
	if _, failed := h.runTool(sessionID, token, "get_history", nil); failed || f.req.Language != lang.EN {
		t.Fatalf("get_history language = %q", f.req.Language)
	}
	if plugintest.Selected("reference") {
		f.req = ConversationHistoryRequest{}
		if _, failed := h.runTool(sessionID, token, "read_reference", map[string]any{"ref": "ref-1"}); failed || f.req.Language != lang.EN {
			t.Fatalf("read_reference language = %q", f.req.Language)
		}
	}
	described := map[string]string{}
	for _, tool := range h.listedTools(sessionID) {
		name, _ := tool["name"].(string)
		described[name], _ = tool["description"].(string)
	}
	if described["get_history"] != prompts.Text(lang.EN, prompts.ToolGetHistoryDescription, nil) ||
		plugintest.Selected("reference") && described["read_reference"] != prompts.Text(lang.EN, prompts.ToolReadReferenceDescription, nil) {
		t.Fatalf("tools/list descriptions = %v", described)
	}
}

func TestHistoryDiscoveryFollowsGrants(t *testing.T) {
	h := NewHost(&memStore{})
	h.SetConversationHistoryProvider(&conversationHistoryFake{})
	for _, id := range []string{"bound", "unbound"} {
		token := grantScope(h, id)
		if id == "bound" {
			h.SetActiveSession(id, capsHistory, lang.EN)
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
