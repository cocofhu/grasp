package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/kernel/i18n"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

func TestConversationHistoryIsolatesCurrentContextAndCursor(t *testing.T) {
	history, db, scope := conversationHistoryFixture(t)
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", scope.SessionID).Update("context_id", "current").Error; err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 10, 28, 1, 0, 0, 0, time.UTC)
	rows := []conversationschema.ConversationMessage{
		{ID: "archived-turn", ContextID: "archived", Role: "user", Content: "archived instruction", CreatedAt: start.Add(time.Second)},
		{ID: "visible-1", ContextID: "current", Role: "user", Content: "current instruction", CreatedAt: start},
		{ID: "visible-2", ContextID: "current", Role: "assistant", Content: "current reply", CreatedAt: start.Add(2 * time.Second)},
	}
	for i := range rows {
		rows[i].SessionID = scope.SessionID
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	request := mcp.ConversationHistoryRequest{Language: i18n.EN, View: messageapi.ConversationHistoryViewSummary, Limit: 1}
	first, err := history.ReadConversationHistory(t.Context(), scope.SessionID, request)
	if err != nil || len(first.Messages) != 1 || first.Messages[0].ID != "visible-2" || !first.HasMore || first.NextCursor == "" {
		t.Fatalf("first current-context page: %+v, %v", first, err)
	}
	body, err := json.Marshal(first)
	if err != nil || !strings.Contains(string(body), "current instruction") || strings.Contains(string(body), "archived") {
		t.Fatalf("summary crosses the context boundary: %s, %v", body, err)
	}
	request.Cursor = first.NextCursor
	second, err := history.ReadConversationHistory(t.Context(), scope.SessionID, request)
	if err != nil || len(second.Messages) != 1 || second.Messages[0].ID != "visible-1" || second.HasMore || second.HistoryVersion != first.HistoryVersion {
		t.Fatalf("second current-context page: %+v, %v", second, err)
	}
	request.Cursor = encodeConversationCursor(conversationCursor{
		Version: 1, SessionID: scope.SessionID, SnapshotID: "visible-2", BeforeID: "archived-turn",
	})
	if _, err := history.ReadConversationHistory(t.Context(), scope.SessionID, request); err == nil || err.Error() != "history cursor unavailable" {
		t.Fatalf("cursor from another context returned %v", err)
	}
}
