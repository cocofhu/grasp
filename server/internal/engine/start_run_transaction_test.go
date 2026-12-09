package engine

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
	"gorm.io/gorm"
)

var updateStartRunSQL = flag.Bool("update-start-run-sql", false, "rewrite testdata/start_run_sql")

// TestStartRunTransaction pins the Run start transaction (#1474 item 7): the
// run, its variables and the workflow's last run time are written in this
// order on one transaction, and a failure in the last write rolls back all.
func TestStartRunTransaction(t *testing.T) {
	for _, fixture := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{
		{config.DatabaseDriverSQLite, nil},
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN},
	} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			eng, db := openDialectEngine(t, fixture.driver, fixture.dsn)
			recorder := recordStartRunWrites(t, db)

			injected := errors.New("workflow last run update failed")
			recorder.failWorkflowUpdate = injected
			if _, err := eng.StartRun("dialect-workflow", map[string]any{}, "manual"); !errors.Is(err, injected) {
				t.Fatalf("StartRun error = %v, want %v", err, injected)
			}
			countRows(t, db, &models.Run{}, 0)
			countRows(t, db, &models.RunVariable{}, 0)
			var definition workflowtest.Definition
			if err := db.First(&definition, "id = ?", "dialect-workflow").Error; err != nil || definition.LastRunAt != nil {
				t.Fatalf("workflow last run = %v, err = %v; want unchanged", definition.LastRunAt, err)
			}

			recorder.failWorkflowUpdate = nil
			recorder.reset()
			if _, err := eng.StartRun("dialect-workflow", map[string]any{}, "manual"); err != nil {
				t.Fatal(err)
			}
			countRows(t, db, &models.Run{}, 1)
			countRows(t, db, &models.RunVariable{}, 1)
			compareStartRunSQL(t, fixture.driver, recorder.statements)
		})
	}
}

type startRunRecorder struct {
	t                  *testing.T
	statements         []string
	connection         gorm.ConnPool
	failWorkflowUpdate error
}

func (r *startRunRecorder) reset() {
	r.statements = nil
	r.connection = nil
}

func (r *startRunRecorder) checkConnection(tx *gorm.DB) {
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		r.t.Errorf("%s write is outside a transaction", tx.Statement.Table)
	}
	if r.connection == nil {
		r.connection = tx.Statement.ConnPool
	} else if tx.Statement.ConnPool != r.connection {
		r.t.Errorf("%s write moved to a different connection", tx.Statement.Table)
	}
}

func recordStartRunWrites(t *testing.T, db *gorm.DB) *startRunRecorder {
	t.Helper()
	r := &startRunRecorder{t: t}
	capture := func(tx *gorm.DB) {
		r.checkConnection(tx)
		r.statements = append(r.statements, tx.Statement.SQL.String())
	}
	if err := db.Callback().Create().After("gorm:create").Register("test:start_run_create", capture); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("test:start_run_fail", func(tx *gorm.DB) {
		if r.failWorkflowUpdate != nil && tx.Statement.Table == "workflow_defs" {
			_ = tx.AddError(r.failWorkflowUpdate)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().After("gorm:update").Register("test:start_run_update", capture); err != nil {
		t.Fatal(err)
	}
	return r
}

func countRows(t *testing.T, db *gorm.DB, model any, want int64) {
	t.Helper()
	var got int64
	if err := db.Model(model).Count(&got).Error; err != nil || got != want {
		t.Fatalf("%T count = %d, err = %v; want %d", model, got, err, want)
	}
}

func compareStartRunSQL(t *testing.T, driver config.DatabaseDriver, statements []string) {
	t.Helper()
	got := strings.Join(statements, "\n") + "\n"
	path := filepath.Join("testdata", "start_run_sql", string(driver)+".sql")
	if *updateStartRunSQL {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("Run start SQL changed:\n%s\nwant:\n%s", got, want)
	}
}
