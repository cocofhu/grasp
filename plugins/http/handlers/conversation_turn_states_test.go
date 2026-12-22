package handlers_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func assertTurnStates(t *testing.T, w *httptest.ResponseRecorder, want map[string]string) {
	t.Helper()
	var result struct{ TurnStates map[string]string }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !maps.Equal(result.TurnStates, want) {
		t.Fatalf("turn states status=%d got=%v want=%v", w.Code, result.TurnStates, want)
	}
}

func TestConversationTurnStates(t *testing.T) {
	hn := newHarness(t)
	hn.h.Conversation = sessionapp.New(hn.db, hn.sandboxService(), hn.h.Agents, nil)
	const id = "turn-states"
	const url = "/api/conversations/" + id
	seedM4HTTPRows(t, hn, &conversationschema.Conversation{ID: id, UserID: "admin", Status: models.ConversationStatusRunning}, &conversationschema.Conversation{ID: "another", UserID: "someone", Status: models.ConversationStatusRunning},
		&conversationschema.ConversationMessage{SessionID: id, ID: "a", Role: models.ConversationMessageRoleUser},
		&conversationschema.ConversationMessage{SessionID: id, ID: "reply:a", TurnID: "a", Role: models.ConversationMessageRoleAssistant, Status: models.ConversationMessageStatusOK},
		&conversationschema.ConversationMessage{SessionID: id, ID: "b", Role: models.ConversationMessageRoleUser, Status: models.ConversationMessageStatusFailed},
		&conversationschema.ConversationMessage{SessionID: id, ID: "reply:b", TurnID: "b", Role: models.ConversationMessageRoleAssistant},
		&conversationschema.ConversationMessage{SessionID: id, ID: "reply:c", TurnID: "c", Role: models.ConversationMessageRoleAssistant, Status: models.ConversationMessageStatusStopped},
		&conversationschema.ConversationMessage{SessionID: id, ID: "reply:d", TurnID: "d", Role: models.ConversationMessageRoleAssistant},
		&conversationschema.ConversationMessage{SessionID: "another", ID: "other", Role: models.ConversationMessageRoleUser, Status: models.ConversationMessageStatusFailed})
	assertTurnStates(t, hn.do(http.MethodGet, url+"?turnId=a&turnId=b&turnId=c&turnId=d&turnId=other", nil), map[string]string{"a": "succeeded", "b": "failed", "c": "stopped", "d": "recorded", "other": "absent"})
	if w := hn.do(http.MethodGet, "/api/conversations/another?turnId=other", nil); w.Code != http.StatusNotFound {
		t.Fatalf("other user: %d", w.Code)
	}
	for _, query := range []string{"?turnId=", "?turnId=" + strings.Repeat("x", 192), "?turnId=x" + strings.Repeat("&turnId=x", 32)} {
		if w := hn.do(http.MethodGet, url+query, nil); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid request: %d", w.Code)
		}
	}
}
