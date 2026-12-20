package session

import (
	"context"
	"errors"
	"net/http"
	"testing"

	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
)

func TestConversationPreviewCancelTargetsCurrentTurnAndPreservesPolicy(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, _ := newConversationFixture(t, port, 3)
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
	waitFor(t, "active preview", func() bool { return gate.count() == 1 })
	first := conversation.PreviewActiveTurnID(view.ID)
	if first == "" {
		t.Fatal("active ID missing")
	}
	if _, err := conversation.SendWithReferences(view.ID, "alice", "queued", nil, nil); err != nil {
		t.Fatal(err)
	}
	if conversation.CancelPreviewTurn(view.ID, "bob", first) == nil {
		t.Fatal("wrong owner cancelled")
	}
	var stale *ConversationError
	if err := conversation.CancelPreviewTurn(view.ID, "alice", "stale"); !errors.As(err, &stale) || stale.Status != http.StatusConflict {
		t.Fatalf("stale: %v", err)
	}
	if conversation.PreviewActiveTurnID(view.ID) != first || len(conversation.PreviewPending(view.ID)) != 1 {
		t.Fatal("stale request mutated queue")
	}
	if err := conversation.CancelPreviewTurn(view.ID, "alice", first); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "preview cancelled", func() bool { return conversation.PreviewActiveTurnID(view.ID) == "" })
	if len(conversation.PreviewPending(view.ID)) != 0 || gate.count() != 1 {
		t.Fatal("Conversation stop did not clear pending turns")
	}
	if _, err := conversation.SendWithReferences(view.ID, "alice", "next", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "next preview", func() bool { return gate.count() == 2 })
	if conversation.CancelPreviewTurn(view.ID, "alice", first) == nil || conversation.PreviewActiveTurnID(view.ID) == first {
		t.Fatal("late cancel affected next turn")
	}
}
