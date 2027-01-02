package turnqueue

import (
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

func TestExecutionRecordsFenceLiveAndInterruptedWorkers(t *testing.T) {
	testServerStores(t, checkExecutionRecords)
}

func checkExecutionRecords(t *testing.T, db *gorm.DB) {
	t.Helper()
	rows := NewExecutionRecords(db)
	chat := api.Session{ID: "chat", UserID: "owner", Status: sessionstate.Running}
	if err := rows.Active.CreateSession(&chat); err != nil {
		t.Fatal(err)
	}
	if err := NewPendingStore(db).Fenced().Save(chat.ID, executionHead("owner-claim")); err != nil {
		t.Fatal(err)
	}
	input := conversationturn.UserTurn{ID: "turn", Text: "question", Claim: "owner-claim"}
	if _, err := rows.Active.SaveUserMessage(chat.ID, input, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	active := func() error { return rows.Active.ClaimRestoredContext(chat.ID, chat.ContextID, "turn", "owner-claim") }
	if err := active(); err != nil {
		t.Fatalf("live activation: %v", err)
	}
	if _, err := rows.Interrupted.SettleOwnedTurn(chat.ID, "turn", "owner-claim"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("interrupted worker accepted live activation: %v", err)
	}
	if err := execution(db, chat.ID).UpdateColumn("expires_at", 0).Error; err != nil {
		t.Fatal(err)
	}
	if err := active(); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("live worker accepted expired activation: %v", err)
	}
	if _, err := rows.Interrupted.SettleOwnedTurn(chat.ID, "turn", "other"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("interrupted worker accepted different activation: %v", err)
	}
	before, err := rows.Active.Messages(chat.ID, chat.UserID)
	if err != nil || len(before) != 1 || before[0].Status != message.ConversationMessageStatusUnset {
		t.Fatalf("failed check changed transcript: %+v %v", before, err)
	}
	if ok, err := rows.Interrupted.SettleOwnedTurn(chat.ID, "turn", "owner-claim"); err != nil || !ok {
		t.Fatalf("matching interrupted worker: %v %v", ok, err)
	}
	after, err := rows.Active.Messages(chat.ID, chat.UserID)
	if err != nil || len(after) != 2 || after[1].Status != message.ConversationMessageStatusStopped {
		t.Fatalf("expected stopped turn: %+v %v", after, err)
	}
}
