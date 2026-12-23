package session

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestConversationRestorePreservesDeliveredFiles(t *testing.T) {
	for _, finished := range []bool{false, true} {
		name := "before final reply"
		if finished {
			name = "after final reply"
		}
		t.Run(name, func(t *testing.T) {
			checkRestoredDelivery(t, finished)
		})
	}
}

func checkRestoredDelivery(t *testing.T, finished bool) {
	t.Helper()
	old, _, _, db := newConversationFixture(t, 0, 2)
	row := conversationschema.Conversation{ID: "delivery", UserID: "alice", AgentName: "agentA", Status: sessionstate.Running}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	const id = "request"
	raw, err := json.Marshal(&conversationTurn{ID: id, Claim: "owner", Text: "report"})
	if err != nil {
		t.Fatal(err)
	}
	pending := []turnqueue.PendingTurn{{ID: id, Started: true, Payload: raw}}
	if err := old.runtime.PendingStore().Save(row.ID, pending); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := old.SaveUserMessage(row.ID, conversationturn.UserTurn{ID: id, Claim: "owner", Text: "report"}, start, nil); err != nil {
		t.Fatal(err)
	}
	file := attachments.Attachment{ArtifactID: "report", Name: "report.pdf", Revision: 3}
	if err := conversationrecords.NewFileDeliveryReplies(db).AppendDeliveryToReply(t.Context(), row.ID, id, row.ContextID, file); err != nil {
		t.Fatal(err)
	}
	if finished {
		result := conversationturn.TurnResult{Claim: "owner", Status: messageapi.ConversationMessageStatusOK, Text: "ready"}
		if err := old.SaveTurnResult(row.ID, id, start, result, old.deliveredTurnFiles); err != nil {
			t.Fatal(err)
		}
	}
	leaveAbandonedHead(t, old, row.ID)
	restarted := New(db, old.sbx, old.agents, old.repositories)
	restarted.SetChatterForTest(newRestoreChat(false))
	if !finished {
		checkInterruptedDeliveryRollback(t, restarted, db, row)
	}
	restarted.RestoreQueuedTurns()
	restarted.RestoreQueuedTurns()
	if total, _ := pendingTurnCount(t, restarted, row.ID); total != 0 || restarted.lookup(row.ID) != nil {
		t.Fatal("restoring a delivered file kept the queue or started a worker")
	}
	messages, err := restarted.Messages(row.ID, row.UserID)
	if err != nil || len(messages) != 2 {
		t.Fatalf("wanted one input and one reply, got %d: %v", len(messages), err)
	}
	reply := messages[1]
	if reply.ID != "reply:"+id || len(reply.Files) != 1 || reply.Files[0].ArtifactID != file.ArtifactID || reply.Files[0].Revision != file.Revision {
		t.Fatalf("delivery changed: %s %+v", reply.ID, reply.Files)
	}
	states, err := restarted.TurnStates(t.Context(), row.ID, row.UserID, []string{id})
	if err != nil {
		t.Fatal(err)
	}
	if finished {
		if states[id] != conversationapi.TurnSucceeded || reply.Status != messageapi.ConversationMessageStatusOK || reply.Content != "ready" {
			t.Fatal("recovery overwrote a completed reply")
		}
	} else if states[id] != conversationapi.TurnStopped || messages[0].Status != messageapi.ConversationMessageStatusStopped || reply.Status != messageapi.ConversationMessageStatusStopped || reply.Error == "" {
		t.Fatalf("interrupted file delivery did not settle: %v", states)
	}
}

// Fail the second write. Neither side of the turn can become terminal alone.
func checkInterruptedDeliveryRollback(t *testing.T, svc *Service, db *gorm.DB, row conversationschema.Conversation) {
	t.Helper()
	writes := 0
	err := db.Callback().Update().Before("gorm:update").Register("test:fail-user-settlement", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ConversationMessage" {
			writes++
			if writes == 2 {
				_ = tx.AddError(errors.New("interrupted settlement"))
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.RestoreQueuedTurns()
	if n, _ := pendingTurnCount(t, svc, row.ID); writes != 2 || n != 1 {
		t.Fatalf("failed settlement saved %d updates, %d pending", writes, n)
	}
	messages, err := svc.Messages(row.ID, row.UserID)
	if err != nil || len(messages) != 2 || messages[0].Status != "" || messages[1].Status != "" {
		t.Fatalf("partial settlement after rollback: %v", err)
	}
}
