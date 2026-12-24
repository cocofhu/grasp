package session

import (
	"context"
	"encoding/json"
	"testing"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
)

func TestConversationReplyFoldsFramesLikeTheTurn(t *testing.T) {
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
	if _, err := conversation.SendWithReferences(view.ID, "alice", "go", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "active turn", func() bool { return gate.count() == 1 })
	chat := conversation.lookup(view.ID)
	for _, raw := range []string{
		`{"op":"queue_state","busy":true}`,
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"t0"}}}`,
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"text":"I'll run it.\n"}}}}`,
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"usage_update"}}}`,
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"text":"Now."}}}}`,
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"t1"}}}`,
		`{"op":"error","message":"not reply text"}`,
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"text":"Done"}}}}`,
	} {
		chat.onAcp(json.RawMessage(raw))
	}
	chat.mu.Lock()
	live := chat.reply.Text()
	chat.mu.Unlock()
	if want := "I'll run it.\nNow.\n\nDone"; live != want {
		t.Fatalf("live reply = %+v, want %q", live, want)
	}
}
