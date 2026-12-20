package handlers_test

import (
	"net/http"
	"testing"

	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	sessionapp "github.com/cocofhu/grasp/internal/conversationops/session"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/repositories"
)

func TestConversationSteerEndpoints(t *testing.T) {
	hn := newHarness(t)
	hn.h.Conversation = sessionapp.New(hn.db, nil, hn.h.Agents, repositories.New(hn.db, nil, nil))
	if err := hn.db.Create(&conversationschema.Conversation{ID: "closed", UserID: "admin", Status: models.ConversationStatusClosed}).Error; err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/conversations/missing/queue/t1/steer", "/api/conversations/closed/queue/t1/steer"} {
		if res := hn.do(http.MethodPost, path, nil); res.Code != http.StatusNotFound {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body)
		}
	}
	res := hn.do(http.MethodPost, "/api/conversations/missing/turns", map[string]any{"text": "x", "steer": true})
	if res.Code != http.StatusNotFound {
		t.Fatalf("steered send to a missing session: %d %s", res.Code, res.Body)
	}
}
