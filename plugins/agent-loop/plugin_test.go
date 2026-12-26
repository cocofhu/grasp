package agentloop_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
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
		Status: sessionstate.Running, ChatID: "first", ToolToken: host.NewToken(),
	}
	if err := db.Create(&chat).Error; err != nil {
		t.Fatal(err)
	}
	msg := conversationschema.ConversationMessage{ID: "message", SessionID: chat.ID, Role: message.ConversationMessageRoleUser, Content: "hello"}
	if err := db.Create(&msg).Error; err != nil {
		t.Fatal(err)
	}

	h := mcptest.NewHost(nil)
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

	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	const call = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_history","arguments":{"view":"messages"}}}`
	post := func(body string) toolResult {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", strings.NewReader(body))
		h.ServeSessionHTTP(w, r, chat.ID, chat.ToolToken)
		var response struct{ Result *toolResult }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Result == nil {
			t.Fatalf("MCP response %d: %s", w.Code, w.Body)
		}
		return *response.Result
	}
	if tools := post(list).Tools; len(tools) != 1 || tools[0].Name != "get_history" {
		t.Fatalf("tools/list = %v", tools)
	}
	got := post(call)
	var page host.ConversationHistoryPage
	if got.IsError || len(got.Content) != 1 || json.Unmarshal([]byte(got.Content[0].Text), &page) != nil ||
		page.ConversationID != chat.ID || len(page.Messages) != 1 || page.Messages[0].Content != msg.Content {
		t.Fatalf("get_history = %+v", got)
	}

	h.SetActiveSession(chat.ID, agent.Capabilities)
	agent.Capabilities = nil
	if err := agents.Save(agent); err != nil {
		t.Fatal(err)
	}
	if caps, ok := out.SessionSource(chat.ID); !ok || caps != nil || len(post(list).Tools) != 0 || !post(call).IsError {
		t.Fatal("revoked tools remained available through local grants")
	}
	current, err := stores.Turns.Active.Load(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	next := *current
	next.ChatID, next.ToolToken = "second", host.NewToken()
	if ok, err := stores.Turns.Active.TransitionChat(t.Context(), current, &next); err != nil || !ok {
		t.Fatalf("transition chat: changed=%v, err=%v", ok, err)
	}
	if h.AuthorizeSession(chat.ID, chat.ToolToken) || !h.AuthorizeSession(chat.ID, next.ToolToken) {
		t.Fatal("the bearer did not follow the new chat incarnation")
	}
	membership = errors.New("membership revoked")
	if _, ok := out.SessionSource(chat.ID); ok || h.AuthorizeSession(chat.ID, next.ToolToken) {
		t.Fatal("session still active after membership revocation")
	}
}

type toolResult struct {
	Tools   []struct{ Name string }
	Content []struct{ Text string }
	IsError bool
}
