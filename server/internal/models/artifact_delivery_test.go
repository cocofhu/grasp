package models_test

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestDeliveredFilesRehydrateOnlyTheOriginalChatAndTurn(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "delivery.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = filestore.Attach(db, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&models.ArtifactDelivery{}, &models.SoloMessage{}); err != nil {
		t.Fatal(err)
	}
	file := models.ArtifactAttachment{ArtifactID: "file", Revision: 1, Name: "report.pdf", Kind: "pdf"}
	second := file
	second.Revision = 2
	for _, row := range []models.ArtifactDelivery{
		{ID: "one", RunID: "session", NodeID: "solo", SessionID: "session", TurnID: "first", ArtifactAttachment: file},
		{ID: "two", RunID: "session", NodeID: "solo", SessionID: "session", TurnID: "second", ArtifactAttachment: second},
		{ID: "other", RunID: "other", NodeID: "solo", SessionID: "other", TurnID: "first", ArtifactAttachment: models.ArtifactAttachment{ArtifactID: "unrelated", Revision: 1}},
	} {
		if err = db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	history := artifact.SoloReads(db)
	for i, turn := range []string{"first", "second"} {
		files, err := history.SoloDeliveries(t.Context(), "session", turn)
		if err != nil || len(files) != 1 || files[0].ArtifactID != file.ArtifactID || files[0].Revision != i+1 {
			t.Fatalf("turn %s files=%+v (%v)", turn, files, err)
		}
	}
	message := models.SoloMessage{
		ID: "delivery", SessionID: "session", TurnID: "second",
		Role: models.SoloMessageRoleAssistant, Status: models.SoloMessageStatusOK,
		Files: []models.ArtifactAttachment{second},
	}
	if err := db.Create(&message).Error; err != nil {
		t.Fatal(err)
	}
	var reply models.SoloMessage
	if err := db.First(&reply, "id = ?", message.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reply.Status != models.SoloMessageStatusOK || reply.Content != "" || reply.TurnID != message.TurnID ||
		len(reply.Files) != 1 || reply.Files[0] != second {
		t.Fatalf("file-only reply lost its outcome or revision: %+v", reply)
	}
}
