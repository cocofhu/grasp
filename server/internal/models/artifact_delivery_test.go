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

func TestDeliveredFilesRehydrateTheOriginalTurnAndVisit(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "delivery.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = filestore.Attach(db, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&models.StateRun{}, &models.ArtifactDelivery{}, &models.SoloMessage{}); err != nil {
		t.Fatal(err)
	}
	sr := models.StateRun{RunID: "run", NodeID: "node", Iteration: 2}
	file := models.ArtifactAttachment{ArtifactID: "file", Revision: 1, Name: "report.pdf", Kind: "pdf"}
	if err = db.Create(&sr).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []models.ArtifactDelivery{
		{ID: "one", RunID: "run", NodeID: "node", Iteration: 2, SessionID: "session", TurnID: "first", StateRunID: sr.ID, ArtifactAttachment: file},
		{ID: "two", RunID: "run", NodeID: "node", Iteration: 2, SessionID: "session", TurnID: "second", StateRunID: sr.ID, ArtifactAttachment: models.ArtifactAttachment{ArtifactID: "file", Revision: 2}},
		{ID: "other", RunID: "run", NodeID: "node", Iteration: 1, TurnID: "first", ArtifactAttachment: models.ArtifactAttachment{ArtifactID: "unrelated", Revision: 1}},
	} {
		if err = db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = db.Table("state_runs").Where("id = ?", sr.ID).UpdateColumn("has_file_deliveries", true).Error; err != nil {
		t.Fatal(err)
	}
	var state models.StateRun
	if err = db.First(&state, sr.ID).Error; err != nil || len(state.Files) != 2 {
		t.Fatalf("visit=%+v err=%v", state.Files, err)
	}
	if state.Files[0] != file || state.Files[1].Revision != 2 {
		t.Fatalf("wrong visit revisions: %+v", state.Files)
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
		Files: state.Files[1:],
	}
	if err := db.Create(&message).Error; err != nil {
		t.Fatal(err)
	}
	var reply models.SoloMessage
	if err := db.First(&reply, "id = ?", message.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reply.Status != models.SoloMessageStatusOK || reply.Content != "" || reply.TurnID != message.TurnID ||
		len(reply.Files) != 1 || reply.Files[0] != state.Files[1] {
		t.Fatalf("file-only reply lost its outcome or revision: %+v", reply)
	}
}
