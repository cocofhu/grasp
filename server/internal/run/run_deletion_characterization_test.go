package run_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run"
	"github.com/cocofhu/grasp/internal/run/runtest"
	"github.com/cocofhu/grasp/internal/workspacechanges/workspacechangestest"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type deletionStatementContextKey struct{}

type runDeletionTrace struct {
	logger.Interface
	sql []string
}

func (trace *runDeletionTrace) Trace(_ context.Context, _ time.Time, load func() (string, int64), _ error) {
	if trace.sql != nil {
		sql, _ := load()
		trace.sql = append(trace.sql, sql)
	}
}

func (trace *runDeletionTrace) collect(t *testing.T, label string, operation func() error) ([]string, error) {
	t.Helper()
	trace.sql = []string{}
	err := operation()
	statements := trace.sql
	trace.sql = nil
	for index, sql := range statements {
		t.Logf("SQL %s %02d %s", label, index+1, sql)
	}
	return statements, err
}

func runDeletionDatabase(t *testing.T, driver config.DatabaseDriver) *gorm.DB {
	t.Helper()
	root := t.TempDir()
	cfg := config.DatabaseConfig{Driver: driver}
	switch driver {
	case config.DatabaseDriverSQLite:
		cfg.Path = filepath.Join(t.TempDir(), "run-deletion.db")
	case config.DatabaseDriverMySQL:
		cfg.DSN = databasetest.MySQLDSN(t)
	case config.DatabaseDriverPostgres:
		cfg.DSN = databasetest.PostgresDSN(t)
	}
	db, err := databasetest.OpenWithFiles(cfg, root)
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

func assertRunDeletionSQL(t *testing.T, driver config.DatabaseDriver, statements []string, complete bool) {
	t.Helper()
	const runID = "'trace-run'"
	const owner = "owner_kind = 'run' AND owner_id = " + runID
	lock := "SELECT id FROM runs WHERE id = " + runID + " LIMIT 1"
	if driver != config.DatabaseDriverSQLite {
		lock += " FOR UPDATE"
	}
	expected := []string{
		"SELECT * FROM runs WHERE id = " + runID + " ORDER BY runs.id LIMIT 1",
		"SELECT * FROM runs WHERE id = " + runID + " ORDER BY runs.id LIMIT 1",
		"DELETE FROM state_runs WHERE run_id = " + runID,
		"DELETE FROM run_variables WHERE run_id = " + runID,
		"DELETE FROM artifacts WHERE run_id = " + runID,
		"DELETE FROM gates WHERE run_id = " + runID,
		"DELETE FROM react_conversations WHERE run_id = " + runID,
		"DELETE FROM run_references WHERE run_id = " + runID,
		"DELETE FROM preview_issues WHERE run_id = " + runID,
		"DELETE FROM run_preview_ports WHERE run_id = " + runID,
		"DELETE FROM sandbox_logs WHERE run_id = " + runID,
		"DELETE FROM sandboxes WHERE run_id = " + runID,
		lock,
		"SELECT id FROM workspace_change_snapshots WHERE " + owner,
		"SELECT archive_id FROM workspace_change_baselines WHERE (" + owner + ") AND archive_id <> ''",
		"DELETE FROM workspace_change_contents WHERE snapshot_id IN (SELECT id FROM workspace_change_snapshots WHERE " + owner + ")",
		"DELETE FROM workspace_change_snapshots WHERE " + owner,
		"DELETE FROM workspace_change_baselines WHERE " + owner,
		"INSERT INTO workspace_change_garbages (id,ready_at) VALUES",
	}
	if complete {
		expected = append(expected, "DELETE FROM runs WHERE id = "+runID)
	}
	if len(statements) != len(expected) {
		t.Fatalf("SQL count=%d, want %d", len(statements), len(expected))
	}
	for index, sql := range statements {
		if driver == config.DatabaseDriverSQLite {
			sql = strings.ReplaceAll(sql, `"`, "'")
		}
		sql = strings.TrimSpace(strings.NewReplacer("`", "", `"`, "").Replace(sql))
		if strings.HasPrefix(expected[index], "INSERT INTO workspace_change_garbages") {
			if !strings.HasPrefix(sql, expected[index]) {
				t.Errorf("SQL %02d = %s, want prefix %s", index+1, sql, expected[index])
			}
			if driver == config.DatabaseDriverMySQL && !strings.HasSuffix(sql, "ON DUPLICATE KEY UPDATE id=id") {
				t.Errorf("archive queue conflict handling = %s", sql)
			}
			if driver != config.DatabaseDriverMySQL && !strings.HasSuffix(sql, "ON CONFLICT DO NOTHING") {
				t.Errorf("archive queue conflict handling = %s", sql)
			}
		} else if sql != expected[index] {
			t.Errorf("SQL %02d = %s, want %s", index+1, sql, expected[index])
		}
	}
}

func TestRunDeleteSQLAndRollback(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			testRunDeleteSQLAndRollback(t, driver)
		})
	}
}

func testRunDeleteSQLAndRollback(t *testing.T, driver config.DatabaseDriver) {
	const runID = "trace-run"
	const snapshotID = "24fe4e50-7912-423c-a998-59159ec2ef4e"
	const archiveID = "4cbd3539-918a-4945-b14f-e00e6aa76658"
	db := runDeletionDatabase(t, driver)
	now := time.Date(2026, time.January, 3, 1, 0, 0, 0, time.UTC)
	removed := []any{
		&models.Run{ID: runID, Status: models.RunStatusCompleted, StartedAt: now},
		&models.StateRun{RunID: runID, NodeID: "trace-node"},
		&models.RunVariable{RunID: runID, Name: "trace-variable"},
		&models.Artifact{ID: "trace-artifact", RunID: runID, Name: "trace-file"},
		&models.Gate{RunID: runID, NodeID: "trace-node", RequestedAt: now},
		&models.ReactConversation{RunID: runID, NodeID: "trace-node"},
		&runtest.Reference{ID: "trace-reference", RunID: runID, NodeID: "trace-node"},
		&models.PreviewIssue{ID: "trace-preview", RunID: runID, NodeID: "trace-node", Status: models.PreviewIssueStatusOpen},
		&models.RunPreviewPort{RunID: runID, NodeID: "trace-node", RegisteredAt: now},
		&models.SandboxLog{Name: "trace-sandbox", RunID: runID},
		&models.Sandbox{Name: "trace-sandbox", RunID: runID, Purpose: models.SandboxPurposeRun, Status: models.SandboxStatusStopped},
	}
	retained := []any{
		&models.ArtifactVersion{ArtifactID: "trace-artifact", RunID: runID, Revision: 1},
		&models.ArtifactDelivery{ID: "trace-delivery", RunID: runID},
	}
	for _, row := range append(removed, retained...) {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("create fixture %T: %v", row, err)
		}
	}
	if err := workspacechangestest.CreateSnapshot(db, &workspacechangestest.Snapshot{ID: snapshotID, OwnerKind: models.WorkspaceChangesRun, OwnerID: runID, Generation: 1, CapturedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := workspacechangestest.CreateBaseline(db, &workspacechangestest.Baseline{ArchiveID: archiveID, OwnerKind: models.WorkspaceChangesRun, OwnerID: runID, Generation: 1}); err != nil {
		t.Fatal(err)
	}
	if err := workspacechangestest.CreateContent(db, &workspacechangestest.Content{SnapshotID: snapshotID, FileID: "trace-file"}); err != nil {
		t.Fatal(err)
	}
	assertRows := func(wantRemoved, wantArchives int64) {
		t.Helper()
		assertCount := func(query *gorm.DB, label string, want int64) {
			t.Helper()
			var count int64
			if err := query.Count(&count).Error; err != nil || count != want {
				t.Errorf("%s count=%d, want %d, error=%v", label, count, want, err)
			}
		}
		for _, row := range removed {
			assertCount(db.Model(row), "cascaded row", wantRemoved)
		}
		for _, row := range retained {
			assertCount(db.Model(row), "retained artifact revision or delivery", 1)
		}
		for _, table := range []string{"workspace_change_snapshots", "workspace_change_baselines", "workspace_change_contents"} {
			assertCount(db.Table(table), table, wantRemoved)
		}
		assertCount(db.Table("workspace_change_garbages").Where("id IN ?", []string{snapshotID, archiveID}), "queued archives", wantArchives)
	}
	failure := errors.New("trace final Run deletion")
	inject := true
	if err := db.Callback().Delete().Before("gorm:delete").Register("trace:reject_run_deletion", func(tx *gorm.DB) {
		if got := tx.Statement.Context.Value(deletionStatementContextKey{}); got != "original statement" {
			t.Errorf("delete context for %s = %v", tx.Statement.Table, got)
		}
		if inject && tx.Statement.Table == "runs" {
			_ = tx.AddError(failure)
		}
	}); err != nil {
		t.Fatal(err)
	}
	trace := &runDeletionTrace{Interface: logger.Discard}
	statementContext := context.WithValue(t.Context(), deletionStatementContextKey{}, "original statement")
	catalog := lifecycle.NewRunService(db.Session(&gorm.Session{Logger: trace}).WithContext(statementContext))
	deleteRun := func() error { return catalog.Delete(runID) }
	statements, err := trace.collect(t, "rollback", deleteRun)
	if !errors.Is(err, failure) {
		t.Fatalf("got %v, want the final Run deletion failure", err)
	}
	assertRunDeletionSQL(t, driver, statements, false)
	assertRows(1, 0)
	inject = false
	statements, err = trace.collect(t, "commit", deleteRun)
	if err != nil {
		t.Fatal(err)
	}
	assertRunDeletionSQL(t, driver, statements, true)
	assertRows(0, 2)
}

func TestRunDeleteRechecksExistenceAndStatus(t *testing.T) {
	const runID = "trace-run"
	cases := []struct {
		name  string
		race  func(*gorm.DB) error
		error error
	}{
		{
			name:  "missing after pre-read",
			race:  func(db *gorm.DB) error { return db.Delete(&models.Run{}, "id = ?", runID).Error },
			error: run.ErrRunNotFound,
		},
		{
			name: "active after pre-read",
			race: func(db *gorm.DB) error {
				return db.Model(&models.Run{}).Where("id = ?", runID).UpdateColumn("status", models.RunStatusRunning).Error
			},
			error: run.ErrRunNotDeletable,
		},
	}
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			for _, change := range cases {
				t.Run(change.name, func(t *testing.T) {
					assertRunDeleteRecheck(t, driver, runID, change.race, change.error)
				})
			}
		})
	}
}

func assertRunDeleteRecheck(t *testing.T, driver config.DatabaseDriver, runID string, race func(*gorm.DB) error, wantErr error) {
	t.Helper()
	db := runDeletionDatabase(t, driver)
	removed := &models.Run{ID: runID, Status: models.RunStatusCompleted, StartedAt: time.Date(2026, 1, 3, 1, 0, 0, 0, time.UTC)}
	if err := db.Create(removed).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.RunVariable{RunID: runID, Name: "keep"}).Error; err != nil {
		t.Fatal(err)
	}
	changed := false
	if err := db.Callback().Query().After("gorm:query").Register("trace:change_before_transaction", func(tx *gorm.DB) {
		if !changed && tx.Statement.Table == "runs" {
			changed = true
			if err := race(db); err != nil {
				t.Errorf("change persisted Run after pre-read: %v", err)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := lifecycle.NewRunService(db).Delete(runID); !changed || !errors.Is(err, wantErr) {
		t.Fatalf("changed=%t error=%v, want %v on the transactional re-check", changed, err, wantErr)
	}
	var count int64
	if err := db.Model(&models.RunVariable{}).Where("run_id = ?", runID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("preserved variables=%d, error=%v", count, err)
	}
}
