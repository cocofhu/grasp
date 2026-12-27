package session

import (
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestOfflineTakeoverOfCompletedReply(t *testing.T) {
	for _, scenario := range []string{"close", "background", "concurrent", "waiters"} {
		t.Run(scenario, func(t *testing.T) { checkOfflineReply(t, scenario) })
	}
}

func checkOfflineReply(t *testing.T, scenario string) {
	var sent atomic.Int32
	agent, port := sandboxtest.ACPServerFramesOnChat(t, func(_ []byte) { sent.Add(1) },
		map[string]any{"type": "prompt_begin"},
		map[string]any{"type": "session_update", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "reply to save this reply"}}},
		map[string]any{"type": "prompt_done", "stopReason": "end_turn"})
	defer agent.Close()
	owner, row := readySourceAt(t, port)
	defer func() {
		if c := owner.env.SessionClient(row.ID); c != nil {
			c.Close()
		}
	}()
	var writable atomic.Bool
	if err := owner.db.Callback().Create().Before("gorm:create").Register("test:reject_until_takeover", func(tx *gorm.DB) {
		if m, ok := tx.Statement.Dest.(*conversationschema.ConversationMessage); ok && m.Role == messageapi.ConversationMessageRoleAssistant && !writable.Load() {
			_ = tx.AddError(errors.New("reply storage temporarily unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: "checkpoint", Text: "save this reply"})
	if err != nil {
		t.Fatal(err)
	}
	first := owner.findQueue(row.ID)
	defer func() {
		writable.Store(true)
		waitFor(t, "first worker to retire", first.Idle)
	}()

	waitFor(t, "reply checkpoint", func() bool {
		active, ok := first.Active()
		return ok && active.PendingResult != nil
	})
	saved, readErr := owner.runtime.PendingStore().ReadQueue(t.Context(), row.ID, true)
	if readErr != nil || len(saved) != 1 {
		t.Fatal("queue", readErr, len(saved))
	}
	var head conversationTurn
	if err := json.Unmarshal(saved[0].Payload, &head); err != nil || head.PendingResult == nil {
		t.Fatal("expected a saved completed reply", err)
	}
	var waiters []string
	if scenario == "waiters" {
		waiters = enqueueOfflineWaiters(t, owner, row.ID, row.UserID)
	}
	leaveAbandonedHead(t, owner, row.ID)
	next, _ := newSiblingController(t, owner)
	if err := owner.db.Model(&sandboxschema.Sandbox{}).Where("id = ?", row.SandboxID).Update("status", sandboxstate.SandboxStatusStopped).Error; err != nil {
		t.Fatal(err)
	}
	for range 3 {
		next.RestoreQueuedTurns()
	}

	if scenario == "close" {
		if _, err := next.Close(t.Context(), row.ID, row.UserID); err == nil {
			t.Fatal("closed while the completed reply could not be persisted")
		}
	}
	if n, _ := pendingTurnCount(t, next, row.ID); n != 1+len(waiters) {
		t.Fatalf("checkpoint lost during storage outage: %d pending", n)
	}
	writable.Store(true)
	switch scenario {
	case "close":
		if _, err := next.Close(t.Context(), row.ID, row.UserID); err != nil {
			t.Fatal(err)
		}
	case "background", "waiters":
		next.RestoreQueuedTurns()
	case "concurrent":
		closer, _ := newSiblingController(t, owner)
		closeDuringRecovery(t, next, closer, row.ID, row.UserID)
	}
	next.RestoreQueuedTurns()
	waitFor(t, "owner stopped", first.Idle)
	msgs, err := next.Messages(row.ID, row.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if scenario == "waiters" {
		checkOfflineWaiters(t, next, row.ID, row.UserID, receipt.UserMsgID, waiters)
	}
	n, _ := pendingTurnCount(t, next, row.ID)
	if len(msgs) != 2 || msgs[1].TurnID != receipt.UserMsgID || msgs[1].Content != "reply to save this reply" || n != 0 || sent.Load() != 1 {
		t.Fatalf("saved reply not recovered exactly once: messages=%v pending=%d calls=%d", msgs, n, sent.Load())
	}
}

func closeDuringRecovery(t *testing.T, next, closer *Service, id, user string) {
	t.Helper()
	start, done := make(chan struct{}), make(chan struct{})
	go func() {
		<-start
		next.RestoreQueuedTurns()
		close(done)
	}()
	close(start)
	_, err := closer.Close(t.Context(), id, user)
	<-done
	if err != nil {
		if _, retryErr := closer.Close(t.Context(), id, user); retryErr != nil {
			t.Fatalf("close during recovery: %v, retry: %v", err, retryErr)
		}
	}
}

func enqueueOfflineWaiters(t *testing.T, owner *Service, id, user string) []string {
	t.Helper()
	var waiters []string
	for _, text := range []string{"second", "third"} {
		ack, err := owner.QueueTurn(id, user, conversationopsapi.TurnInput{ClientMessageID: text, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		waiters = append(waiters, ack.UserMsgID)
	}
	return waiters
}

func checkOfflineWaiters(t *testing.T, next *Service, id, user, completed string, waiters []string) {
	t.Helper()
	if n, active := pendingTurnCount(t, next, id); n != 2 || active != 0 || !next.runtime.Deferred(id) {
		t.Fatalf("completed head still blocks waiting inputs: %d pending, %d started", n, active)
	}
	states, err := next.TurnStates(t.Context(), id, user, append([]string{completed}, waiters...))
	if err != nil || states[completed] != conversationapi.TurnSucceeded || states[waiters[0]] != conversationapi.TurnQueued || states[waiters[1]] != conversationapi.TurnQueued {
		t.Fatalf("offline states: %v, %v", states, err)
	}
	if err := next.ReorderQueued(id, user, []string{waiters[1], waiters[0]}); err != nil {
		t.Fatal(err)
	}
	if err := next.RemoveQueued(id, user, waiters[0]); err != nil {
		t.Fatal(err)
	}
	rows, err := next.runtime.PendingStore().ReadQueue(t.Context(), id, false)
	if err != nil || len(rows) != 1 || rows[0].ID != waiters[1] || rows[0].Started || next.findQueue(id) != nil {
		t.Fatalf("offline edit started or lost a waiter: %+v, %v", rows, err)
	}
	if err := next.RemoveQueued(id, user, waiters[1]); err != nil || next.runtime.Deferred(id) {
		t.Fatalf("could not clear remaining offline input: %v", err)
	}
}
