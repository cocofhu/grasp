package session

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

func TestConversationPreviewTranscriptKeepsLiveProcessBeforeTextAndQueue(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, db := newConversationFixture(t, port, 3)
	gate := newGateChat(true)
	conversation.SetChatterForTest(gate)
	view, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conversation.Close(context.Background(), view.ID, "alice") }()
	if _, err := conversation.SendWithReferences(view.ID, "alice", "first", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "active preview turn", func() bool { return gate.count() == 1 })
	chat := conversation.lookup(view.ID)
	chat.onAcp(json.RawMessage(`{"type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","content":{"text":"Thinking before a reply"}}}`))
	chat.onAcp(json.RawMessage(`{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"read-1","title":"read_file","status":"in_progress"}}`))
	if _, err := conversation.SendWithReferences(view.ID, "alice", "queued", nil, nil); err != nil {
		t.Fatal(err)
	}
	conversation.AppendSystem(view.ID, prompts.StatusRestarted, nil)
	rows, busy, err := conversation.PreviewTranscript(view.ID, "alice")
	if err != nil || !busy || len(rows) != 3 || rows[0].Content != "first" || rows[1].Role != "assistant" || rows[2].Role != "system" {
		t.Fatalf("live turn with queued message: %+v busy=%v err=%v", rows, busy, err)
	}
	if !strings.HasPrefix(rows[1].ID, "live:") || rows[1].Content != "" || len(rows[1].Events) != 2 {
		t.Fatalf("thought/tool-only turn was hidden: %+v", rows[1])
	}
	rows[1].Events[0][0] = '!'
	again, _, _ := conversation.PreviewTranscript(view.ID, "alice")
	if again[1].Events[0][0] == '!' {
		t.Fatal("snapshot mutated the active turn")
	}
	var queries atomic.Int32
	if err := db.Callback().Query().After("gorm:query").Register("preview-live-query-count", func(*gorm.DB) { queries.Add(1) }); err != nil {
		t.Fatal(err)
	}
	live, active := conversation.PreviewLiveReply(view.ID)
	if live == nil || !active || len(live.Events) != 2 || queries.Load() != 0 {
		t.Fatalf("live snapshot read persisted history: active=%v queries=%d reply=%+v", active, queries.Load(), live)
	}
	pending := conversation.PreviewPending(view.ID)
	if len(pending) != 1 || pending[0].Content != "queued" || queries.Load() != 0 {
		t.Fatalf("queue read history or lost the pending turn: %+v queries=%d", pending, queries.Load())
	}
	if err := db.Callback().Query().Remove("preview-live-query-count"); err != nil {
		t.Fatal(err)
	}
	if err := conversation.RemoveQueued(view.ID, "alice", pending[0].ID); err != nil {
		t.Fatal(err)
	}
	if len(conversation.PreviewPending(view.ID)) != 0 {
		t.Fatal("removed turn remained in public queue")
	}
	for _, text := range []string{"first queued", "second queued"} {
		if _, err := conversation.SendWithReferences(view.ID, "alice", text, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	pending = conversation.PreviewPending(view.ID)
	if err := conversation.ReorderQueued(view.ID, "alice", []string{pending[1].ID, pending[0].ID}); err != nil {
		t.Fatal(err)
	}
	if got := conversation.PreviewPending(view.ID); len(got) != 2 || got[0].Content != "second queued" || got[1].Content != "first queued" {
		t.Fatalf("public queue lost the server order: %+v", got)
	}
	if err := db.Create(&conversationschema.ConversationMessage{ID: "saved-reply", SessionID: view.ID, Role: "assistant", Content: "Saved"}).Error; err != nil {
		t.Fatal(err)
	}
	rows, _, err = conversation.PreviewTranscript(view.ID, "alice")
	if err != nil || len(rows) != 3 || rows[2].ID != "saved-reply" {
		t.Fatalf("finished reply duplicated during settlement: %+v %v", rows, err)
	}
}
