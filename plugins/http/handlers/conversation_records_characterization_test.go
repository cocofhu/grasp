package handlers_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

func TestM4ConversationRecordWritesAndExtras(t *testing.T) {
	hn := newHarness(t)

	stamp := time.Date(2025, time.January, 2, 10, 0, 0, 0, time.UTC)
	seedM4HTTPRows(t, hn,
		&conversationschema.Conversation{ID: "records-failed", UserID: "admin", Title: "Failed", AgentName: "records-agent",
			Status: sessionstate.Error, CreatedAt: stamp, UpdatedAt: stamp, LastActiveAt: &stamp,
			EnvSources: map[string]string{"REPOSITORY_Z": "repository", "CREDENTIAL": "credential", "REPOSITORY_A": "repository", "PLATFORM": "platform", "SYSTEM": "system", "AGENT": "agent"}},
		&conversationschema.Conversation{ID: "records-closed", UserID: "admin", Title: "Closed", AgentName: "records-agent",
			ProjectID: "records", SpaceID: "space", Status: sessionstate.Closed, CreatedAt: stamp, UpdatedAt: stamp, ClosedAt: &stamp},
		&conversationschema.Conversation{ID: "records-side", UserID: "admin", SourceSessionID: "records-closed", AgentName: "records-agent",
			ProjectID: "records", SpaceID: "space", Status: sessionstate.Closed, CreatedAt: stamp, UpdatedAt: stamp, ClosedAt: &stamp},
		&conversationschema.Conversation{ID: "records-running", UserID: "admin", Title: "Running", AgentName: "records-agent",
			Status: sessionstate.Running, CreatedAt: stamp, UpdatedAt: stamp, LastActiveAt: &stamp},
		&conversationschema.Conversation{ID: "records-foreign", UserID: "another", Title: "Foreign", AgentName: "records-agent", Status: sessionstate.Error,
			CreatedAt: stamp, UpdatedAt: stamp},
		&conversationschema.ConversationMessage{ID: "records-closed-message", SessionID: "records-closed", Role: message.ConversationMessageRoleUser,
			Content: "Existing history", CreatedAt: stamp},
	)
	const sessions = "/api/conversations"
	c := newM4HTTPContract(t, hn)
	failed, closed := sessions+"/records-failed", sessions+"/records-closed"
	if res := hn.do(http.MethodPost, sessions, map[string]string{"agentName": "no-records-agent"}); res.Code != http.StatusBadRequest {
		t.Fatalf("missing project returned %d", res.Code)
	}
	res := hn.do(http.MethodPost, "/api/projects", map[string]string{"requestId": "03d25d1b-09a2-4822-803f-42cfc5fd258a", "name": "Records"})
	var project struct{ ID string }
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &project) != nil || project.ID == "" {
		t.Fatalf("create project: %d %s", res.Code, res.Body.String())
	}
	for _, id := range []string{"  ", strings.Repeat("x", 129)} {
		response := hn.do(http.MethodPost, sessions, map[string]string{"agentName": "no-records-agent", "projectId": project.ID, "requestId": id})
		var body struct{ Code string }
		if response.Code != http.StatusBadRequest || json.Unmarshal(response.Body.Bytes(), &body) != nil || body.Code != "invalid_request_body" {
			t.Fatalf("invalid conversation request ID returned %d %s", response.Code, response.Body.String())
		}
	}
	c.request("create_missing_agent", http.MethodPost, sessions, map[string]any{"projectId": project.ID, "agentName": "no-records-agent"}, http.StatusBadRequest)
	bad := httptest.NewRequest(http.MethodPost, sessions, nil)
	bad.Header.Set("Content-Type", "application/json")
	bad.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, bad)
	c.record("create_invalid_body", w, http.StatusBadRequest)
	c.request("env_owner", http.MethodGet, failed+"/env", nil, http.StatusOK)
	c.request("env_empty", http.MethodGet, closed+"/env", nil, http.StatusOK)
	c.request("env_foreign", http.MethodGet, sessions+"/records-foreign/env", nil, http.StatusNotFound)
	c.request("resources_no_sandbox", http.MethodGet, failed+"/resources", nil, http.StatusOK)
	c.request("resources_foreign", http.MethodGet, sessions+"/records-foreign/resources", nil, http.StatusNotFound)
	c.request("delete_running", http.MethodDelete, sessions+"/records-running", nil, http.StatusConflict)
	c.request("delete_foreign", http.MethodDelete, sessions+"/records-foreign", nil, http.StatusNotFound)
	c.request("delete_closed", http.MethodDelete, closed, nil, http.StatusOK)
	c.request("delete_again", http.MethodDelete, closed, nil, http.StatusNotFound)
	if res := hn.do(http.MethodGet, sessions+"/records-side", nil); res.Code != http.StatusNotFound {
		t.Fatalf("expected the side chat to be gone, got %d", res.Code)
	}
	var oldMessage conversationschema.ConversationMessage
	if err := hn.db.First(&oldMessage, "id = ?", "records-closed-message").Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("deleted session retained its old message: %v", err)
	}

	c.assertGolden("conversation_m4_records_contract.json")
}

func TestConversationResourcesWithoutArtifactProvider(t *testing.T) {
	hn := newHarness(t)
	hn.h.SessionArtifacts = nil
	seedM4HTTPRows(t, hn, &conversationschema.Conversation{
		ID: "chat-no-artifacts", UserID: "admin", AgentName: "records-agent",
		Status: sessionstate.Closed, CreatedAt: time.Now(),
	})
	response := hn.do(http.MethodGet, "/api/conversations/chat-no-artifacts/resources", nil)
	var data struct {
		SessionID string            `json:"sessionId"`
		Artifacts []json.RawMessage `json:"artifacts"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &data) != nil ||
		data.SessionID != "chat-no-artifacts" || data.Artifacts == nil || len(data.Artifacts) != 0 {
		t.Fatalf("unexpected resources without an artifact provider: %d %s", response.Code, response.Body.String())
	}
}
