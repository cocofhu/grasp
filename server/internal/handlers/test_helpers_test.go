package handlers_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/clicatalog"
	identityfixtures "github.com/cocofhu/grasp/internal/identity/fixtures"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

func enableAdmin(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := identityfixtures.SetAdministrator(db, "admin"); err != nil {
		t.Fatal(err)
	}
}

func seedAgent(t *testing.T, hn *harness, name string) {
	t.Helper()
	if err := hn.h.Agents.Save(agentapi.Agent{
		AcpBackend: clicatalog.BackendCursor,
		Name:       name,
		Files:      []agentapi.AgentFile{{Path: "AGENTS.md", Content: "# hi"}},
	}); err != nil {
		t.Fatalf("save agent: %v", err)
	}
}

// seedArtifactOwner makes runID resolve to the workspace in
// ArtifactService.Save. A stored run gets a WorkflowDef (and a WorkflowID if
// it had none); a run id without a row gets a Solo Sandbox bound to it.
func seedArtifactOwner(t *testing.T, db *gorm.DB, runID string) {
	t.Helper()
	var run models.Run
	if err := db.Limit(1).Find(&run, "id = ?", runID).Error; err != nil {
		t.Fatalf("load run %s: %v", runID, err)
	}
	if run.ID == "" {
		if err := db.Create(&models.Sandbox{
			Name: "sb-" + runID, Purpose: "solo", RunID: runID,
		}).Error; err != nil {
			t.Fatalf("seed sandbox for %s: %v", runID, err)
		}
		return
	}
	if run.WorkflowID == "" {
		run.WorkflowID = "wf-" + runID
		if err := db.Model(&models.Run{}).Where("id = ?", runID).Update("workflow_id", run.WorkflowID).Error; err != nil {
			t.Fatalf("set workflow for %s: %v", runID, err)
		}
	}
	seedWorkflowForRun(t, db, run.WorkflowID)
}

// seedWorkflowForRun ensures a WorkflowDef with wfID exists.
func seedWorkflowForRun(t *testing.T, db *gorm.DB, wfID string) {
	t.Helper()
	wf := workflowtest.Definition{ID: wfID, Name: wfID}
	if err := db.Where("id = ?", wfID).FirstOrCreate(&wf).Error; err != nil {
		t.Fatalf("seed workflow %s: %v", wfID, err)
	}
}
