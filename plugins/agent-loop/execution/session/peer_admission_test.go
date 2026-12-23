package session

import (
	"slices"
	"sync"
	"testing"
	"time"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func TestDrainingReplySurvivesPeerCloseAndStartup(t *testing.T) {
	t.Run("close on peer", func(t *testing.T) { checkPeerReplyDrain(t, true) })
	t.Run("startup while closing", func(t *testing.T) { checkPeerReplyDrain(t, false) })
}

func checkPeerReplyDrain(t *testing.T, remote bool) {
	owner, row := readySource(t)
	closer := owner
	if remote {
		closer, _ = newSiblingController(t, owner)
		closer.RestoreQueuedTurns()
	}
	chat := drainingChat{entered: make(chan struct{}), release: make(chan struct{})}
	finish := sync.OnceFunc(func() { close(chat.release) })
	defer finish()
	owner.SetChatterForTest(chat)
	if _, err := owner.SendWithReferences(row.ID, row.UserID, "hold", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chat.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("missing writer")
	}
	if _, err := closer.Close(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	if !remote {
		peer, _ := newSiblingController(t, owner)
		peer.RestoreQueuedTurns()
	}
	if n, active := pendingTurnCount(t, owner, row.ID); n != 1 || active != 1 {
		t.Fatalf("draining writer lost its claim %d/%d", n, active)
	}
	finish()
	waitFor(t, "writer drained", owner.findQueue(row.ID).Idle)
	msgs, err := owner.Messages(row.ID, row.UserID)
	if err != nil || len(msgs) != 2 || msgs[1].Status != messageapi.ConversationMessageStatusStopped || msgs[1].Content != "partial answer" {
		t.Fatalf("lost partial reply: %+v %v", msgs, err)
	}
	if n, _ := pendingTurnCount(t, owner, row.ID); n != 0 {
		t.Fatal("queue did not drain")
	}
}

func TestPeerAdmissionToActiveWorker(t *testing.T) {
	for _, watch := range []bool{false, true} {
		name := "cold"
		if watch {
			name = "subscribed"
		}
		t.Run(name, func(t *testing.T) { checkPeerAdmission(t, watch) })
	}
}

func checkPeerAdmission(t *testing.T, watch bool) {
	chat := &steerChat{gateChat: newGateChat(true), status: gateway.SteerDelivered}
	defer chat.release()
	owner, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, owner)
	peer.RestoreQueuedTurns()
	if _, err := owner.SendWithReferences(id, "alice", "first", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first prompt", chat.started)
	if watch {
		_, stop, err := peer.Subscribe(id, "alice", -1, "")
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
	}
	next := conversationopsapi.TurnInput{ClientMessageID: "normal", Text: "second"}
	ack, err := peer.QueueTurn(id, "alice", next)
	if err != nil || ack.UserMsgID == "" || ack.Waiting != 1 {
		t.Fatalf("peer input %+v, %v", ack, err)
	}
	again, err := owner.QueueTurn(id, "alice", next)
	if err != nil || again.UserMsgID != ack.UserMsgID {
		t.Fatalf("owner retry %+v, %v", again, err)
	}
	steer := conversationopsapi.TurnInput{ClientMessageID: "inline", Text: "add now"}
	for _, svc := range []*Service{peer, owner} {
		out, err := svc.SubmitSteer(t.Context(), id, "alice", steer)
		if err != nil || out != turnqueue.SteerOutcomeJoined {
			t.Fatalf("inline input %q, %v", out, err)
		}
	}
	waitFor(t, "drain", owner.findQueue(id).Idle)
	if prompts := chat.snapshot(); len(prompts) != 2 || !slices.Equal(chat.steered(), []string{"add now"}) {
		t.Fatalf("prompts %v steers %v", prompts, chat.steered())
	}
}
