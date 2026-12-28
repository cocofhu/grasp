package session

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

// steerChat is a gateChat whose running turn answers steers with status. A
// delivered steer ends the turn, as an agent finishing its answer would.
type steerChat struct {
	*gateChat
	status gateway.SteerStatus
	err    error
	mu     sync.Mutex
	steers []string
}

func (c *steerChat) Steer(_ context.Context, _ uint, text string, _ []blob.PromptImage) (gateway.SteerStatus, error) {
	c.mu.Lock()
	c.steers = append(c.steers, text)
	c.mu.Unlock()
	if c.err == nil && c.status == gateway.SteerDelivered {
		c.release()
	}
	return c.status, c.err
}

func (c *steerChat) steered() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.steers...)
}

func startSteerConversation(t *testing.T, chat conversationChatter) (*Service, string) {
	t.Helper()
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	conversation, _, _, _ := newConversationFixture(t, port, 3)
	return startSteerOn(t, conversation, chat)
}

func startSteerOn(t *testing.T, conversation *Service, chat conversationChatter) (*Service, string) {
	t.Helper()
	v, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sandbox ready", func() bool {
		row, err := conversation.Require(v.ID, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	conversation.SetChatterForTest(chat)
	return conversation, v.ID
}

// queueBehindRunningTurn starts "one" and queues "two"; it returns two's id.
func queueBehindRunningTurn(t *testing.T, conversation *Service, id string, gate *gateChat, picks ...messageapi.ReactAnnotation) string {
	t.Helper()
	if _, err := conversation.SendWithReferences(id, "alice", "one", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn running", func() bool { return gate.started() })
	if _, err := conversation.SendWithReferences(id, "alice", "two", nil, nil, picks...); err != nil {
		t.Fatal(err)
	}
	pending := conversation.lookup(id).sess.View().Pending
	if len(pending) != 1 {
		t.Fatalf("pending = %d", len(pending))
	}
	return pending[0].ID
}

func TestConversationSteerJoinsRunningTurn(t *testing.T) {
	chat := &steerChat{gateChat: newGateChat(true), status: gateway.SteerDelivered}
	conversation, id := startSteerConversation(t, chat)
	two := queueBehindRunningTurn(t, conversation, id, chat.gateChat)

	out, err := conversation.SteerQueued(context.Background(), id, "alice", two)
	if err != nil || out != turnqueue.SteerOutcomeJoined {
		t.Fatalf("steer = %q %v", out, err)
	}
	if got := chat.steered(); len(got) != 1 || got[0] != "two" {
		t.Fatalf("steered = %v", got)
	}
	waitFor(t, "session idle", func() bool { return conversation.lookup(id).sess.Ready() })
	if got := chat.snapshot(); len(got) != 1 {
		t.Fatalf("a joined message must not run as its own turn: %v", got)
	}
}

func TestConversationSteerFallsBackToInterrupt(t *testing.T) {
	for name, chat := range map[string]conversationChatter{
		"unsupported": &steerChat{gateChat: newGateChat(true), status: gateway.SteerUnsupported},
		"no steerer":  newGateChat(true),
	} {
		t.Run(name, func(t *testing.T) {
			gate, _ := chat.(*gateChat)
			if sc, ok := chat.(*steerChat); ok {
				gate = sc.gateChat
			}
			conversation, id := startSteerConversation(t, chat)
			two := queueBehindRunningTurn(t, conversation, id, gate)
			out, err := conversation.SteerQueued(context.Background(), id, "alice", two)
			if err != nil || out != turnqueue.SteerOutcomeNext {
				t.Fatalf("steer = %q %v", out, err)
			}
			waitFor(t, "second turn ran", func() bool { return gate.count() == 2 && conversation.lookup(id).sess.Ready() })
			if got := gate.snapshot(); got[1] != "two" {
				t.Fatalf("prompts = %v", got)
			}
		})
	}
}

// Input the agent hands back, or that fails to arrive, waits for the running
// turn instead of interrupting it: that turn's work is not thrown away.
func TestConversationSteerDeclinedWaitsForTheRunningTurn(t *testing.T) {
	for name, chat := range map[string]*steerChat{
		"declined": {gateChat: newGateChat(true), status: gateway.SteerDeclined},
		"failed":   {gateChat: newGateChat(true), status: gateway.SteerFailed, err: errors.New("broken pipe")},
	} {
		t.Run(name, func(t *testing.T) {
			conversation, id := startSteerConversation(t, chat)
			two := queueBehindRunningTurn(t, conversation, id, chat.gateChat)
			out, err := conversation.SteerQueued(context.Background(), id, "alice", two)
			if err != nil || out != turnqueue.SteerOutcomeQueued {
				t.Fatalf("steer = %q %v", out, err)
			}
			sess := conversation.lookup(id).sess
			if sess.CancelRequested() {
				t.Fatal("a declined steer must not interrupt the running turn")
			}
			items := sess.Snapshot().Items
			if len(items) != 1 || items[0]["id"] != two || items[0]["steer"] != string(turnqueue.SteerMarkQueued) {
				t.Fatalf("queue = %v", items)
			}
			chat.release()
			waitFor(t, "second turn ran", func() bool { return chat.count() == 2 && sess.Ready() })
			if got := chat.snapshot(); got[1] != "two" {
				t.Fatalf("prompts = %v", got)
			}
		})
	}
}

func TestConversationSteerKeepsPreparedInputAsOwnTurn(t *testing.T) {
	chat := &steerChat{gateChat: newGateChat(true), status: gateway.SteerDelivered}
	conversation, id := startSteerConversation(t, chat)
	two := queueBehindRunningTurn(t, conversation, id, chat.gateChat, messageapi.ReactAnnotation{Selector: "#a", Label: "button", URL: "http://localhost/"})
	if out, err := conversation.SteerQueued(context.Background(), id, "alice", two); err != nil || out != turnqueue.SteerOutcomeNext {
		t.Fatalf("steer = %q %v", out, err)
	}
	if got := chat.steered(); len(got) != 0 {
		t.Fatalf("an annotated message must not be steered: %v", got)
	}
	waitFor(t, "second turn ran", func() bool { return chat.count() == 2 && conversation.lookup(id).sess.Ready() })
}

func TestConversationSteerWaitsForAPreparingTurn(t *testing.T) {
	chat := &steerChat{gateChat: newGateChat(true), status: gateway.SteerDelivered}
	conversation, id := startSteerConversation(t, chat)
	two := queueBehindRunningTurn(t, conversation, id, chat.gateChat)
	c := conversation.lookup(id)
	c.mu.Lock()
	c.phase = ConversationPhasePreparing
	c.mu.Unlock()

	if out, err := conversation.SteerQueued(context.Background(), id, "alice", two); err != nil || out != turnqueue.SteerOutcomeNext {
		t.Fatalf("steer = %q %v", out, err)
	}
	if got := chat.steered(); len(got) != 0 {
		t.Fatalf("a turn that has not reached the agent cannot take a steer: %v", got)
	}
	chat.release()
	waitFor(t, "second turn ran", func() bool { return chat.count() == 2 && c.sess.Ready() })
	var stopped int64
	conversation.db.Model(&conversationschema.ConversationMessage{}).Where("session_id = ? AND status = ?", id, "stopped").Count(&stopped)
	if stopped != 0 {
		t.Fatalf("steering must not interrupt a preparing turn: %d stopped", stopped)
	}
}

// partialChat streams some reply, then ends cleanly once cancelled, as the
// bridge client does for an interrupted turn that already has output.
type partialChat struct{ started chan struct{} }

func (c *partialChat) ChatWithTimeout(ctx context.Context, _ uint, _ string, _ []blob.PromptImage, _ time.Duration, _ *messageapi.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	onEvent(json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"working on it"}}}}`))
	close(c.started)
	<-ctx.Done()
	return &tokens.TokenUsage{}, nil, nil
}

func (c *partialChat) Cancel(uint) {}

func TestConversationStoppedTurnKeepsPartialReplyAsStopped(t *testing.T) {
	chat := &partialChat{started: make(chan struct{})}
	conversation, id := startSteerConversation(t, chat)
	if _, err := conversation.SendWithReferences(id, "alice", "long task", nil, nil); err != nil {
		t.Fatal(err)
	}
	<-chat.started
	if err := cancelFixtureTurn(t, conversation, id, "alice", fixtureTurnID(t, conversation, id)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "session idle", func() bool { return conversation.lookup(id).sess.Ready() })
	var reply conversationschema.ConversationMessage
	if err := conversation.db.Where("session_id = ? AND role = ?", id, "assistant").First(&reply).Error; err != nil {
		t.Fatal(err)
	}
	if reply.Status != "stopped" || reply.Content != "working on it" {
		t.Fatalf("reply = %q %q", reply.Status, reply.Content)
	}
}

func TestConversationSteerByAssignedMessageID(t *testing.T) {
	chat := &steerChat{gateChat: newGateChat(true), status: gateway.SteerDelivered}
	defer chat.release()
	conversation, id := startSteerConversation(t, chat)
	if _, err := conversation.SendWithReferences(id, "alice", "one", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn running", func() bool { return chat.started() })
	// A standalone edit targets a waiter by the ID returned at admission.
	input := conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "now"}
	queued, err := conversation.QueueTurn(id, "alice", input)
	if err != nil || queued.UserMsgID == "" || queued.UserMsgID == input.ClientMessageID {
		t.Fatalf("queue = %+v %v", queued, err)
	}
	if out, err := conversation.SteerQueued(t.Context(), id, "alice", queued.UserMsgID); err != nil || out != turnqueue.SteerOutcomeJoined {
		t.Fatalf("send and steer = %q %v", out, err)
	}
	if _, err := conversation.QueueTurn(id, "bob", conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "x", Steer: true}); err == nil {
		t.Fatal("another user's session")
	}
	if _, err := conversation.SteerQueued(context.Background(), id, "alice", "missing"); err == nil {
		t.Fatal("unknown turn")
	}
	waitFor(t, "session idle", func() bool { return conversation.lookup(id).sess.Ready() })

	// An idle turn may finish before a separate queue edit can find it.
	// Use the inline submission receipt, including on retry after the drain.
	later := conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "later", Steer: true}
	if out, err := conversation.SubmitSteer(t.Context(), id, "alice", later); err != nil || out != turnqueue.SteerOutcomeNext {
		t.Fatalf("idle inline steer = %q %v", out, err)
	}
	waitFor(t, "idle turn ran", func() bool { return chat.count() == 2 && conversation.lookup(id).sess.Ready() })
	if out, err := conversation.SubmitSteer(t.Context(), id, "alice", later); err != nil || out != turnqueue.SteerOutcomeNext {
		t.Fatalf("replay after drain = %q %v", out, err)
	}
	if got := chat.snapshot(); !slices.Equal(got, []string{"one", "later"}) {
		t.Fatalf("unexpected turns: %v", got)
	}
	if got := chat.steered(); !slices.Equal(got, []string{"now"}) {
		t.Fatalf("unexpected steers: %v", got)
	}
}
