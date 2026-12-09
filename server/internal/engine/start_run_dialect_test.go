package engine

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/preview"
	"github.com/cocofhu/grasp/internal/preview/previewtest"
	"github.com/cocofhu/grasp/internal/project"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
	"github.com/cocofhu/grasp/internal/workflow"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
	"gorm.io/gorm"
)

// TestStartRunQueuesOnEveryDialect covers #1589: MySQL's default strict mode
// rejects the zero DATETIME that a queued run used to write for started_at.
func TestStartRunQueuesOnEveryDialect(t *testing.T) {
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
			run, err := eng.StartRun("dialect-workflow", map[string]any{}, "manual")
			if err != nil {
				t.Fatalf("StartRun: %v", err)
			}

			var stored models.Run
			if err := db.First(&stored, "id = ?", run.ID).Error; err != nil {
				t.Fatalf("read queued run: %v", err)
			}
			if stored.Status != models.RunStatusQueued || !stored.StartedAt.IsZero() {
				t.Fatalf("stored run status=%q startedAt=%v; want queued with a zero start time", stored.Status, stored.StartedAt)
			}
			var variables int64
			if err := db.Model(&models.RunVariable{}).Where("run_id = ?", run.ID).Count(&variables).Error; err != nil || variables != 1 {
				t.Fatalf("run variables = %d, err = %v; want 1", variables, err)
			}
			var definition workflowtest.Definition
			if err := db.First(&definition, "id = ?", "dialect-workflow").Error; err != nil || definition.LastRunAt == nil {
				t.Fatalf("workflow last run = %v, err = %v; want it set", definition.LastRunAt, err)
			}

			// SQLite and PostgreSQL keep storing the zero time; only MySQL,
			// which cannot represent it, stores NULL.
			var nullStart int64
			if err := db.Model(&models.Run{}).Where("id = ? AND started_at IS NULL", run.ID).Count(&nullStart).Error; err != nil {
				t.Fatal(err)
			}
			if want := map[bool]int64{true: 1, false: 0}[fixture.driver == config.DatabaseDriverMySQL]; nullStart != want {
				t.Fatalf("rows with NULL started_at = %d; want %d", nullStart, want)
			}
		})
	}
}

func openDialectEngine(t *testing.T, driver config.DatabaseDriver, dsn func(*testing.T) string) (*Engine, *gorm.DB) {
	t.Helper()
	root := t.TempDir()
	cfg := config.DatabaseConfig{Driver: driver, Path: filepath.Join(root, "engine.db")}
	if dsn != nil {
		cfg.DSN = dsn(t)
	}
	db, err := databasetest.OpenWithFiles(cfg, filepath.Join(root, "payloads"))
	if err != nil {
		t.Fatal(err)
	}
	graph := models.Graph{
		Variables: []models.Variable{{Name: "topic", Type: "text", Value: "dialect"}},
		Nodes:     []models.Node{{ID: "input", Type: "input"}, {ID: "output", Type: "output"}},
		Edges:     []models.Edge{{ID: "e1", Source: "input", Target: "output"}},
	}
	wf := workflowtest.Definition{ID: "dialect-workflow", Name: "dialect-workflow", Version: 1, PublishedVersion: 1, Graph: graph}
	if err := db.Create(&wf).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&workflowtest.Version{WorkflowID: wf.ID, Version: 1, Graph: graph}).Error; err != nil {
		t.Fatal(err)
	}
	arts := artifact.NewLegacyService(db)
	host := mcp.NewHost(arts)
	eng := New(db, &fakeProvider{host: host}, host, arts, 5, ledgertest.Writer(db), modelconfig.NewConfigurations(db),
		project.New(db, nil, nil), workflow.NewLaunchCatalog(db), preview.NewSessions(db), previewtest.NewIssues(db, nil))
	eng.SetBlobStore(blob.NewMemory())
	t.Cleanup(func() {
		eng.Close()
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	})
	return eng, db
}
