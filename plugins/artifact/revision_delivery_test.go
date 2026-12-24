package artifact_test

import (
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

func TestDeliveredFilesRehydrateOnlyTheOriginalChatAndTurn(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "delivery.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = filestore.Attach(db, databasetest.Bucket(t.TempDir())); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&artifactschema.ArtifactDelivery{}, &conversationschema.ConversationMessage{}); err != nil {
		t.Fatal(err)
	}
	file := attachments.ArtifactAttachment{ArtifactID: "file", Revision: 1, Name: "report.pdf", Kind: "pdf"}
	second := file
	second.Revision = 2
	for _, row := range []artifactschema.ArtifactDelivery{
		{ID: "one", SessionID: "session", TurnID: "first", ArtifactAttachment: file},
		{ID: "two", SessionID: "session", TurnID: "second", ArtifactAttachment: second},
		{ID: "other", SessionID: "other", TurnID: "first", ArtifactAttachment: attachments.ArtifactAttachment{ArtifactID: "unrelated", Revision: 1}},
	} {
		if err = db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	history := artifact.ConversationReads(db)
	for i, turn := range []string{"first", "second"} {
		files, err := history.ConversationDeliveries(t.Context(), "session", turn)
		if err != nil || len(files) != 1 || files[0].ArtifactID != file.ArtifactID || files[0].Revision != i+1 {
			t.Fatalf("turn %s files=%+v (%v)", turn, files, err)
		}
	}
	message := conversationschema.ConversationMessage{
		ID: "delivery", SessionID: "session", TurnID: "second",
		Role: messageapi.ConversationMessageRoleAssistant, Status: messageapi.ConversationMessageStatusOK,
		Files: []attachments.ArtifactAttachment{second},
	}
	if err := db.Create(&message).Error; err != nil {
		t.Fatal(err)
	}
	var reply conversationschema.ConversationMessage
	if err := db.First(&reply, "id = ?", message.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reply.Status != messageapi.ConversationMessageStatusOK || reply.Content != "" || reply.TurnID != message.TurnID ||
		len(reply.Files) != 1 || reply.Files[0] != second {
		t.Fatalf("file-only reply lost its outcome or revision: %+v", reply)
	}
}
