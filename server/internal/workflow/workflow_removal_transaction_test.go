package workflow_test

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workflow"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
	"gorm.io/gorm"
)

type workflowRemovalStatements struct {
	withRuns    []string
	withoutRuns []string
}

func TestWorkflowRemovalRollsBackOriginalCascade(t *testing.T) {
	for _, fixture := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{
		{config.DatabaseDriverSQLite, nil},
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN},
	} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			db := openWorkflowRemovalDatabase(t, fixture.driver, fixture.dsn)
			removal := workflowtest.NewRemoval(db)
			actual := replayWorkflowRemoval(t, db, workflow.New(db, nil, nil, nil, removal.RemoveWorkflow).Delete)
			expected := expectedWorkflowRemovalSQL(fixture.driver)
			if !slices.Equal(actual.withRuns, expected.withRuns) {
				t.Errorf("SQL for workflow with runs = %v, want %v", actual.withRuns, expected.withRuns)
			}
			if !slices.Equal(actual.withoutRuns, expected.withoutRuns) {
				t.Errorf("SQL for workflow without runs = %v, want %v", actual.withoutRuns, expected.withoutRuns)
			}
		})
	}
}

// expectedWorkflowRemovalSQL records the statements emitted by the original
// workflow deletion, including the separate path for a workflow with no runs.
func expectedWorkflowRemovalSQL(driver config.DatabaseDriver) workflowRemovalStatements {
	identifierQuote, valueQuote := "`", "'"
	switch driver {
	case config.DatabaseDriverSQLite:
		valueQuote = `"`
	case config.DatabaseDriverPostgres:
		identifierQuote = `"`
	}
	identifier := func(name string) string { return identifierQuote + name + identifierQuote }
	value := func(text string) string { return valueQuote + text + valueQuote }
	selectRun := func(workflowID string) string {
		return "SELECT " + identifier("id") + " FROM " + identifier("runs") + " WHERE workflow_id = " + value(workflowID)
	}
	deleteWhere := func(table, predicate string) string {
		return "DELETE FROM " + identifier(table) + " WHERE " + predicate
	}
	byRun := "run_id IN (" + value("run") + ")"
	byWorkflow := "workflow_id = " + value("workflow")
	return workflowRemovalStatements{
		withRuns: []string{
			selectRun("workflow"),
			deleteWhere("state_runs", byRun),
			deleteWhere("run_variables", byRun),
			deleteWhere("artifacts", byRun),
			deleteWhere("gates", byRun),
			deleteWhere("react_conversations", byRun),
			deleteWhere("runs", byWorkflow),
			deleteWhere("workflow_versions", byWorkflow),
			deleteWhere("workflow_defs", "id = "+value("workflow")),
		},
		withoutRuns: []string{
			selectRun("workflow-without-runs"),
			deleteWhere("workflow_versions", "workflow_id = "+value("workflow-without-runs")),
			deleteWhere("workflow_defs", "id = "+value("workflow-without-runs")),
		},
	}
}

func openWorkflowRemovalDatabase(t *testing.T, driver config.DatabaseDriver, dsn func(*testing.T) string) *gorm.DB {
	t.Helper()
	root := t.TempDir()
	cfg := config.DatabaseConfig{Driver: driver, Path: filepath.Join(root, "workflow.db")}
	if dsn != nil {
		cfg.DSN = dsn(t)
	}
	db, err := databasetest.OpenWithFiles(cfg, filepath.Join(root, "payloads"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	})
	return db
}

func replayWorkflowRemoval(t *testing.T, db *gorm.DB, remove func(string) error) workflowRemovalStatements {
	t.Helper()
	const workflowID, runID, artifactID = "workflow", "run", "artifact"
	now := time.Date(2026, time.December, 8, 0, 0, 0, 0, time.UTC)
	rows := []any{
		&workflowtest.Definition{ID: workflowID, Name: "Transaction workflow"},
		&workflowtest.Version{WorkflowID: workflowID, Version: 1},
		&models.Run{ID: runID, WorkflowID: workflowID, Status: models.RunStatusCompleted, StartedAt: now},
		&models.StateRun{RunID: runID, NodeID: "state"},
		&models.RunVariable{RunID: runID, Name: "value"},
		&models.Artifact{ID: artifactID, RunID: runID, Name: "draft"},
		&models.Gate{RunID: runID, NodeID: "gate", RequestedAt: now},
		&models.ReactConversation{RunID: runID, NodeID: "dialogue"},
	}
	artifactVersion := &models.ArtifactVersion{ArtifactID: artifactID, RunID: runID, Revision: 1}
	artifactDelivery := &models.ArtifactDelivery{ID: "delivery", RunID: runID}
	createWorkflowRemovalRows(t, db, append(rows, artifactVersion, artifactDelivery)...)
	count := func(model any, want int64) {
		t.Helper()
		var got int64
		if err := db.Model(model).Count(&got).Error; err != nil || got != want {
			t.Fatalf("%T count = %d, err = %v; want %d", model, got, err, want)
		}
	}

	var deletes []string
	var statements []string
	var transaction gorm.ConnPool
	recordConnection := func(tx *gorm.DB) {
		if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
			t.Error("cascade statement is outside a transaction")
		}
		if transaction == nil {
			transaction = tx.Statement.ConnPool
		} else if tx.Statement.ConnPool != transaction {
			t.Error("cascade moved to a different connection")
		}
	}
	recordSQL := false
	captureStatement := func(tx *gorm.DB) {
		if recordSQL {
			recordConnection(tx)
			sql := tx.Statement.SQL.String()
			if sql == "" {
				t.Errorf("no SQL captured for %s", tx.Statement.Table)
			}
			statements = append(statements, tx.Dialector.Explain(sql, tx.Statement.Vars...))
		}
	}
	failDelete := true
	injected := errors.New("workflow head delete failed")
	if err := db.Callback().Query().After("gorm:query").Register("test:workflow_delete_lookup", captureStatement); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("test:workflow_delete_order", func(tx *gorm.DB) {
		recordConnection(tx)
		deletes = append(deletes, tx.Statement.Table)
		if failDelete && tx.Statement.Table == "workflow_defs" {
			_ = tx.AddError(injected)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Delete().After("gorm:delete").Register("test:workflow_delete_sql", captureStatement); err != nil {
		t.Fatal(err)
	}

	wantDeletes := []string{"state_runs", "run_variables", "artifacts", "gates", "react_conversations", "runs", "workflow_versions", "workflow_defs"}
	if err := remove(workflowID); !errors.Is(err, injected) {
		t.Fatalf("delete error = %v, want %v", err, injected)
	}
	if !slices.Equal(deletes, wantDeletes) {
		t.Fatalf("rolled back delete order = %v, want %v", deletes, wantDeletes)
	}
	for _, row := range rows {
		count(row, 1)
	}
	count(artifactVersion, 1)
	count(artifactDelivery, 1)

	failDelete = false
	captureRemoval := func(id string, expectedDeletes []string) []string {
		t.Helper()
		deletes = deletes[:0]
		statements = statements[:0]
		transaction = nil
		recordSQL = true
		err := remove(id)
		recordSQL = false
		if err != nil {
			t.Fatal(err)
		}
		return checkWorkflowRemovalStatements(t, id, deletes, statements, expectedDeletes)
	}
	withRuns := captureRemoval(workflowID, wantDeletes)
	for _, row := range rows {
		count(row, 0)
	}
	count(artifactVersion, 1)
	count(artifactDelivery, 1)

	const emptyWorkflowID = "workflow-without-runs"
	emptyWorkflow := &workflowtest.Definition{ID: emptyWorkflowID, Name: "Workflow without runs"}
	emptyVersion := &workflowtest.Version{WorkflowID: emptyWorkflowID, Version: 1}
	createWorkflowRemovalRows(t, db, emptyWorkflow, emptyVersion)
	count(emptyWorkflow, 1)
	count(emptyVersion, 1)

	withoutRuns := captureRemoval(emptyWorkflowID, []string{"workflow_versions", "workflow_defs"})
	count(emptyWorkflow, 0)
	count(emptyVersion, 0)
	return workflowRemovalStatements{withRuns: withRuns, withoutRuns: withoutRuns}
}

func checkWorkflowRemovalStatements(t *testing.T, id string, deletes, statements, expectedDeletes []string) []string {
	t.Helper()
	if !slices.Equal(deletes, expectedDeletes) {
		t.Fatalf("committed delete order = %v, want %v", deletes, expectedDeletes)
	}
	if len(statements) != len(expectedDeletes)+1 {
		t.Fatalf("SQL statements = %v, want the Run ID lookup and %d deletes", statements, len(expectedDeletes))
	}
	for _, sql := range statements {
		t.Logf("WORKFLOW-SQL %s: %s", id, sql)
	}
	return slices.Clone(statements)
}

func createWorkflowRemovalRows(t *testing.T, db *gorm.DB, rows ...any) {
	t.Helper()
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("create %T: %v", row, err)
		}
	}
}
