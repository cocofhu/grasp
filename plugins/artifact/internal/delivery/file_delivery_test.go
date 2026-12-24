package delivery_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact/internal/delivery"
	"github.com/cocofhu/grasp/plugins/artifact/internal/store"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func activeDelivery(t *testing.T) (*gorm.DB, attachments.DeliveryTarget) {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	target := attachments.DeliveryTarget{SessionID: "session", ContextID: "context", SandboxID: 3, TurnID: "turn", Claim: "owner"}
	for _, row := range []any{
		&conversationschema.Conversation{ID: target.SessionID, ContextID: target.ContextID, SandboxID: target.SandboxID, Status: sessionstate.Running},
		&turnqueueschema.ChatPendingTurn{ID: target.TurnID, SessionID: target.SessionID, Started: true, Payload: []byte(`{"id":"turn","claim":"owner"}`)},
		&turnqueueschema.ChatExecution{SessionID: target.SessionID, TurnID: target.TurnID, Claim: &target.Claim, Epoch: 1, ExpiresAt: time.Now().Add(time.Hour).UnixMilli()},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db, target
}

func commitFile(t *testing.T, db *gorm.DB, target attachments.DeliveryTarget) (bool, error) {
	t.Helper()
	handle := database.NewHandle(db)
	file := attachments.Attachment{ArtifactID: "file", Revision: 2, Name: "report.pdf", Kind: "pdf"}
	receipt := store.NewDeliveryReceipt(handle, &artifactschema.ArtifactDelivery{
		ID: "receipt", SessionID: target.SessionID, TurnID: target.TurnID, ArtifactAttachment: file.Model(),
	})
	return delivery.Commit(t.Context(), handle, conversationrecords.NewFileDeliveryReplies(db), target, file, receipt)
}

func checkPublication(t *testing.T, db *gorm.DB, want int64) {
	t.Helper()
	for _, model := range []any{&artifactschema.ArtifactDelivery{}, &conversationschema.ConversationMessage{}, &turnqueueschema.ChatStreamFrame{}} {
		var count int64
		if err := db.Model(model).Count(&count).Error; err != nil || count != want {
			t.Fatalf("%T rows = %d, want %d: %v", model, count, want, err)
		}
	}
	var execution turnqueueschema.ChatExecution
	if err := db.First(&execution).Error; err != nil || execution.Cursor != want {
		t.Fatalf("journal cursor = %d, want %d: %v", execution.Cursor, want, err)
	}
}

func TestDeliveryRejectsLostOwnership(t *testing.T) {
	db, target := activeDelivery(t)
	stale := target
	stale.ContextID = "different"
	if _, err := commitFile(t, db, stale); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("changed reply context: %v", err)
	}
	stale = target
	stale.Claim = "previous"
	if _, err := commitFile(t, db, stale); !errors.Is(err, turnqueue.ErrQueueReplaced) {
		t.Fatalf("replaced claim: %v", err)
	}
	if err := db.Model(&turnqueueschema.ChatPendingTurn{}).Where("id = ?", target.TurnID).Update("payload", []byte("{")).Error; err != nil {
		t.Fatal(err)
	}
	var invalid *json.SyntaxError
	if _, err := commitFile(t, db, target); !errors.As(err, &invalid) {
		t.Fatalf("unreadable queue payload: %v", err)
	}
	checkPublication(t, db, 0)
}

func TestDeliveryWriteFailuresRollBackAndRetryOnce(t *testing.T) {
	db, target := activeDelivery(t)
	for _, statement := range []string{
		"CREATE TRIGGER fail_delivery BEFORE INSERT ON artifact_deliveries BEGIN SELECT RAISE(ABORT, 'delivery rejected'); END",
		"CREATE TRIGGER fail_delivery BEFORE INSERT ON conversation_messages BEGIN SELECT RAISE(ABORT, 'delivery rejected'); END",
		"CREATE TRIGGER fail_delivery BEFORE INSERT ON chat_stream_frames BEGIN SELECT RAISE(ABORT, 'delivery rejected'); END",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := commitFile(t, db, target); err == nil || !strings.Contains(err.Error(), "delivery rejected") {
			t.Fatalf("write failure with %q: %v", statement, err)
		}
		checkPublication(t, db, 0)
		if err := db.Exec("DROP TRIGGER fail_delivery").Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"conversation_messages", "chat_stream_frames"} {
		if err := db.Exec("CREATE TRIGGER ignore_delivery BEFORE INSERT ON " + table + " BEGIN SELECT RAISE(IGNORE); END").Error; err != nil {
			t.Fatal(err)
		}
		if inserted, err := commitFile(t, db, target); err == nil || inserted {
			t.Fatalf("ignored %s insert reported as committed: %t, %v", table, inserted, err)
		}
		checkPublication(t, db, 0)
		if err := db.Exec("DROP TRIGGER ignore_delivery").Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []bool{true, false} {
		if inserted, err := commitFile(t, db, target); err != nil || inserted != want {
			t.Fatalf("inserted = %t, want %t: %v", inserted, want, err)
		}
		checkPublication(t, db, 1)
	}
}
