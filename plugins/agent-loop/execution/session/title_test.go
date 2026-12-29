package session

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

type titledChat struct {
	started chan struct{}
	resume  chan struct{}
}

func (c titledChat) Cancel(uint) {}
func (c titledChat) ChatWithTimeout(ctx context.Context, _ uint, _ string, _ []blob.PromptImage, _ time.Duration, _ *messageapi.ChatExecution, emit func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	close(c.started)
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-c.resume:
	}
	emit(json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"session_info_update","title":"Review the build"}}}`))
	emit(json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"done"}}}}`))
	return &tokens.TokenUsage{}, nil, nil
}

func TestNativeConversationTitle(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	svc, _, _, _ := newConversationFixture(t, port, 3)
	v, err := svc.Create(t.Context(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, svc, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sandbox ready", func() bool {
		row, err := svc.Require(v.ID, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	chat := titledChat{make(chan struct{}), make(chan struct{})}
	svc.SetChatterForTest(chat)
	if _, err := svc.SendWithReferences(v.ID, "alice", "Check CI。Then fix it.", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chat.started:
	case <-time.After(10 * time.Second):
		t.Fatal("prompt was not dispatched")
	}
	row, err := svc.Require(v.ID, "alice")
	close(chat.resume)
	if err != nil || row.Title != "Check CI。" {
		t.Fatalf("provisional title: %+v %v", row, err)
	}
	waitFor(t, "native title", func() bool {
		row, err := svc.Require(v.ID, "alice")
		return err == nil && row.Title == "Review the build"
	})
}
