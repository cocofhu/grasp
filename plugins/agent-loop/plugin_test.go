package agentloop_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
	agentloop "github.com/cocofhu/grasp/plugins/agent-loop"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/mcp"
	host "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// Only the persisted session and the two plugin connections are available.
func TestMCPWithoutPreview(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	stores := sessiontest.Stores(db, nil)
	agents := agentcatalogtest.New(t.TempDir())
	agent := agentapi.Agent{Name: "reader", AcpBackend: clicatalog.BackendCursor,
		Capabilities: &grants.AgentCapabilities{Tools: []string{"get_history"}}}
	if err := agents.Save(agent); err != nil {
		t.Fatal(err)
	}
	sb := sandboxschema.Sandbox{Name: "guest", ProjectID: "project", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	chat := conversationschema.Conversation{
		ID: "session", UserID: sb.ProjectOwner, ProjectID: sb.ProjectID, SandboxID: sb.ID, AgentName: agent.Name,
		Status: sessionstate.Running, ChatID: "first",
	}
	if err := db.Create(&chat).Error; err != nil {
		t.Fatal(err)
	}

	h := host.NewTransport()
	var membership error
	out, err := registry.Register(registry.NewHost(), "agent-loop", agentloop.Inputs{
		DB: db, MCP: h, Catalog: agents, ExecutionRecords: stores.Turns, ExecutionResidents: stores.Residents,
		CheckMembership: func(_ context.Context, user string) error {
			if user != chat.UserID {
				t.Fatalf("membership checked for %q", user)
			}
			return membership
		},
	}, agentloop.Register)
	if err != nil {
		t.Fatal(err)
	}
	if err := (mcp.Outputs{Host: h}).Connect(mcp.Bindings{SessionSource: out.SessionSource}); err != nil {
		t.Fatal(err)
	}
	if err := out.Connect(agentloop.Bindings{}); err != nil {
		t.Fatal(err)
	}

	h.AddScopeSource(func(id string) (string, bool, bool) {
		b, err := stores.Turns.Active.ChatBinding(t.Context(), id)
		_, ok := out.SessionSource(id)
		return "fixture-" + b.ChatID, ok, err == nil
	})
	tools := h.ToolInputs()
	tools.Conversation.GetHistory = out.GetHistory
	if err := h.InstallTools(tools); err != nil {
		t.Fatal(err)
	}

	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	if tools := postMCP(t, h, chat, list).Tools; len(tools) != 1 || tools[0].Name != "get_history" {
		t.Fatalf("tools/list = %v", tools)
	}
	checkHistoryPages(t, db, h, chat)

	h.SetActiveSession(chat.ID, agent.Capabilities)
	agent.Capabilities = nil
	if err := agents.Save(agent); err != nil {
		t.Fatal(err)
	}
	if caps, ok := out.SessionSource(chat.ID); !ok || caps != nil || len(postMCP(t, h, chat, list).Tools) != 0 || !postMCP(t, h, chat, historyCall(`{"view":"messages"}`)).IsError {
		t.Fatal("revoked tools remained available through local grants")
	}
	current, err := stores.Turns.Active.Load(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	next := *current
	next.ChatID = "second"
	if ok, err := stores.Turns.Active.TransitionChat(t.Context(), current, &next); err != nil || !ok {
		t.Fatalf("transition chat: changed=%v, err=%v", ok, err)
	}
	if h.AuthorizeSession(chat.ID, "fixture-"+chat.ChatID) || !h.AuthorizeSession(chat.ID, "fixture-"+next.ChatID) {
		t.Fatal("the bearer did not follow the new chat incarnation")
	}
	membership = errors.New("membership revoked")
	if _, ok := out.SessionSource(chat.ID); ok || h.AuthorizeSession(chat.ID, "fixture-"+next.ChatID) {
		t.Fatal("session still active after membership revocation")
	}
}

func postMCP(t *testing.T, h *host.Host, session conversationschema.Conversation, body string) toolResult {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", strings.NewReader(body))
	h.ServeSessionHTTP(w, r, session.ID, "fixture-"+session.ChatID)
	var response struct{ Result *toolResult }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Result == nil {
		t.Fatalf("MCP response %d: %s", w.Code, w.Body)
	}
	return *response.Result
}

func historyCall(args string) string {
	return `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_history","arguments":` + args + `}}`
}

func checkHistoryPages(t *testing.T, db *gorm.DB, h *host.Host, chat conversationschema.Conversation) {
	t.Helper()
	read := func(session conversationschema.Conversation, args string) message.ConversationHistoryPage {
		t.Helper()
		got := postMCP(t, h, session, historyCall(args))
		var page message.ConversationHistoryPage
		if got.IsError || len(got.Content) != 1 || json.Unmarshal([]byte(got.Content[0].Text), &page) != nil || page.ConversationID != session.ID {
			t.Fatalf("get_history(%s) = %+v", args, got)
		}
		return page
	}
	if empty := read(chat, `{}`); !strings.Contains(empty.Summary, "No conversation yet.") || empty.Messages == nil || len(empty.Messages) != 0 || empty.HasMore || empty.NextCursor != "" {
		t.Fatalf("empty history = %+v", empty)
	}

	// Another live session in the same sandbox has its own token and transcript.
	other := chat
	other.ID, other.ChatID = "other", "other-chat"
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	rows := []conversationschema.ConversationMessage{
		{ID: "message", SessionID: chat.ID, Role: message.ConversationMessageRoleUser, Content: "hello"},
		{ID: "private", SessionID: other.ID, Role: message.ConversationMessageRoleUser, Content: "other session body"},
		{ID: "reply", SessionID: chat.ID, Role: message.ConversationMessageRoleAssistant, Content: "world"},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	summary := read(chat, `{"view":"summary"}`)
	if !strings.Contains(summary.Summary, rows[0].Content) || strings.Contains(summary.Summary, rows[1].Content) || len(summary.Messages) != 2 {
		t.Fatalf("summary = %+v", summary)
	}
	nextPage := checkHistorySnapshot(t, db, chat, read)

	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", strings.NewReader(historyCall(`{}`)))
	// Cross-session credentials must fail before tool dispatch.
	h.ServeSessionHTTP(w, r, other.ID, "fixture-"+chat.ChatID)
	if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), rows[1].Content) {
		t.Fatalf("cross-session call: HTTP %d %s", w.Code, w.Body)
	}
	foreign := read(other, `{"view":"messages"}`)
	if len(foreign.Messages) != 1 || foreign.Messages[0].Content != rows[1].Content || foreign.HistoryVersion == "" {
		t.Fatalf("other session = %+v", foreign)
	}
	reject := func(args, reason string) {
		t.Helper()
		got := postMCP(t, h, chat, historyCall(args))
		if !got.IsError || len(got.Content) != 1 || !strings.Contains(got.Content[0].Text, reason) || strings.Contains(got.Content[0].Text, rows[1].Content) {
			t.Fatalf("get_history(%s) = %+v, want %s", args, got, reason)
		}
	}
	reject(`{"conversationId":"other"}`, "unsupported argument")
	reject(`{"sessionId":"other"}`, "unsupported argument")
	reject(`{"cursor":"`+foreign.HistoryVersion+`"}`, "invalid history cursor")
	if err := db.Where("id = ?", "answer-6").Delete(&conversationschema.ConversationMessage{}).Error; err != nil {
		t.Fatal(err)
	}
	reject(nextPage, "history snapshot unavailable")
}

// Use the same messages request as agent switching. Each long reply fits on
// one page, but two replies exceed the history byte budget.
func checkHistorySnapshot(t *testing.T, db *gorm.DB, chat conversationschema.Conversation, read func(conversationschema.Conversation, string) message.ConversationHistoryPage) string {
	t.Helper()
	for i := 1; i <= 6; i++ {
		row := conversationschema.ConversationMessage{
			ID: fmt.Sprintf("answer-%d", i), SessionID: chat.ID, Role: message.ConversationMessageRoleAssistant,
			Content: strings.Repeat("x", 4500),
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	args := `{"view":"messages","limit":50}`
	var snapshot string
	for n := 1; n <= 6; n++ {
		page := read(chat, args)
		if n == 1 {
			snapshot = page.HistoryVersion
			late := conversationschema.ConversationMessage{ID: "later", SessionID: chat.ID, Role: message.ConversationMessageRoleUser, Content: "after snapshot"}
			if err := db.Create(&late).Error; err != nil {
				t.Fatal(err)
			}
		}
		if snapshot == "" || page.HistoryVersion != snapshot || page.Summary != "" || len(page.Messages) == 0 ||
			page.Messages[len(page.Messages)-1].ID != fmt.Sprintf("answer-%d", 7-n) {
			t.Fatalf("unexpected snapshot or messages on page %d: version=%q, count=%d", n, page.HistoryVersion, len(page.Messages))
		}
		if n == 6 {
			if page.HasMore || page.NextCursor != "" || len(page.Messages) != 3 || page.Messages[0].Content != "hello" || page.Messages[1].Content != "world" {
				t.Fatal("sixth page did not terminate with the original messages")
			}
			break
		}
		if len(page.Messages) != 1 || !page.HasMore || page.NextCursor == "" {
			t.Fatalf("missing continuation on page %d", n)
		}
		args = `{"view":"messages","limit":50,"cursor":"` + page.NextCursor + `"}`
	}
	return args
}

type toolResult struct {
	Tools   []struct{ Name string }
	Content []struct{ Text string }
	IsError bool
}
