package sandbox_test

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox"
)

func TestWorkflowPreviewBindingUsesTheCurrentSessionSandbox(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	runID, sessionID := "workflow-preview", "workflow-session"
	old := models.Sandbox{Name: "retired", RunID: runID, ThreadID: sessionID, Profile: "Clarify", Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusRunning}
	current := models.Sandbox{Name: "current", RunID: runID, ThreadID: sessionID, Profile: "Implement", Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusRunning}
	for _, row := range []*models.Sandbox{&old, &current} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&models.SoloSession{ID: sessionID, RunID: &runID, SandboxID: current.ID, AgentName: current.Profile, Status: models.SoloStatusRunning}).Error; err != nil {
		t.Fatal(err)
	}
	records := sandbox.NewPreviewRecords(db)
	for _, node := range []string{"clarify", "implement"} {
		binding, err := records.RunNode(runID, node)
		if err != nil || binding.ID != current.ID || binding.ThreadID != sessionID || !binding.Solo || !binding.Running {
			t.Fatalf("workflow preview binding for %s: %+v (%v)", node, binding, err)
		}
	}
	if err := db.Model(&models.SoloSession{}).Where("id = ?", sessionID).Update("run_id", nil).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := records.RunNode(runID, "implement"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("run preview resolved a personal session: %v", err)
	}
}
