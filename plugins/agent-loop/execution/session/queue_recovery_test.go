package session

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// After an owner exit, let B read the unfinished input before another
// controller cancels it, then let B attempt to claim the stale snapshot.
func TestCancelHandoffAfterRecoveryRead(t *testing.T) {
	s, src := readySource(t)
	setGrants(t, s, "send_message")
	gate := &handoffPreparationGate{ConversationResidents: s.sbx, release: make(chan struct{})}
	a := New(s.db, gate, s.agents, s.repositories)
	a.SetProjects(s.projects, s.env)
	a.SetChatterForTest(newRestoreChat(false))
	id := runWorkspaceTool(t, a.firstTurnFixture, src, map[string]any{"agentName": src.AgentName, "prompt": "do not run after cancelling"}).TargetSessionID
	waitFor(t, "preparing", gate.entered.Load)
	defer func() {
		close(gate.release)
		a.findQueue(id).Cancel(true)
		waitFor(t, "cleanup", a.findQueue(id).Idle)
	}()
	leaveAbandonedHead(t, a, id)
	b := New(s.db, s.sbx, s.agents, s.repositories)
	b.SetProjects(s.projects, s.env)
	agent := newRestoreChat(false)
	b.SetChatterForTest(agent)
	var once atomic.Bool
	read, proceed, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(proceed) })
	defer release()
	if err := s.db.Callback().Query().After("gorm:query").Register("test:recovery-read", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*conversationschema.ConversationMessage); ok && tx.RowsAffected == 1 && len(tx.Statement.Selects) == 1 && tx.Statement.Selects[0] == "created_at" && once.CompareAndSwap(false, true) {
			close(read)
			<-proceed
		}
	}); err != nil {
		t.Fatal(err)
	}
	go func() { b.RestoreQueuedTurns(); close(done) }()
	select {
	case <-read:
	case <-time.After(3 * time.Second):
		t.Fatal("read not reached")
	}
	if err := cancelFixtureTurn(t, s, id, src.UserID, fixtureTurnID(t, s, id)); err != nil {
		t.Fatal(err)
	}
	rows, err := a.Messages(id, src.UserID)
	if err != nil || len(rows) != 1 || rows[0].Status != messageapi.ConversationMessageStatusStopped {
		t.Fatal(err, rows)
	}

	release()
	<-done
	if q := b.findQueue(id); q != nil {
		waitFor(t, "recovered idle", q.Idle)
	}
	rows, err = b.Messages(id, src.UserID)
	if err != nil || len(rows) != 1 || rows[0].Status != messageapi.ConversationMessageStatusStopped || len(agent.seen()) != 0 {
		t.Fatalf("after recovery: rows=%v calls=%v err=%v", rows, agent.seen(), err)
	}
}

// Lose exactly one assistant INSERT after the guest finished its prompt.
func TestHandoffRetriesReplyWithoutRedispatch(t *testing.T) {
	var sent atomic.Int32
	agent, port := sandboxtest.ACPServerFramesOnChat(t, func(_ []byte) { sent.Add(1) },
		map[string]any{"type": "prompt_begin"},
		map[string]any{"type": "session_update", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "review completed"}}},
		map[string]any{"type": "prompt_done", "stopReason": "end_turn"})
	defer agent.Close()
	s, src := readySourceAt(t, port)
	setGrants(t, s, "send_message")
	var attempts atomic.Int32
	if err := s.db.Callback().Create().Before("gorm:create").Register("test:recovery-reply", func(tx *gorm.DB) {
		if msg, ok := tx.Statement.Dest.(*conversationschema.ConversationMessage); ok && msg.Role == messageapi.ConversationMessageRoleAssistant && attempts.Add(1) == 1 {
			_ = tx.AddError(errors.New("temporary DB failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"requestId": "reply", "agentName": src.AgentName, "prompt": "review"}
	id := runWorkspaceTool(t, s.firstTurnFixture, src, args).TargetSessionID
	defer func() {
		if c := s.env.SessionClient(id); c != nil {
			c.Close()
		}
	}()
	waitFor(t, "idle", s.findQueue(id).Idle)
	b := New(s.db, s.sbx, s.agents, s.repositories)
	b.SetProjects(s.projects, s.env)
	b.RestoreQueuedTurns()
	retry := runWorkspaceTool(t, b.firstTurnFixture, src, args)
	if retry.TargetSessionID != id {
		t.Fatal("wrong session")
	}
	rows, err := b.Messages(id, src.UserID)
	if err != nil {
		t.Fatal(err)
	}
	count, _ := pendingTurnCount(t, b, id)
	if attempts.Load() != 2 || sent.Load() != 1 || count != 0 || len(rows) != 2 || rows[1].Content != "review completed" || rows[1].Status != messageapi.ConversationMessageStatusOK {
		t.Fatalf("writes=%d executions=%d pending=%d messages=%v", attempts.Load(), sent.Load(), count, rows)
	}
	states, err := b.TurnStates(t.Context(), id, src.UserID, []string{rows[0].ID})
	if err != nil || states[rows[0].ID] != conversationapi.TurnSucceeded {
		t.Fatalf("handoff state=%v err=%v", states, err)
	}
}

// A saw a closing row. B finishes closing, reopens the chat and accepts two turns.
func TestStaleClosePreservesRestartedQueue(t *testing.T) {
	ctx := t.Context()
	a, src := readySource(t)
	id, user := src.ID, src.UserID
	b := New(a.db, a.sbx, a.agents, a.repositories)
	b.SetProjects(a.projects, a.env)
	agent := newRestoreChat(true)
	b.SetChatterForTest(agent)
	unblock := sync.OnceFunc(func() { close(agent.release) })
	defer unblock()
	pending := *src
	pending.Status = sessionstate.Closing
	if err := a.changeChat(ctx, src, &pending); err != nil {
		t.Fatal(err)
	}
	var once atomic.Bool
	read, proceed, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	release := sync.OnceFunc(func() { close(proceed) })
	defer release()
	if err := a.db.Callback().Query().After("gorm:query").Register("test:recovery-pending", func(tx *gorm.DB) {
		if row, ok := tx.Statement.Dest.(*conversationschema.Conversation); ok && row.ID == id && row.Status == sessionstate.Closing && once.CompareAndSwap(false, true) {
			close(read)
			<-proceed
		}
	}); err != nil {
		t.Fatal(err)
	}
	go func() { done <- a.finishClose(ctx, &pending) }()
	select {
	case <-read:
	case <-time.After(3 * time.Second):
		t.Fatal("read not reached")
	}
	if _, err := b.Close(ctx, id, user); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Restart(ctx, id, user); err != nil {
		t.Fatal(err)
	}
	if _, err := b.QueueTurn(id, user, conversationopsapi.TurnInput{ClientMessageID: "new-request-1", Text: "new turn"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "new turn running", func() bool { return len(agent.seen()) > 0 })
	if _, err := b.QueueTurn(id, user, conversationopsapi.TurnInput{ClientMessageID: "new-request-2", Text: "next turn"}); err != nil {
		t.Fatal(err)
	}
	n, active := pendingTurnCount(t, b, id)
	if n != 2 || active != 1 {
		t.Fatalf("unexpected queue before stale close: pending=%d, active=%d", n, active)
	}
	release()
	if err := <-done; err == nil {
		t.Error("stale close succeeded")
	}
	n, active = pendingTurnCount(t, b, id)
	if n != 2 || active != 1 {
		t.Errorf("changed restarted queue: pending=%d active=%d", n, active)
	}
	unblock()
	waitFor(t, "new chat idle", b.findQueue(id).Idle)
	rows, err := b.Messages(id, user)
	if err != nil {
		t.Fatal(err)
	}
	if len(agent.seen()) != 2 || len(rows) != 4 || rows[1].Status != messageapi.ConversationMessageStatusOK || rows[3].Status != messageapi.ConversationMessageStatusOK {
		t.Errorf("stale close disrupted restarted session: executed=%v messages=%v", agent.seen(), rows)
	}
}

// During recovery a dispatched turn must remain protected until reconnect.
func TestCannotRemoveDispatchedTurnDuringRecovery(t *testing.T) {
	s, row, turnID := savedHandoffForCancel(t, nil, messageapi.ConversationMessageStatusUnset)
	var blocked, failed atomic.Bool
	blocked.Store(true)
	if err := s.db.Callback().Update().Before("gorm:update").Register("test:recovery-activation", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*turnqueueschema.ChatPendingTurn)
		if ok && row.Started && blocked.Load() {
			failed.Store(true)
			_ = tx.AddError(errors.New("temporary storage failure during recovery"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	s.RestoreQueuedTurns()
	defer func() {
		// Retire the synthetic guest before releasing the activation gate.
		closed := *row
		closed.Status = sessionstate.Closed
		if err := s.changeChat(t.Context(), row, &closed); err != nil {
			t.Error(err)
		}
		blocked.Store(false)
		if q := s.findQueue(row.ID); q != nil {
			waitFor(t, "recovery ended", q.Idle)
		}
	}()
	waitFor(t, "recovery pending activation", failed.Load)
	if err := cancelFixtureTurn(t, s, row.ID, row.UserID, fixtureTurnID(t, s, row.ID)); err == nil {
		t.Fatal("cancelled a dispatched turn before reconnect")
	}
	n, active := pendingTurnCount(t, s, row.ID)
	if n != 1 || active != 1 {
		t.Fatal("invalid setup", n, active)
	}
	removeErr := s.RemoveQueued(row.ID, row.UserID, turnID)
	n, active = pendingTurnCount(t, s, row.ID)
	states, err := s.SavedTurnStates(t.Context(), row.ID, []string{turnID})
	if err != nil {
		t.Fatal(err)
	}
	if removeErr == nil || n != 1 || active != 1 || states[turnID] != conversationapi.TurnRecorded {
		t.Error("withdrawal discarded the dispatched turn before reconnect")
	}
}
