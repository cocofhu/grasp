package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestM4ConversationHTTPContract(t *testing.T) {
	hn := newHarness(t)

	stamp := time.Date(2025, time.January, 2, 10, 0, 0, 0, time.UTC)
	closedAt := stamp.Add(time.Hour)
	seedM4HTTPRows(t, hn,
		&conversationschema.Conversation{ID: "conversation-running", UserID: "admin", Title: "Running session", AgentName: "fixture-agent",
			Status: sessionstate.Running, CreatedAt: stamp, UpdatedAt: stamp.Add(2 * time.Hour), LastActiveAt: &stamp},
		&conversationschema.Conversation{ID: "conversation-closed", UserID: "admin", Title: "Closed session", AgentName: "fixture-agent",
			Status: sessionstate.Closed, CreatedAt: stamp, UpdatedAt: closedAt, ClosedAt: &closedAt},
		&conversationschema.Conversation{ID: "conversation-foreign", UserID: "other-user", Title: "Foreign session", AgentName: "fixture-agent",
			Status: sessionstate.Running, CreatedAt: stamp, UpdatedAt: stamp.Add(3 * time.Hour)},
		&conversationschema.ConversationMessage{ID: "message-a", SessionID: "conversation-running", TurnID: "turn-a", Role: message.ConversationMessageRoleUser,
			Content: "Show the plan.", CreatedAt: stamp},
		&conversationschema.ConversationMessage{ID: "message-b", SessionID: "conversation-running", TurnID: "turn-a", Role: message.ConversationMessageRoleAssistant,
			Content: "First review the draft.", CreatedAt: stamp.Add(time.Minute)},
	)
	c := newM4HTTPContract(t, hn)
	const sessions = "/api/conversations"
	running := sessions + "/conversation-running"
	closed := sessions + "/conversation-closed"
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, sessions, nil))
	c.record("list_requires_session", w, http.StatusUnauthorized)
	c.request("list_owned", http.MethodGet, sessions, nil, http.StatusOK)
	c.request("list_active", http.MethodGet, sessions+"?status=active", nil, http.StatusOK)
	c.request("get_owned", http.MethodGet, running, nil, http.StatusOK)
	c.request("get_foreign", http.MethodGet, sessions+"/conversation-foreign", nil, http.StatusNotFound)
	c.request("get_missing", http.MethodGet, sessions+"/conversation-missing", nil, http.StatusNotFound)
	c.request("messages_default", http.MethodGet, running+"/messages", nil, http.StatusOK)
	c.request("messages_first_page", http.MethodGet, running+"/messages?limit=1", nil, http.StatusOK)
	c.request("messages_empty_page", http.MethodGet, closed+"/messages?limit=1", nil, http.StatusOK)
	c.request("rename_empty", http.MethodPatch, running, map[string]string{"title": "  "}, http.StatusBadRequest)
	before := time.Now()
	renamed := c.request("rename", http.MethodPatch, running, map[string]string{"title": "  Retitled session  "}, http.StatusOK)
	after := time.Now()
	var row conversationschema.Conversation
	if err := hn.db.First(&row, "id = ?", "conversation-running").Error; err != nil || row.Title != "Retitled session" || row.Status != sessionstate.Running {
		t.Fatalf("persisted Conversation rename title=%q status=%q error=%v", row.Title, row.Status, err)
	}
	m4HTTPRequestTime(t, renamed, "updatedAt", row.UpdatedAt, before, after)
	c.assertGolden("conversation_m4_http_contract.json")
}
