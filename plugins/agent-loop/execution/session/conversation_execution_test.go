package session

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

type executionSnapshotChat struct {
	started chan struct{}
	release chan struct{}
	fail    bool
}

func (g *executionSnapshotChat) ChatWithTimeout(ctx context.Context, _ uint, _ string, _ []blob.PromptImage, _ time.Duration, _ *messageapi.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	close(g.started)
	onEvent(json.RawMessage(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"kept reply"}}`))
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-g.release:
	}
	if g.fail {
		return nil, nil, errors.New("fixture turn failed")
	}
	return &tokens.TokenUsage{InputTokens: 7}, nil, nil
}

func (*executionSnapshotChat) Cancel(uint) {}

func TestConversationExecutionSnapshotSurvivesSelectionChangesAndFailures(t *testing.T) {
	for _, status := range []string{"ok", "failed", "stopped"} {
		t.Run(status, func(t *testing.T) { checkExecutionSnapshot(t, status) })
	}
}

func readTurnExecution(t *testing.T, frames <-chan turnqueue.Event) *messageapi.ChatExecution {
	t.Helper()
	var execution *messageapi.ChatExecution
	deadline := time.After(3 * time.Second)
	for execution == nil {
		select {
		case frame := <-frames:
			if frame.Event == string(ConversationEventExecution) {
				execution, _ = frame.Payload["execution"].(*messageapi.ChatExecution)
			}
		case <-deadline:
			t.Fatal("aligned execution frame missing")
		}
	}
	if execution.AgentName != "agentA" || execution.Backend != "cursor" || execution.ConfigurationID != "sandbox-fixture" || execution.ModelID != "primary" || execution.StartedAt.IsZero() {
		t.Fatalf("execution = %+v", execution)
	}
	return execution
}

func TestMessageWithoutModelRunHasNoExecution(t *testing.T) {
	db := newTestDB(t)
	message := conversationschema.ConversationMessage{ID: "no-execution", SessionID: "manual", Role: "user", Content: "input"}
	if err := db.Create(&message).Error; err != nil {
		t.Fatal(err)
	}
	var loaded conversationschema.ConversationMessage
	if err := db.First(&loaded, "id = ?", message.ID).Error; err != nil || loaded.Execution != nil {
		t.Fatal("message acquired unexpected execution metadata")
	}
}

func checkExecutionSnapshot(t *testing.T, status string) {
	t.Helper()
	bound := make(chan struct{})
	acp, port := fakeACPServerWithConnectGate(t, bound)
	defer acp.Close()
	conversation, _, _, db := newConversationFixture(t, port, 3)
	insertConversationModelConfig(t, db)
	view, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	// Create saves the sandbox ID that the ready callback uses to find the session.
	close(bound)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conversation.Close(context.Background(), view.ID, "alice") }()
	waitFor(t, "running snapshot sandbox", func() bool {
		row, err := conversation.Require(view.ID, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	gate := &executionSnapshotChat{started: make(chan struct{}), release: make(chan struct{}), fail: status == "failed"}
	conversation.SetChatterForTest(gate)
	frames, unsubscribe, err := conversation.Subscribe(view.ID, "alice", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	if _, err := conversation.SendWithReferences(view.ID, "alice", "test route metadata", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-gate.started:
	case <-time.After(5 * time.Second):
		t.Fatal("turn did not start")
	}
	execution := readTurnExecution(t, frames)
	// This selection is for the following turn. It must not relabel the
	// active response or change its reload representation.
	if _, err := conversation.SetCurrentModelRouteSettings(context.Background(), view.ID, "alice", nil, new("aux2"), nil, nil); err != nil {
		t.Fatal(err)
	}
	replayed, unReplay, err := conversation.Subscribe(view.ID, "alice", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	first := <-replayed
	unReplay()
	if first.Event != turnqueue.EventQueueState || !reflect.DeepEqual(first.Payload["execution"], execution) {
		t.Fatal("active reconnect snapshot lost the original execution")
	}
	if status == "stopped" {
		if err := cancelFixtureTurn(t, conversation, view.ID, "alice", fixtureTurnID(t, conversation, view.ID)); err != nil {
			t.Fatal(err)
		}
	} else {
		close(gate.release)
	}
	var reply conversationschema.ConversationMessage
	waitFor(t, "persisted execution snapshot", func() bool {
		var messages []conversationschema.ConversationMessage
		messages, _ = conversation.Messages(view.ID, "alice")
		for _, message := range messages {
			if message.Role == "assistant" {
				reply = message
				return true
			}
		}
		return false
	})
	if string(reply.Status) != status || !reflect.DeepEqual(reply.Execution, execution) {
		t.Fatalf("persisted status/execution = %s %+v", reply.Status, reply.Execution)
	}
	if err := db.Model(&modelconfigtest.Configuration{}).Where("id = ?", "sandbox-fixture").Update("backend", "claude_code").Error; err != nil {
		t.Fatal(err)
	}
	var reloaded conversationschema.ConversationMessage
	if err := db.First(&reloaded, "id = ?", reply.ID).Error; err != nil || !reflect.DeepEqual(reloaded.Execution, execution) {
		t.Fatal("later configuration edit relabeled the saved execution")
	}
}
