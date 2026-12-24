package conversation

import (
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestTemporaryReferenceRead(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	for _, id := range []string{"chat", "source"} {
		if err := db.Create(&conversationschema.Conversation{ID: id, UserID: "alice", Title: id}).Error; err != nil {
			t.Fatal(err)
		}
	}
	records := storage.NewGuardedRecords(db, func(*gorm.DB, string, string, string) error { return nil })
	index := storage.ReferenceIndex(records)
	scope := chatref.ReferenceScope{UserID: "alice", SessionID: "chat"}
	ref, err := prepareSession(t.Context(), index, scope, "source")
	if err != nil {
		t.Fatal(err)
	}
	ref.ID = "ref-1"
	wantFailure, failed := false, false
	if err := db.Callback().Query().Before("gorm:query").Register("test:target", func(tx *gorm.DB) {
		if wantFailure && tx.Statement.Table == "conversations" {
			wantFailure = false
			failed = true
			_ = tx.AddError(errors.New("fixture: temporary target read failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	wantFailure = true
	if _, err := prepareSession(t.Context(), index, scope, "source"); !apperr.IsCode(err, apperr.APIServiceUnavailable) {
		t.Fatalf("unexpected preparation error: %v", err)
	}
	missing := ref
	missing.Target = "missing"
	if got := pinSession(t.Context(), index, scope, missing); got.Error != chatref.ReferenceErrorDeleted {
		t.Fatalf("missing target: %+v", got)
	}
	failed = false
	input := turn.UserTurn{ID: "msg-1", Text: "message", References: []chatref.Reference{ref}}
	_, err = records.SaveUserMessage("chat", input, time.Now(), func(_ *conversationapi.Session, refs []chatref.Reference) []chatref.Reference {
		wantFailure = true
		return []chatref.Reference{pinSession(t.Context(), index, scope, refs[0])}
	})
	if !failed {
		t.Fatal("fault not injected")
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := index.ReferenceTarget(t.Context(), "alice", "source"); err != nil {
		t.Fatal(err)
	}
	var saved conversationschema.ConversationMessage
	if err := db.First(&saved, "id = ?", input.ID).Error; err != nil {
		t.Fatal(err)
	}
	if len(saved.References) != 1 {
		t.Fatal("reference not serialized")
	}
	if saved.References[0].Error != snapshotUnavailable {
		t.Errorf("transient failure recorded as %q", saved.References[0].Error)
	}
}
