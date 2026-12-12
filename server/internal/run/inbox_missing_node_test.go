package run

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
)

func TestIsInboxClarificationStartingWithMissingGraphNode(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "inbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	const runID = "run-orphaned-visit"
	if err := db.Create(&models.Run{ID: runID, Status: models.RunStatusRunning}).Error; err != nil {
		t.Fatal(err)
	}
	row := models.StateRun{RunID: runID, NodeID: "missing-node", Iteration: 1, Status: models.NodeRunStatusRunning}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if New(db).IsInboxClarificationStarting(runID, row.NodeID, row.Iteration) {
		t.Fatal("a visit without a graph node was marked as starting")
	}
}
