package artifact_test

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type fileSaveTrace struct {
	logger.Interface
	statements []string
}

func (trace *fileSaveTrace) Trace(_ context.Context, _ time.Time, sql func() (string, int64), _ error) {
	if trace.statements != nil {
		statement, _ := sql()
		trace.statements = append(trace.statements, statement)
	}
}

func (trace *fileSaveTrace) record(t *testing.T, label string, save func() (models.Artifact, error)) (models.Artifact, error, []string) {
	t.Helper()
	trace.statements = []string{}
	row, err := save()
	statements := trace.statements
	trace.statements = nil
	for index, sql := range statements {
		t.Logf("SQL %s %02d %s", label, index+1, sql)
	}
	return row, err, statements
}

func withFileSaveDatabases(t *testing.T, test func(*testing.T, config.DatabaseDriver, *gorm.DB, *fileSaveTrace)) {
	t.Helper()
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			cfg := config.DatabaseConfig{Driver: driver}
			switch driver {
			case config.DatabaseDriverSQLite:
				cfg.Path = filepath.Join(t.TempDir(), "file-save.db")
			case config.DatabaseDriverMySQL:
				cfg.DSN = databasetest.MySQLDSN(t)
			case config.DatabaseDriverPostgres:
				cfg.DSN = databasetest.PostgresDSN(t)
			}
			db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})
			trace := &fileSaveTrace{Interface: logger.Discard}
			test(t, driver, db.Session(&gorm.Session{Logger: trace}), trace)
		})
	}
}

func seedFileSaveOwners(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, row := range []any{
		&models.Run{
			ID: "trace-run", WorkflowID: "trace-workflow", WorkflowName: "Trace Workflow",
			Status: models.RunStatusCompleted, StartedAt: time.Date(2026, 1, 3, 1, 0, 0, 0, time.UTC),
		},
		&models.Sandbox{Name: "trace-sandbox", RunID: "sandbox-only", Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusStopped},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func assertFileSaveSQL(t *testing.T, driver config.DatabaseDriver, owner string, statements, writes []string) {
	t.Helper()
	literal := "'" + owner + "'"
	lock := " FOR UPDATE"
	if driver == config.DatabaseDriverSQLite {
		lock = ""
	}
	expected := []string{"SELECT id FROM runs WHERE id = " + literal + lock}
	if owner != "trace-run" {
		expected = append(expected, "SELECT id FROM sandboxes WHERE run_id = "+literal+" ORDER BY id desc LIMIT 1"+lock)
	}
	expected = append(expected, "SELECT * FROM artifacts WHERE run_id = "+literal+" AND name = 'trace.txt' ORDER BY artifacts.id LIMIT 1"+lock)
	for _, statement := range writes {
		expected = append(expected, strings.ReplaceAll(statement, "{owner}", literal))
	}
	if len(statements) != len(expected) {
		t.Fatalf("SQL count=%d, want %d", len(statements), len(expected))
	}
	unquoteIdentifiers := strings.NewReplacer("`", "", `"`, "")
	for index, sql := range statements {
		if driver == config.DatabaseDriverSQLite {
			sql = strings.ReplaceAll(sql, `"`, "'")
		}
		sql = strings.TrimSpace(unquoteIdentifiers.Replace(sql))
		want := expected[index]
		switch {
		case strings.HasPrefix(want, "SELECT"):
			if sql != want {
				t.Errorf("SQL %02d = %s, want %s", index+1, sql, want)
			}
		case !strings.HasPrefix(sql, want):
			t.Errorf("SQL %02d = %s, want prefix %s", index+1, sql, want)
		}
	}
}

func TestArtifactFileSaveSQLAndRollback(t *testing.T) {
	withFileSaveDatabases(t, testArtifactFileSaveSQLAndRollback)
}

func testArtifactFileSaveSQLAndRollback(t *testing.T, driver config.DatabaseDriver, db *gorm.DB, trace *fileSaveTrace) {
	t.Helper()
	seedFileSaveOwners(t, db)
	store := artifact.NewWithFileSave(db, 0, sandboxops.NewArtifactFileSave(db)).Legacy()
	save := func(owner, contents string) func() (models.Artifact, error) {
		return func() (models.Artifact, error) {
			return store.SaveFile(t.Context(), owner, "trace-node", "trace.txt", "trace-session", strings.NewReader(contents))
		}
	}

	create := []string{
		"SELECT workflow_id,workflow_name FROM runs WHERE id = {owner}",
		"UPDATE artifacts SET",
		"INSERT INTO artifacts",
	}
	for _, event := range []struct {
		label, owner, content string
		revision              int
		writes                []string
	}{
		{"file-run-create", "trace-run", "original", 1, create},
		{"file-run-identical", "trace-run", "original", 1, []string{"UPDATE artifacts SET private_file=true,session_id='trace-session' WHERE id ="}},
		{"file-run-replace", "trace-run", "updated", 2, []string{"INSERT INTO artifact_versions", "UPDATE artifacts SET"}},
		{"file-sandbox-fallback", "sandbox-only", "original", 1, create},
		{"file-no-owner-fallback", "no-owner", "original", 1, create},
	} {
		row, err, statements := trace.record(t, event.label, save(event.owner, event.content))
		if err != nil || row.Revision != event.revision || row.Content != "" || !row.PrivateFile {
			t.Fatalf("%s revision=%d content=%q private=%t error=%v", event.label, row.Revision, row.Content, row.PrivateFile, err)
		}
		workflowID, workflowName := "", ""
		if event.owner == "trace-run" {
			workflowID, workflowName = "trace-workflow", "Trace Workflow"
		}
		if row.WorkflowID != workflowID || row.WorkflowName != workflowName {
			t.Fatalf("%s workflow attribution=%q/%q, want %q/%q", event.label, row.WorkflowID, row.WorkflowName, workflowID, workflowName)
		}
		assertFileSaveSQL(t, driver, event.owner, statements, event.writes)
	}

	failure := errors.New("trace final artifact update")
	if err := db.Callback().Update().Before("gorm:update").Register("trace:reject_final_artifact_update", func(tx *gorm.DB) {
		if tx.Statement.Table == "artifacts" {
			_ = tx.AddError(failure)
		}
	}); err != nil {
		t.Fatal(err)
	}
	failed, err, statements := trace.record(t, "file-replace-rollback", save("trace-run", "not committed"))
	if !errors.Is(err, failure) || failed.Revision != 3 || failed.Content != "" {
		t.Fatalf("failure returned revision=%d content=%q error=%v", failed.Revision, failed.Content, err)
	}
	assertFileSaveSQL(t, driver, "trace-run", statements, []string{"INSERT INTO artifact_versions"})
	current, ok := store.GetByID(failed.ID)
	if !ok || current.Revision != 2 || current.SHA256 == failed.SHA256 {
		t.Fatalf("rollback left artifact=%+v", current)
	}
	versions := store.ListVersions(failed.ID)
	if len(versions) != 1 || versions[0].Revision != 1 {
		t.Fatalf("rollback left versions=%+v", versions)
	}
	blobs, err := filestore.FromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	file, err := blobs.Open(t.Context(), failed.PathRef)
	if err != nil {
		t.Fatalf("open payload written before transaction: %v", err)
	}
	defer func() { _ = file.Close() }()
	if content, err := io.ReadAll(file); err != nil || string(content) != "not committed" {
		t.Fatalf("prewritten payload=%q error=%v", content, err)
	}
}

func TestArtifactFileMetadataReadError(t *testing.T) {
	withFileSaveDatabases(t, func(t *testing.T, _ config.DatabaseDriver, db *gorm.DB, _ *fileSaveTrace) {
		seedFileSaveOwners(t, db)
		failure := errors.New("trace run workflow metadata read")
		if err := db.Callback().Query().Before("gorm:query").Register("trace:reject_run_workflow_metadata", func(tx *gorm.DB) {
			if tx.Statement.Table == "runs" && slices.Equal(tx.Statement.Selects, []string{"workflow_id", "workflow_name"}) {
				_ = tx.AddError(failure)
			}
		}); err != nil {
			t.Fatal(err)
		}
		store := artifact.NewWithFileSave(db, 0, sandboxops.NewArtifactFileSave(db)).Legacy()
		file, err := store.SaveFile(t.Context(), "trace-run", "node", "file.txt", "session", strings.NewReader("payload"))
		if !errors.Is(err, failure) || file.ID != "" || file.Content != "" {
			t.Fatalf("file save returned row=%+v error=%v", file, err)
		}
		if row, ok := store.GetRecord("trace-run", "file.txt"); ok {
			t.Fatalf("file saved despite workflow lookup failure: %+v", row)
		}
		id, err := store.SaveWithContext(t.Context(), "trace-run", "node", "note.txt", string(models.ArtifactKindText), "payload")
		if err != nil || id == "" {
			t.Fatalf("ordinary save returned id=%q error=%v", id, err)
		}
		row, ok := store.GetByID(id)
		if !ok || row.WorkflowID != "" || row.WorkflowName != "" {
			t.Fatalf("ordinary save workflow metadata: row=%+v found=%t", row, ok)
		}
	})
}
