package inbox

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	runmodule "github.com/cocofhu/grasp/internal/run"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
	"gorm.io/gorm"
)

func newTestInbox(db *gorm.DB) *Service {
	runs := runmodule.New(db)
	return New(runs, runs)
}

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "inbox.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	return db
}

func validGraph() models.Graph { return workflowtest.ValidGraph() }

var (
	testClarifyCaps = &models.AgentCapabilities{
		Interaction: models.InteractionClarify,
		Tools:       []string{models.ToolAskQuestion, models.ToolSetPreview},
		Reads:       []string{"*"},
		Writes:      []models.ProductWrite{{Schema: models.SchemaClarifiedRequirement, Required: true}},
	}
	testReviewCaps = &models.AgentCapabilities{
		Interaction: models.InteractionAuto, Review: true,
		Tools:  []string{models.ToolSetPreview},
		Reads:  []string{"*"},
		Writes: []models.ProductWrite{{Schema: models.SchemaResearch, Required: true}},
	}
	testAutoCaps = &models.AgentCapabilities{Interaction: models.InteractionAuto, Reads: []string{"*"}}
)

func agentNode(id, label string, caps *models.AgentCapabilities) models.Node {
	return models.Node{ID: id, Type: "agent", Label: label, Caps: caps}
}
