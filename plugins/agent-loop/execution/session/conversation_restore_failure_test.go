package session

import (
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestConversationRestoreKeepsUnreadableWork(t *testing.T) {
	for _, failure := range []string{"scan", "session", "transcript", "settlement", "clear"} {
		t.Run(failure, func(t *testing.T) { checkConversationRestoreFailure(t, failure) })
	}
}

// Only a confirmed absence of the user's row allows a started turn to run
// again. A failed read must never release dispatch or discard the old FIFO.
func checkConversationRestoreFailure(t *testing.T, failure string) {
	t.Helper()
	old, _, _, db := newConversationFixture(t, 0, 3)
	row := conversationschema.Conversation{ID: "conversation-failure", UserID: "alice", AgentName: "agentA", Status: sessionstate.Running}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	const id = "accepted"
	payload, _ := json.Marshal(&conversationTurn{ID: id, Text: "first"})
	if err := old.runtime.PendingStore().Save(row.ID, []turnqueue.PendingTurn{{ID: id, Started: true, Payload: payload}}); err != nil {
		t.Fatal(err)
	}
	leaveAbandonedHead(t, old, row.ID)
	if err := db.Create(&conversationschema.ConversationMessage{ID: id, SessionID: row.ID, Role: messageapi.ConversationMessageRoleUser, Content: "first"}).Error; err != nil {
		t.Fatal(err)
	}
	recoverStorage := injectConversationRestoreFailure(t, db, failure)
	svc := New(db, old.sbx, old.agents, old.repositories)
	svc.SetChatterForTest(newRestoreChat(false))
	if failure == "clear" {
		if err := cancelFixtureTurn(t, svc, row.ID, row.UserID, id); err == nil {
			t.Fatal("failed deferred cancellation reported success")
		}
	} else {
		svc.RestoreQueuedTurns()
	}
	if failure == "scan" {
		requireConversationConflict(t, svc.checkSessionsIdle(t.Context(), []string{row.ID}), conversationcodes.QueueRecovering)
		if svc.runtime.Deferred("idle-session") {
			t.Fatal("a global scan failure would wake an unrelated idle sandbox")
		}
		if _, err := svc.SendWithReferences(row.ID, row.UserID, "later", nil, nil); err == nil {
			t.Fatal("accepted input before the first successful startup scan")
		}
		states, err := svc.TurnStates(t.Context(), row.ID, row.UserID, []string{id})
		if err != nil || states[id] != conversationapi.TurnUnknown {
			t.Fatalf("lost recovery state: %v %v", states, err)
		}
	}
	recoverStorage()
	if n, _ := pendingTurnCount(t, svc, row.ID); n != 1 || !svc.runtime.ConversationRecoveryPending(row.ID) || svc.lookup(row.ID) != nil {
		t.Fatalf("storage failure lost pending work or started a worker, pending=%d", n)
	}
	if failure == "clear" {
		if err := cancelFixtureTurn(t, svc, row.ID, row.UserID, id); err != nil {
			t.Fatal(err)
		}
	} else {
		svc.RestoreQueuedTurns()
		svc.RestoreQueuedTurns()
		states, err := svc.TurnStates(t.Context(), row.ID, row.UserID, []string{id})
		if err != nil || states[id] != conversationapi.TurnStopped {
			t.Fatalf("interrupted turn did not settle: %v %v", states, err)
		}
	}
	if n, _ := pendingTurnCount(t, svc, row.ID); n != 0 || svc.runtime.ConversationRecoveryPending(row.ID) || svc.lookup(row.ID) != nil {
		t.Fatalf("restart replayed an accepted input or kept the old FIFO, pending=%d", n)
	}
}

func injectConversationRestoreFailure(t *testing.T, db *gorm.DB, failure string) func() {
	t.Helper()
	var broken atomic.Bool
	broken.Store(true)
	fault := errors.New("temporary storage failure")
	fail := func(tx *gorm.DB) {
		if !broken.Load() {
			return
		}
		switch tx.Statement.Dest.(type) {
		case *[]turnqueueschema.ChatPendingTurn:
			if failure == "scan" {
				_ = tx.AddError(fault)
			}
		case *conversationschema.Conversation:
			if failure == "session" {
				_ = tx.AddError(fault)
			}
		case *conversationschema.ConversationMessage:
			if failure == "transcript" {
				_ = tx.AddError(fault)
			}
		}
	}
	if err := db.Callback().Query().Before("gorm:query").Register("test:read-queue", fail); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Create().Before("gorm:create").Register("test:settle-queue", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*conversationschema.ConversationMessage); ok && broken.Load() && failure == "settlement" {
			_ = tx.AddError(fault)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("test:stop-input", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ConversationMessage" && broken.Load() && failure == "stop" {
			_ = tx.AddError(fault)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("test:clear-queue", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ChatPendingTurn" && broken.Load() && failure == "clear" {
			_ = tx.AddError(fault)
		}
	}); err != nil {
		t.Fatal(err)
	}
	return func() { broken.Store(false) }
}
