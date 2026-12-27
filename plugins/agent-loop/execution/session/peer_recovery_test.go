package session

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

func TestPeerDispatchesOrdinaryInputOnceAfterWake(t *testing.T) {
	var sent atomic.Int32
	bridge, port := sandboxtest.ACPServerFramesOnChat(t, func([]byte) { sent.Add(1) },
		map[string]any{"type": "prompt_begin"},
		map[string]any{"type": "session_update", "update": map[string]any{
			"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "done"},
		}},
		map[string]any{"type": "prompt_done", "stopReason": "end_turn"})
	defer bridge.Close()
	s, row := readySourceAt(t, port)
	gate := &pausedHandoff{s.sbx, make(chan struct{}), make(chan struct{})}
	release := sync.OnceFunc(func() { close(gate.release) })
	defer release()
	old := New(s.db, gate, s.agents, s.repositories)
	old.SetProjects(s.projects, s.env)
	input := conversationopsapi.TurnInput{ClientMessageID: "same-key", Text: "prepare report"}
	first, err := old.QueueTurn(row.ID, row.UserID, input)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first worker never started waking the sandbox")
	}
	leaveAbandonedHead(t, old, row.ID)
	peer, env := newSiblingController(t, s)
	peer.RestoreQueuedTurns()
	waitFor(t, "successor completed", peer.findQueue(row.ID).Idle)
	release()
	waitFor(t, "previous owner retired", old.findQueue(row.ID).Idle)
	for _, sb := range []*SandboxService{env, s.env.(*SandboxService)} {
		if c := sb.SessionClient(row.ID); c != nil {
			c.Close()
		}
	}
	retry, err := peer.QueueTurn(row.ID, row.UserID, input)
	if err != nil || retry.UserMsgID != first.UserMsgID {
		t.Fatal(retry, err)
	}
	rows, err := peer.Messages(row.ID, row.UserID)
	if err != nil || sent.Load() != 1 || len(rows) != 2 || rows[0].ID != first.UserMsgID ||
		rows[1].TurnID != first.UserMsgID || rows[1].Status != messageapi.ConversationMessageStatusOK || rows[1].Content != "done" {
		t.Fatalf("sends=%d messages=%+v err=%v", sent.Load(), rows, err)
	}
}

func TestPeerCancelsDirectInputDuringWake(t *testing.T) {
	s, row := readySource(t)
	gate := &pausedHandoff{s.sbx, make(chan struct{}), make(chan struct{})}
	release := sync.OnceFunc(func() { close(gate.release) })
	defer release()
	owner := New(s.db, gate, s.agents, s.repositories)
	owner.SetProjects(s.projects, s.env)
	agent := newRestoreChat(false)
	owner.SetChatterForTest(agent)
	ack, err := owner.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "cancel me"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not reach wake")
	}
	if err := cancelFixtureTurn(t, s, row.ID, row.UserID, ack.UserMsgID); err != nil {
		t.Fatal(err)
	}
	restarted, _ := newSiblingController(t, s)
	restarted.SetChatterForTest(agent)
	restarted.RestoreQueuedTurns()
	if q := restarted.findQueue(row.ID); q != nil {
		waitFor(t, "settle cancelled prompt", q.Idle)
	}
	release()
	waitFor(t, "original owner retired", owner.findQueue(row.ID).Idle)
	states, err := restarted.TurnStates(t.Context(), row.ID, row.UserID, []string{ack.UserMsgID})
	if err != nil || states[ack.UserMsgID] != conversationapi.TurnStopped || len(agent.seen()) != 0 {
		t.Fatalf("states=%v calls=%v error=%v", states, agent.seen(), err)
	}
}

type closedGuest struct{ sandboxops.ProjectRuntime }

func (closedGuest) CloseChat(context.Context, conversationapi.ChatBinding) error { return nil }

func TestObserverExitsWhenPeerDeletesSession(t *testing.T) {
	s, row, guest := savedGuestOperation(t, gateway.ErrResumePending, "")
	peer := New(s.db, s.sbx, s.agents, s.repositories)
	peer.SetProjects(s.projects, closedGuest{guest.ProjectRuntime})
	s.RestoreQueuedTurns()
	unblock := sync.OnceFunc(func() { close(guest.proceed) })
	defer unblock()
	select {
	case <-guest.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("observer did not attach")
	}
	if _, err := peer.Close(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	if err := peer.Delete(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	unblock()
	waitFor(t, "observer retired", s.findQueue(row.ID).Idle)
	if n, _ := pendingTurnCount(t, peer, row.ID); n != 0 || s.ActiveCount() != 0 {
		t.Fatalf("pending=%d active=%d", n, s.ActiveCount())
	}
}

func TestObserverExitsAfterPeerTakesClaim(t *testing.T) {
	s, row, first := savedGuestOperation(t, gateway.ErrResumePending, "")
	unblock := sync.OnceFunc(func() { close(first.proceed) })
	defer unblock()
	s.RestoreQueuedTurns()
	select {
	case <-first.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first observer did not attach")
	}
	second := &recoveringGuest{ProjectRuntime: first.ProjectRuntime, entered: make(chan string, 1), proceed: make(chan struct{})}
	release := sync.OnceFunc(func() { close(second.proceed) })
	defer release()
	peer := New(s.db, s.sbx, s.agents, s.repositories)
	leaveAbandonedHead(t, s, row.ID)
	peer.SetProjects(s.projects, second)
	peer.RestoreQueuedTurns()
	select {
	case <-second.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("successor did not attach")
	}
	unblock()
	waitFor(t, "superseded observer retired", s.findQueue(row.ID).Idle)
	if n, active := pendingTurnCount(t, peer, row.ID); n != 1 || active != 1 || len(first.entered) != 0 {
		t.Fatalf("successor lost claim or old observer reattached: %d/%d, reconnects=%d", n, active, len(first.entered))
	}
	release()
	waitFor(t, "successor completed", peer.findQueue(row.ID).Idle)
}
