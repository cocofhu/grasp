package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func historyFixture(t *testing.T) (*gorm.DB, *store.Records) {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	r := store.NewRecords(db).WithTurnGuard(func(*gorm.DB, string, string, string) error { return nil })
	row := api.Session{ID: "chat", UserID: "alice", Status: sessionstate.Running}
	if err := r.CreateSessionWithKey(t.Context(), "key", &row); err != nil {
		t.Fatal(err)
	}
	// Begin at revision zero with an already recorded input.
	if err := db.Create(&conversationschema.ConversationMessage{
		ID: "first", SessionID: row.ID, Role: messageapi.ConversationMessageRoleUser, Content: "question",
	}).Error; err != nil {
		t.Fatal(err)
	}
	return db, r
}

func checkUnchangedHistory(t *testing.T, reader *store.Records) {
	t.Helper()
	version, err := reader.SubscriptionVersion(t.Context(), "chat")
	if err != nil || version.HistoryRevision != 0 {
		t.Fatalf("uncommitted revision visible: %+v %v", version, err)
	}
	messages, err := reader.Messages("chat", "alice")
	if err != nil || len(messages) != 1 || messages[0].ID != "first" || messages[0].Status != messageapi.ConversationMessageStatusUnset {
		t.Fatalf("uncommitted recovery visible: %+v %v", messages, err)
	}
}

func TestRecoveryRequiresHistoryRevision(t *testing.T) {
	db, r := historyFixture(t)
	reader := store.NewRecords(db)
	if err := db.Exec(`CREATE TRIGGER reject_revision BEFORE UPDATE OF history_revision ON conversations
		BEGIN SELECT RAISE(ABORT, 'revision unavailable'); END;`).Error; err != nil {
		t.Fatal(err)
	}
	check := func(err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "revision unavailable") {
			t.Fatalf("expected revision write failure, got %v", err)
		}
		checkUnchangedHistory(t, reader)
	}
	check(r.StopPreparingInput("chat", "first", "claim"))
	check(r.FailTurnStorage("chat", "first", "claim"))
	_, err := r.SettleOwnedTurn("chat", "first", "claim")
	check(err)
	check(r.RecordPreparationFailure(t.Context(), "chat", "first", "", time.Now(), errors.New("setup"),
		func(i18n.Tag, error) string { return "failed" }, "claim"))
	check(db.Transaction(func(tx *gorm.DB) error {
		return r.StopDiscardedInputs(database.WithTx(t.Context(), tx), "chat", []string{"first"})
	}))
	check(r.WriteContextChange(t.Context(), "chat", api.ContextChange{
		TurnID: "compact", Claim: "claim", Pending: messageapi.ContextCommandCompact,
	}, time.Now()))
}

func TestHistoryRevisionRollsBackWithInterruptedReply(t *testing.T) {
	db, r := historyFixture(t)
	reader := store.NewRecords(db)
	// Recovery advances the revision before inserting the terminal reply.
	if err := db.Exec(`CREATE TRIGGER reject_reply BEFORE INSERT ON conversation_messages
		WHEN NEW.role = 'assistant' BEGIN SELECT RAISE(ABORT, 'reply unavailable'); END;`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := r.SettleOwnedTurn("chat", "first", "claim"); err == nil || !strings.Contains(err.Error(), "reply unavailable") {
		t.Fatalf("expected reply write failure, got %v", err)
	}
	checkUnchangedHistory(t, reader)
	if err := db.Exec("DROP TRIGGER reject_reply").Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if ok, err := r.SettleOwnedTurn("chat", "first", "claim"); err != nil || !ok {
			t.Fatalf("settle turn: %t %v", ok, err)
		}
	}
	version, err := reader.SubscriptionVersion(t.Context(), "chat")
	if err != nil || version.HistoryRevision != 1 {
		t.Fatalf("expected one committed revision: %+v %v", version, err)
	}
	rows, err := reader.Messages("chat", "alice")
	if err != nil || len(rows) != 2 || rows[1].TurnID != "first" || rows[1].Status != messageapi.ConversationMessageStatusStopped {
		t.Fatalf("terminal reply: %+v %v", rows, err)
	}
}
