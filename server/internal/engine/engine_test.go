package engine

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/artifact"

	runmodule "github.com/cocofhu/grasp/internal/run"

	"github.com/cocofhu/grasp/internal/workflow"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/project"

	"gorm.io/gorm"
)

// waitPollTimeout bounds the polling helpers below. The engine advances runs on
// background workers, so completion lags the triggering call; under loaded CI
// runners this tail can be long. Keep it generous to avoid flaky timeouts —
// tests that genuinely stall still fail, just later.
const waitPollTimeout = 45 * time.Second

func setupEngine(t *testing.T) (*Engine, *gorm.DB) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := databasetest.OpenSQLiteTest(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	// Self-contained: insert the test workflow directly (no seed dependency)
	// and drive it with a deterministic test-double provider (no Docker).
	wf := workflowtest.Definition{
		ID: "clarify-to-design", Name: "clarify-to-design", Version: 1, PublishedVersion: 1,
		Graph: testClarifyGraph(),
	}
	if err := db.Create(&wf).Error; err != nil {
		t.Fatalf("create workflow: %v", err)
	}
	if err := db.Create(&workflowtest.Version{WorkflowID: wf.ID, Version: 1, Graph: wf.Graph}).Error; err != nil {
		t.Fatalf("create version: %v", err)
	}
	arts := artifact.NewLegacyService(db)
	host := mcp.NewHost(arts)
	eng := New(db, host, arts, 5, modelconfig.NewSelection(db), project.New(db, nil, nil), workflow.NewLaunchCatalog(db))
	eng.SessionRecords = runmodule.NewSessionExecution(db)
	eng.Sessions = newSessionExecutionFixture()
	eng.Start()
	eng.SetBlobStore(blob.NewMemory())
	cleanupEngineDB(t, eng, db)
	return eng, db
}

func cleanupEngineDB(t *testing.T, eng *Engine, db *gorm.DB) {
	t.Helper()
	t.Cleanup(func() {
		eng.Close()
		_ = database.Close(db)
	})
}

func testClarifyGraph() models.Graph {
	return models.Graph{
		Variables: []models.Variable{
			{Name: "idea", Type: "paragraph", Ask: true, Required: true, Editable: true},
			{Name: "design_round", Type: "number", Value: 0},
		},
		Nodes: []models.Node{
			{ID: "input", Type: "input", Label: "输入"},
			{ID: "clarify", Type: "agent", Caps: capsClarify, Label: "需求澄清", Config: map[string]any{"agent_profile": "planner-agent", "max_rounds": 3, "prompt": "澄清:{{vars.idea}}"}},
			{ID: "design", Type: "agent", Caps: capsPlain, Label: "设计", Checkpoint: true, Config: map[string]any{"agent_profile": "design-agent", "prompt": "设计", "produces": "design.md"}},
			{ID: "review_design", Type: "agent", Caps: capsCodeReview, Label: "设计复核", Config: map[string]any{"agent_profile": "analyst-agent", "prompt": "复核"}},
			{ID: "plan", Type: "agent", Caps: capsPlain, Label: "方案", Config: map[string]any{"agent_profile": "plan-agent", "prompt": "方案", "produces": "plan.md"}},
			{ID: "output", Type: "output", Label: "输出"},
		},
		Edges: []models.Edge{
			{ID: "e1", Source: "input", Target: "clarify"},
			{ID: "e2", Source: "clarify", Target: "design"},
			{ID: "e3", Source: "design", Target: "review_design"},
			{ID: "e4", Source: "review_design", Target: "plan"},
			{ID: "e7", Source: "plan", Target: "output"},
		},
	}
}

func waitRunStatus(t *testing.T, db *gorm.DB, runID, status string) {
	t.Helper()
	deadline := time.Now().Add(waitPollTimeout)
	for time.Now().Before(deadline) {
		var r models.Run
		db.First(&r, "id = ?", runID)
		if string(r.Status) == status {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	var r models.Run
	db.First(&r, "id = ?", runID)
	t.Fatalf("run %s did not reach %q (got %q)", runID, status, r.Status)
}

// waitRunErrorArtifact polls until finish() has written run_error.json.
// Run.status can flip to failed a few statements before the artifact lands.
func waitRunErrorArtifact(t *testing.T, db *gorm.DB, runID string) string {
	t.Helper()
	arts := artifact.NewLegacyService(db)
	deadline := time.Now().Add(waitPollTimeout)
	for time.Now().Before(deadline) {
		if body, ok := arts.Get(runID, runmodule.RunErrorArtifactName); ok && body != "" {
			return body
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("expected run_error.json artifact")
	return ""
}

// setupEngineGraph builds an engine driving a caller-provided graph under
// workflow id "wf", using the deterministic fake provider.
func setupEngineGraph(t *testing.T, g models.Graph) (*Engine, *gorm.DB) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := databasetest.OpenSQLiteTest(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	wf := workflowtest.Definition{ID: "wf", Name: "wf", Version: 1, PublishedVersion: 1, Graph: g}
	if err := db.Create(&wf).Error; err != nil {
		t.Fatalf("create workflow: %v", err)
	}
	if err := db.Create(&workflowtest.Version{WorkflowID: wf.ID, Version: 1, Graph: g}).Error; err != nil {
		t.Fatalf("create version: %v", err)
	}
	arts := artifact.NewLegacyService(db)
	host := mcp.NewHost(arts)
	eng := New(db, host, arts, 5, modelconfig.NewSelection(db), project.New(db, nil, nil), workflow.NewLaunchCatalog(db))
	eng.SessionRecords = runmodule.NewSessionExecution(db)
	eng.Sessions = newSessionExecutionFixture()
	eng.Start()
	eng.SetBlobStore(blob.NewMemory())
	cleanupEngineDB(t, eng, db)
	return eng, db
}

func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("condition never held")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
